// Package logging constructs process-scoped structured loggers.
package logging

import (
	"io"
	"log/slog"
)

// New returns a JSON logger that writes records at or above level to output.
func New(output io.Writer, level slog.Level) *slog.Logger {
	handler := slog.NewJSONHandler(output, &slog.HandlerOptions{Level: level})
	return slog.New(handler)
}
