package schedule

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func deps(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	if _, err := pool.Exec(context.Background(),
		`TRUNCATE scheduled_sessions, accounts RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func acct(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	h := uuid.New()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO accounts (phone_hash, role) VALUES ($1,'seeker') RETURNING id`, h[:]).Scan(&id); err != nil {
		t.Fatalf("account: %v", err)
	}
	return id
}

// capturePub records published "channel:type" events.
type capturePub struct {
	mu     sync.Mutex
	events []string
}

func (c *capturePub) Publish(_ context.Context, channel string, data json.RawMessage) error {
	var m struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(data, &m)
	c.mu.Lock()
	c.events = append(c.events, channel+":"+m.Type)
	c.mu.Unlock()
	return nil
}

func (c *capturePub) has(s string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.events {
		if e == s {
			return true
		}
	}
	return false
}

func TestPropose_Accept_Connect(t *testing.T) {
	pool := deps(t)
	pub := &capturePub{}
	svc := NewService(NewRepo(pool), pub, nil)
	ctx := context.Background()
	seeker, listener := acct(t, pool), acct(t, pool)

	// Listener proposes a time; the seeker is notified.
	at := time.Now().Add(2 * time.Hour)
	sc, err := svc.Propose(ctx, listener, seeker, listener, at, "call")
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if !pub.has("user:" + seeker.String() + ":schedule.proposed") {
		t.Errorf("seeker not notified of proposal; events=%v", pub.events)
	}

	// The proposer cannot accept their own proposal.
	if err := svc.Accept(ctx, listener, sc.ID); err != ErrForbidden {
		t.Errorf("proposer accept = %v, want ErrForbidden", err)
	}
	// The seeker accepts.
	if err := svc.Accept(ctx, seeker, sc.ID); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if !pub.has("user:" + listener.String() + ":schedule.accepted") {
		t.Errorf("proposer not notified of acceptance")
	}

	// Fast-forward the clock so the worker fires the connect prompt.
	svc.now = func() time.Time { return at.Add(time.Minute) }
	svc.Tick(ctx)
	if !pub.has("user:" + seeker.String() + ":schedule.connect") {
		t.Errorf("seeker not prompted to connect at due time; events=%v", pub.events)
	}
	if !pub.has("user:" + listener.String() + ":schedule.connect") {
		t.Errorf("listener not prompted to connect at due time")
	}
	// Firing is idempotent (fired_at stamped) — a second tick must not re-prompt.
	before := len(pub.events)
	svc.Tick(ctx)
	if len(pub.events) != before {
		t.Errorf("connect prompt fired twice (not idempotent)")
	}
}

func TestReminder_FiresOnceInWindow(t *testing.T) {
	pool := deps(t)
	pub := &capturePub{}
	svc := NewService(NewRepo(pool), pub, nil)
	ctx := context.Background()
	seeker, listener := acct(t, pool), acct(t, pool)

	at := time.Now().Add(2 * time.Hour)
	sc, _ := svc.Propose(ctx, seeker, seeker, listener, at, "chat")
	_ = svc.Accept(ctx, listener, sc.ID)

	// Clock just inside the reminder window (within reminderLead of `at`).
	svc.now = func() time.Time { return at.Add(-5 * time.Minute) }
	svc.Tick(ctx)
	if !pub.has("user:" + seeker.String() + ":schedule.reminder") {
		t.Errorf("no reminder fired in the window; events=%v", pub.events)
	}
	before := len(pub.events)
	svc.Tick(ctx) // reminded_at stamped -> no duplicate
	if len(pub.events) != before {
		t.Errorf("reminder fired twice")
	}
}

func TestPropose_Validation(t *testing.T) {
	pool := deps(t)
	svc := NewService(NewRepo(pool), &capturePub{}, nil)
	ctx := context.Background()
	a, b := acct(t, pool), acct(t, pool)

	// Past time rejected.
	if _, err := svc.Propose(ctx, a, a, b, time.Now().Add(-time.Hour), "chat"); err != ErrPastTime {
		t.Errorf("past time = %v, want ErrPastTime", err)
	}
	// Proposer must be a participant.
	stranger := acct(t, pool)
	if _, err := svc.Propose(ctx, stranger, a, b, time.Now().Add(time.Hour), "chat"); err != ErrForbidden {
		t.Errorf("non-participant proposer = %v, want ErrForbidden", err)
	}
}

func TestCancel(t *testing.T) {
	pool := deps(t)
	pub := &capturePub{}
	svc := NewService(NewRepo(pool), pub, nil)
	ctx := context.Background()
	seeker, listener := acct(t, pool), acct(t, pool)
	sc, _ := svc.Propose(ctx, seeker, seeker, listener, time.Now().Add(time.Hour), "chat")

	if err := svc.Cancel(ctx, listener, sc.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if !pub.has("user:" + seeker.String() + ":schedule.cancelled") {
		t.Errorf("other party not notified of cancel")
	}
	// A cancelled schedule can't be accepted.
	if err := svc.Accept(ctx, listener, sc.ID); err != ErrState {
		t.Errorf("accept cancelled = %v, want ErrState", err)
	}
	// And it no longer appears in Upcoming.
	up, _ := svc.Upcoming(ctx, seeker)
	if len(up) != 0 {
		t.Errorf("cancelled schedule still upcoming: %d", len(up))
	}
}
