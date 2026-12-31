package agent

import (
	"context"
	"log/slog"
	"sync"
)

// recordCaptureHandler keeps the log records written while a test runs, so the
// test can assert on their level, message and attributes.
type recordCaptureHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *recordCaptureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordCaptureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.records = append(h.records, r.Clone())
	h.mu.Unlock()
	return nil
}

func (h *recordCaptureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordCaptureHandler) WithGroup(string) slog.Handler      { return h }

func (h *recordCaptureHandler) snapshot() []slog.Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]slog.Record, len(h.records))
	copy(out, h.records)
	return out
}
