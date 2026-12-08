// Package gateway serves a loopback-only development status API.
// It intentionally never accepts inference or configuration work.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/Aaryan-MK7/Neuron/internal/config"
)

const Service = "neuron"

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Status is shared by all responses, including failures. Live reports the
// process only; Ready remains false until actual serving functionality exists.
type Status struct {
	Service        string    `json:"service"`
	Version        string    `json:"version"`
	Live           bool      `json:"live"`
	Ready          bool      `json:"ready"`
	Status         string    `json:"status"`
	Implementation string    `json:"implementation"`
	Error          *APIError `json:"error,omitempty"`
}

func NewHandler(version string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := Status{
			Service: Service, Version: version, Live: true, Ready: false,
			Status: "development", Implementation: "scaffold",
		}
		code := http.StatusOK
		switch r.URL.Path {
		case "/healthz", "/version", "/api/v1/status", "/readyz":
			if r.Method != http.MethodGet {
				code = http.StatusMethodNotAllowed
				w.Header().Set("Allow", http.MethodGet)
				response.Error = &APIError{Code: "method_not_allowed", Message: "only GET is supported"}
			} else if r.URL.Path == "/readyz" {
				code = http.StatusServiceUnavailable
				response.Status = "not_ready"
				response.Error = &APIError{Code: "not_ready", Message: "inference, authentication, runtime adapters and durable configuration are not implemented"}
			}
		default:
			if r.URL.Path == "/metrics" || hasAPIPrefix(r.URL.Path) {
				code = http.StatusNotImplemented
				response.Error = &APIError{Code: "not_implemented", Message: "this operation is not implemented; no work was accepted"}
			} else {
				code = http.StatusNotFound
				response.Error = &APIError{Code: "not_found", Message: "route not found"}
			}
		}
		if response.Error != nil && code != http.StatusServiceUnavailable {
			response.Status = response.Error.Code
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(code)
		// All fields are trusted process constants. No request data is reflected.
		_ = json.NewEncoder(w).Encode(response)
	})
}

func hasAPIPrefix(path string) bool {
	return path == "/v1" || len(path) >= 4 && path[:4] == "/v1/" ||
		path == "/api/v1" || len(path) >= 8 && path[:8] == "/api/v1/"
}

type Server struct {
	config config.Config
	http   *http.Server
	logger *slog.Logger
}

func NewServer(c config.Config, version string, logger *slog.Logger) (*Server, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if logger == nil {
		return nil, errors.New("logger is required")
	}
	return &Server{
		config: c,
		logger: logger,
		http: &http.Server{
			Addr: c.ListenAddress, Handler: NewHandler(version),
			ReadHeaderTimeout: c.ReadHeaderTimeout, ReadTimeout: c.ReadTimeout,
			WriteTimeout: c.WriteTimeout, IdleTimeout: c.IdleTimeout,
			MaxHeaderBytes: 16 << 10,
		},
	}, nil
}

func (s *Server) Run(ctx context.Context) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.config.ListenAddress)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	return s.Serve(ctx, listener)
}

// Serve owns listener and closes it on every return path. It also validates
// injected listeners so tests/embedding cannot accidentally bypass bind safety.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	defer listener.Close()
	if err := config.ValidateLoopbackAddress(listener.Addr().String()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.logger.Info("development HTTP listener started", "address", listener.Addr().String(), "ready", false)
	result := make(chan error, 1)
	go func() { result <- s.http.Serve(listener) }()
	select {
	case err := <-result:
		return serveError(err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.config.ShutdownTimeout)
		defer cancel()
		err := s.http.Shutdown(shutdownCtx)
		if err != nil {
			_ = s.http.Close()
		}
		serveErr := <-result
		if err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		s.logger.Info("development HTTP listener stopped", "grace_period", s.config.ShutdownTimeout.Round(time.Millisecond).String())
		return serveError(serveErr)
	}
}

func serveError(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
