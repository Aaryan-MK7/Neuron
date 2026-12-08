// Package telemetry currently provides structured process logging only.
// Metrics, traces, GPU collection and export pipelines are not implemented.
package telemetry

import (
	"io"
	"log/slog"
)

// NewLogger should receive only allowlisted operational fields. Never log
// prompts, authorization headers, credentials, or untrusted request bodies.
func NewLogger(output io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: slog.LevelInfo}))
}
