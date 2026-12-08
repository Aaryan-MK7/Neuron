package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type serviceStatus struct {
	Service string `json:"service"`
	Live    bool   `json:"live"`
	Ready   bool   `json:"ready"`
	Error   *struct {
		Code string `json:"code"`
	} `json:"error"`
}

type runningService struct {
	address string
	process *exec.Cmd
	done    chan struct{}
	waitErr error
	once    sync.Once
	logPath string
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func cleanEnvironment(address string) []string {
	var environment []string
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "NEURON_") {
			environment = append(environment, item)
		}
	}
	return append(environment, "NEURON_LISTEN="+address, "NEURON_SHUTDOWN_TIMEOUT=2s")
}

func buildService(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "neuron")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-o", binary, "./cmd/neuron")
	command.Dir = repositoryRoot(t)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build service: %v\n%s", err, output)
	}
	return binary
}

func startService(t *testing.T, binary string) *runningService {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	logPath := filepath.Join(t.TempDir(), "service.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(binary, "serve")
	command.Env = cleanEnvironment(address)
	command.Stdout, command.Stderr = logFile, logFile
	if err := command.Start(); err != nil {
		_ = logFile.Close()
		t.Fatal(err)
	}
	service := &runningService{address: "http://" + address, process: command, done: make(chan struct{}), logPath: logPath}
	go func() {
		service.waitErr = command.Wait()
		_ = logFile.Close()
		close(service.done)
	}()
	t.Cleanup(func() {
		if err := service.stop(); err != nil {
			t.Errorf("service cleanup: %v", err)
		}
	})
	client := &http.Client{Timeout: 250 * time.Millisecond, Transport: &http.Transport{Proxy: nil}}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-service.done:
			output, _ := os.ReadFile(logPath)
			t.Fatalf("service exited at startup: %v\n%s", service.waitErr, output)
		default:
		}
		response, err := client.Get(service.address + "/healthz")
		if err == nil {
			_ = response.Body.Close()
			client.CloseIdleConnections()
			return service
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("service did not become live")
	return nil
}

func (service *runningService) stop() error {
	service.once.Do(func() {
		select {
		case <-service.done:
			return
		default:
		}
		_ = service.process.Process.Signal(syscall.SIGTERM)
		select {
		case <-service.done:
		case <-time.After(5 * time.Second):
			_ = service.process.Process.Kill()
			<-service.done
		}
	})
	return service.waitErr
}

func TestExecutableHTTPContract(t *testing.T) {
	binary := buildService(t)
	service := startService(t, binary)
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	for _, test := range []struct {
		method string
		path   string
		code   int
		error  string
	}{
		{http.MethodGet, "/healthz", 200, ""},
		{http.MethodGet, "/version", 200, ""},
		{http.MethodGet, "/api/v1/status", 200, ""},
		{http.MethodGet, "/readyz", 503, "not_ready"},
		{http.MethodPost, "/healthz", 405, "method_not_allowed"},
		{http.MethodPost, "/v1/chat/completions", 501, "not_implemented"},
		{http.MethodPost, "/api/v1/replicas", 501, "not_implemented"},
		{http.MethodGet, "/metrics", 501, "not_implemented"},
		{http.MethodGet, "/missing", 404, "not_found"},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			const marker = "integration-request-content-must-not-be-reflected"
			request, err := http.NewRequestWithContext(t.Context(), test.method, service.address+test.path, strings.NewReader(marker))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Authorization", marker)
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(io.LimitReader(response.Body, 64*1024))
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != test.code || response.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("response = %d %q: %s", response.StatusCode, response.Header.Get("Content-Type"), body)
			}
			if response.Header.Get("Cache-Control") != "no-store" || bytes.Contains(body, []byte(marker)) {
				t.Fatalf("unsafe development response: %s", body)
			}
			var status serviceStatus
			if err := json.Unmarshal(body, &status); err != nil {
				t.Fatal(err)
			}
			if status.Service != "neuron" || !status.Live || status.Ready {
				t.Fatalf("invalid status: %+v", status)
			}
			if test.error == "" && status.Error != nil || test.error != "" && (status.Error == nil || status.Error.Code != test.error) {
				t.Fatalf("unexpected error contract: %s", body)
			}
		})
	}
	if err := service.stop(); err != nil {
		t.Fatalf("graceful shutdown: %v", err)
	}
	logs, err := os.ReadFile(service.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(logs, []byte("integration-request-content-must-not-be-reflected")) {
		t.Fatal("request content appeared in process logs")
	}
}

func TestExecutableConfigurationGuardrails(t *testing.T) {
	binary := buildService(t)
	for _, test := range []struct {
		name    string
		args    []string
		address string
		success bool
	}{
		{"version", []string{"version"}, "127.0.0.1:8080", true},
		{"valid configuration", []string{"config", "check"}, "127.0.0.1:8080", true},
		{"wildcard refused", []string{"config", "check"}, "0.0.0.0:8080", false},
		{"hostname refused", []string{"config", "check"}, "localhost:8080", false},
		{"unknown command refused", []string{"dispatch"}, "127.0.0.1:8080", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, binary, test.args...)
			command.Env = cleanEnvironment(test.address)
			output, err := command.CombinedOutput()
			if (err == nil) != test.success {
				t.Fatalf("success=%v, error=%v, output=%s", test.success, err, output)
			}
			if ctx.Err() != nil {
				t.Fatal(fmt.Errorf("command did not terminate: %w", ctx.Err()))
			}
		})
	}
}
