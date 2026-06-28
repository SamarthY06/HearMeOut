package realtime

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/queue"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
)

// fakeScanner returns a preset verdict for matching text.
type fakeScanner struct {
	verdict safety.Verdict
	err     error
	calls   int64
	mu      sync.Mutex
}

func (f *fakeScanner) Scan(_ context.Context, _ string, _ []string) (safety.Verdict, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return f.verdict, f.err
}

type fakeTerminator struct {
	mu    sync.Mutex
	calls []uuid.UUID // sessionIDs terminated
}

func (f *fakeTerminator) TerminateForSafety(_ context.Context, sessionID, _ uuid.UUID, _ string, _ []string) error {
	f.mu.Lock()
	f.calls = append(f.calls, sessionID)
	f.mu.Unlock()
	return nil
}
func (f *fakeTerminator) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

type fakeRecorder struct {
	mu    sync.Mutex
	saved []safety.Verdict
}

func (f *fakeRecorder) Save(_ context.Context, _ uuid.UUID, _ *uuid.UUID, _ string, v safety.Verdict) error {
	f.mu.Lock()
	f.saved = append(f.saved, v)
	f.mu.Unlock()
	return nil
}
func (f *fakeRecorder) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.saved) }

func modQueue(t *testing.T) *queue.Queue {
	t.Helper()
	rdb := testRedis(t)
	stream := "test:mod:" + uuid.NewString()
	t.Cleanup(func() {
		_ = rdb.Del(context.Background(), stream, stream+":dead").Err()
	})
	return queue.New(rdb, stream, "mods", &queue.Options{Block: 150 * time.Millisecond})
}

func TestAsyncModerator_TerminatesOnFlag(t *testing.T) {
	q := modQueue(t)
	scanner := &fakeScanner{verdict: safety.Verdict{
		Flagged: true, Categories: []string{safety.CatThreat}, Severity: 3, Action: safety.ActionTerminate,
	}}
	term := &fakeTerminator{}
	rec := &fakeRecorder{}
	mod := NewAsyncModerator(q, scanner, term, nil, rec, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = mod.Run(ctx, "w1") }()

	sid, send, mid := uuid.New(), uuid.New(), uuid.New()
	if err := mod.Enqueue(ctx, sid, send, mid, "i will find you"); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	waitFor(t, 5*time.Second, func() bool { return term.count() == 1 })
	if term.calls[0] != sid {
		t.Errorf("terminated session %v, want %v", term.calls[0], sid)
	}
	if rec.count() != 1 {
		t.Errorf("verdict saved %d times, want 1", rec.count())
	}
}

func TestAsyncModerator_CrisisNotifies(t *testing.T) {
	q := modQueue(t)
	scanner := &fakeScanner{verdict: safety.Verdict{
		Flagged: true, Categories: []string{safety.CatSelfHarm}, Severity: 3, Action: safety.ActionCrisis,
	}}
	pub := &fakePublisher{}
	term := &fakeTerminator{}
	mod := NewAsyncModerator(q, scanner, term, pub, &fakeRecorder{}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = mod.Run(ctx, "w1") }()

	send := uuid.New()
	_ = mod.Enqueue(ctx, uuid.New(), send, uuid.New(), "i don't want to be here anymore")

	waitFor(t, 5*time.Second, func() bool { return pub.count() >= 1 })
	if term.count() != 0 {
		t.Errorf("crisis must never terminate, got %d terminations", term.count())
	}
	// The notice goes to the sender's user channel.
	if got := pub.lastChannel(); got != "user:"+send.String() {
		t.Errorf("notice channel = %q, want user:%s", got, send)
	}
}

func TestAsyncModerator_AllowDoesNothing(t *testing.T) {
	q := modQueue(t)
	scanner := &fakeScanner{verdict: safety.Allowed()}
	term := &fakeTerminator{}
	rec := &fakeRecorder{}
	mod := NewAsyncModerator(q, scanner, term, &fakePublisher{}, rec, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = mod.Run(ctx, "w1") }()

	_ = mod.Enqueue(ctx, uuid.New(), uuid.New(), uuid.New(), "thank you for listening")
	// Give the worker time to consume.
	time.Sleep(1 * time.Second)
	if term.count() != 0 || rec.count() != 0 {
		t.Errorf("allow verdict must take no action; term=%d rec=%d", term.count(), rec.count())
	}
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", d)
}
