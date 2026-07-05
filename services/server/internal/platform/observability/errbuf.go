package observability

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// LogEntry is a captured recent WARN/ERROR log line, surfaced to the operator
// console's System page so an operator can see what's going wrong without
// needing shell/container-log access to the host.
type LogEntry struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"`
	Msg   string    `json:"msg"`
	Err   string    `json:"err,omitempty"`
}

const ringSize = 200

var ring = &logRing{buf: make([]LogEntry, 0, ringSize)}

type logRing struct {
	mu  sync.Mutex
	buf []LogEntry
}

func (r *logRing) add(e LogEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.buf) >= ringSize {
		copy(r.buf, r.buf[1:])
		r.buf = r.buf[:ringSize-1]
	}
	r.buf = append(r.buf, e)
}

// RecentErrors returns up to n most-recent captured WARN/ERROR entries, newest
// first. n<=0 returns everything held.
func RecentErrors(n int) []LogEntry {
	ring.mu.Lock()
	defer ring.mu.Unlock()
	if n <= 0 || n > len(ring.buf) {
		n = len(ring.buf)
	}
	out := make([]LogEntry, 0, n)
	for i := len(ring.buf) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, ring.buf[i])
	}
	return out
}

// ringHandler wraps a base slog.Handler, capturing WARN+ records into the ring
// buffer before delegating. Zero behavioural change to normal logging.
type ringHandler struct {
	slog.Handler
}

func (h ringHandler) Handle(ctx context.Context, rec slog.Record) error {
	if rec.Level >= slog.LevelWarn {
		e := LogEntry{Time: rec.Time, Level: rec.Level.String(), Msg: rec.Message}
		rec.Attrs(func(a slog.Attr) bool {
			if a.Key == "err" || a.Key == "error" {
				e.Err = a.Value.String()
				return false
			}
			return true
		})
		ring.add(e)
	}
	return h.Handler.Handle(ctx, rec)
}
