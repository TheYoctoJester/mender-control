// Package observability initializes structured logging, Prometheus metrics,
// and OpenTelemetry tracing. Slice 1 wires up logging fully; metrics and
// tracing are scaffolded with default exporters and will be filled in once
// docs/planning/08-observability.md is written.
package observability

import (
	"log/slog"
	"os"
)

// InitLogger configures the global slog default handler. JSON output in
// production, human-readable text in development. The handler is also
// returned so callers can use it locally.
//
// See docs/planning/09-conventions.md §5.
func InitLogger(env string, level slog.Level) *slog.Logger {
	var handler slog.Handler
	opts := &slog.HandlerOptions{Level: level}
	if env == "development" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}
	logger := slog.New(handler)
	slog.SetDefault(logger)
	return logger
}
