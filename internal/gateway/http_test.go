package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Aaryan-MK7/Neuron/internal/config"
	"github.com/Aaryan-MK7/Neuron/internal/telemetry"
)

func TestFailClosedHTTP(t *testing.T) {
	for _, tt := range []struct {
		method, path string
		status       int
		errorCode    string
	}{
		{"GET", "/healthz", 200, ""},
		{"GET", "/version", 200, ""},
		{"GET", "/api/v1/status", 200, ""},
		{"GET", "/readyz", 503, "not_ready"},
		{"POST", "/v1/chat/completions", 501, "not_implemented"},
		{"GET", "/v1/models", 501, "not_implemented"},
		{"POST", "/api/v1/replicas", 501, "not_implemented"},
		{"PATCH", "/api/v1/replicas/a", 501, "not_implemented"},
		{"GET", "/api/v1/routing-decisions", 501, "not_implemented"},
		{"GET", "/metrics", 501, "not_implemented"},
		{"DELETE", "/v1/unknown", 501, "not_implemented"},
		{"POST", "/healthz", 405, "method_not_allowed"},
		{"POST", "/readyz", 405, "method_not_allowed"},
		{"GET", "/unknown", 404, "not_found"},
	} {
		t.Run(tt.method+tt.path, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path+"?token=sensitive-query", strings.NewReader("sensitive-body"))
			req.Header.Set("Authorization", "Bearer sensitive-header")
			response := httptest.NewRecorder()
			NewHandler("test-version").ServeHTTP(response, req)
			if response.Code != tt.status {
				t.Fatalf("status %d, want %d", response.Code, tt.status)
			}
			var body Status
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Service != "neuron" || body.Version != "test-version" || !body.Live || body.Ready || body.Implementation != "scaffold" {
				t.Fatalf("unsafe service status: %+v", body)
			}
			if tt.errorCode != "" && (body.Error == nil || body.Error.Code != tt.errorCode) {
				t.Fatalf("error: %+v, want %s", body.Error, tt.errorCode)
			}
			if tt.errorCode == "" && body.Error != nil {
				t.Fatalf("unexpected error: %+v", body.Error)
			}
			if strings.Contains(response.Body.String(), "sensitive") {
				t.Fatal("request contents leaked")
			}
			if response.Header().Get("Content-Type") != "application/json" || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing safe response headers")
			}
			if response.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatal("CORS must not be permissive")
			}
		})
	}
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	c := config.Default()
	c.ShutdownTimeout = 100 * time.Millisecond
	server, err := NewServer(c, "test", telemetry.NewLogger(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func TestFiniteServerTimeouts(t *testing.T) {
	s := newTestServer(t)
	if s.http.ReadTimeout <= 0 || s.http.ReadHeaderTimeout <= 0 || s.http.WriteTimeout <= 0 || s.http.IdleTimeout <= 0 || s.http.MaxHeaderBytes <= 0 {
		t.Fatal("unbounded HTTP server configuration")
	}
	c := config.Default()
	c.WriteTimeout = 0
	if _, err := NewServer(c, "test", telemetry.NewLogger(io.Discard)); err == nil {
		t.Fatal("unbounded write accepted")
	}
	c = config.Default()
	c.ListenAddress = "0.0.0.0:8080"
	if _, err := NewServer(c, "test", telemetry.NewLogger(io.Discard)); err == nil {
		t.Fatal("public bind accepted")
	}
}

func TestGracefulServerLifecycle(t *testing.T) {
	s := newTestServer(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, listener) }()
	client := &http.Client{Timeout: time.Second}
	t.Cleanup(client.CloseIdleConnections)
	response, err := client.Get("http://" + listener.Addr().String() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatal(response.Status)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("graceful shutdown: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("server did not stop")
	}
	connection, err := net.DialTimeout("tcp", listener.Addr().String(), 100*time.Millisecond)
	if err == nil {
		connection.Close()
		t.Fatal("listener survived shutdown")
	}
}

func TestShutdownDeadlineClosesActiveConnection(t *testing.T) {
	s := newTestServer(t)
	entered := make(chan struct{})
	s.http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, listener) }()
	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		client := &http.Client{Timeout: time.Second}
		defer client.CloseIdleConnections()
		resp, err := client.Get("http://" + listener.Addr().String())
		if err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler never started")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("want shutdown deadline, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown exceeded finite deadline")
	}
	select {
	case <-clientDone:
	case <-time.After(time.Second):
		t.Fatal("active connection not closed")
	}
}

func TestAlreadyCancelledClosesListener(t *testing.T) {
	s := newTestServer(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Serve(ctx, listener); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled start: %v", err)
	}
	if _, err := listener.Accept(); err == nil {
		t.Fatal("listener not closed")
	}
}
