package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hearmeout/hearmeout/services/server/internal/profile"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
)

// publishedTo reports whether pub saw an event of the given type on a channel.
func publishedTo(pub *capturePub, channel, eventType string) bool {
	for i, ch := range pub.channels {
		if ch == channel && strings.Contains(string(pub.datas[i]), eventType) {
			return true
		}
	}
	return false
}

// A listener who accepts but never engages must be auto-swept: the seeker is
// refunded + told to re-search, the listener is ghosted and dropped from the pool.
func TestSweepGhosts_RefundsAndPenalizes(t *testing.T) {
	pool, rdb := testDeps(t)
	w := wallet.NewRepo(pool)
	pub := &capturePub{}
	svc := NewService(NewRepo(pool), NewMatcher(rdb), profile.NewRepo(pool), pub)
	svc.SetEscrow(w, 5000)
	ctx := context.Background()

	seeker := makeAccount(t, pool, "seeker", "Ghost Seeker")
	listener := makeAccount(t, pool, "listener", "Ghost Listener")
	_, _ = w.Topup(ctx, seeker, 5000, "pay_gs")
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	// Age the session past the ghost window without any engagement.
	if _, err := pool.Exec(ctx,
		`UPDATE sessions SET started_at = now() - interval '120 seconds' WHERE id=$1`, res.Session.ID); err != nil {
		t.Fatalf("age session: %v", err)
	}

	svc.SweepGhosts(ctx)

	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after ghost sweep = %d, want 5000 (refunded)", bal)
	}
	var ghosts int
	_ = pool.QueryRow(ctx, `SELECT ghost_count FROM listeners WHERE account_id=$1`, listener).Scan(&ghosts)
	if ghosts != 1 {
		t.Errorf("ghost_count = %d, want 1", ghosts)
	}
	var status string
	_ = pool.QueryRow(ctx, `SELECT status FROM sessions WHERE id=$1`, res.Session.ID).Scan(&status)
	if status != "ended" {
		t.Errorf("session status = %q, want ended", status)
	}
	if avail, _ := svc.matcher.IsAvailable(ctx, listener, time.Now().Unix()); avail {
		t.Errorf("ghost listener should be removed from the pool")
	}
	if !publishedTo(pub, "user:"+seeker.String(), "session.ghosted") {
		t.Errorf("seeker was not notified of the ghost; channels=%v", pub.channels)
	}
}

// An engaged session must NOT be swept as a ghost.
func TestSweepGhosts_SkipsEngaged(t *testing.T) {
	pool, rdb := testDeps(t)
	w := wallet.NewRepo(pool)
	svc := NewService(NewRepo(pool), NewMatcher(rdb), profile.NewRepo(pool), &capturePub{})
	svc.SetEscrow(w, 5000)
	ctx := context.Background()

	seeker := makeAccount(t, pool, "seeker", "Eng Seeker")
	listener := makeAccount(t, pool, "listener", "Eng Listener")
	_, _ = w.Topup(ctx, seeker, 5000, "pay_eng")
	_ = svc.SetAvailability(ctx, listener, true)
	rr, _ := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	res, _ := svc.Accept(ctx, listener, rr.RequestID)
	svc.MarkEngaged(ctx, res.Session.ID, listener) // listener showed up
	_, _ = pool.Exec(ctx, `UPDATE sessions SET started_at = now() - interval '120 seconds' WHERE id=$1`, res.Session.ID)

	svc.SweepGhosts(ctx)

	var status string
	_ = pool.QueryRow(ctx, `SELECT status FROM sessions WHERE id=$1`, res.Session.ID).Scan(&status)
	if status != "active" {
		t.Errorf("engaged session status = %q, want active (not swept)", status)
	}
}
