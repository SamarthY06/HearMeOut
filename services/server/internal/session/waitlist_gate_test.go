package session

import (
	"context"
	"errors"
	"testing"

	"github.com/hearmeout/hearmeout/services/server/internal/profile"
	"github.com/hearmeout/hearmeout/services/server/internal/waitlist"
)

// The seek action is gated by the waitlist, but listening (SetAvailability) is
// the skip-the-line path that admits the same account as a seeker.
func TestRequest_WaitlistGate(t *testing.T) {
	pool, rdb := testDeps(t)
	ctx := context.Background()
	// Zero capacity so nobody is auto-admitted.
	if _, err := pool.Exec(ctx,
		`INSERT INTO admission_settings (id, max_active_seekers, batch_size, auto_admit)
		 VALUES (true,0,10,true)
		 ON CONFLICT (id) DO UPDATE SET max_active_seekers=0, batch_size=10, auto_admit=true`); err != nil {
		t.Fatalf("capacity: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE waitlist`); err != nil {
		t.Fatalf("truncate waitlist: %v", err)
	}

	svc := NewService(NewRepo(pool), NewMatcher(rdb), profile.NewRepo(pool), nil)
	svc.SetAdmission(waitlist.NewService(waitlist.NewRepo(pool), true))

	seeker := makeAccount(t, pool, "seeker", "WL Seeker")
	listener := makeAccount(t, pool, "listener", "WL Listener")

	// Gated seeker can't seek.
	if _, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil); !errors.Is(err, ErrWaitlisted) {
		t.Fatalf("request = %v, want ErrWaitlisted", err)
	}

	// The listener goes online -> skip-the-line admits them as a seeker too.
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}
	// Now the listener (acting as seeker) is past the gate. With only themselves
	// online there's no *other* listener, so the gate is cleared and we get the
	// no-listeners outcome instead of ErrWaitlisted.
	_, err := svc.Request(ctx, listener, "chat", "", nil, nil, nil)
	if errors.Is(err, ErrWaitlisted) {
		t.Errorf("listener should skip the waitlist, but was gated")
	}
}
