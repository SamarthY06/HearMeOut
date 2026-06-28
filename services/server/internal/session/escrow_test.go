package session

import (
	"context"
	"testing"

	"github.com/hearmeout/hearmeout/services/server/internal/profile"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
	"github.com/jackc/pgx/v5/pgxpool"
)

// These exercise the escrow wiring through the real matching flow. Skipped
// unless HMO_TEST_DATABASE_URL + HMO_TEST_REDIS_ADDR are set AND the 0011_wallet
// migration is applied.

func escrowSvc(t *testing.T) (*Service, *wallet.Repo, *pgxpool.Pool) {
	t.Helper()
	pool, rdb := testDeps(t)
	w := wallet.NewRepo(pool)
	svc := NewService(NewRepo(pool), NewMatcher(rdb), profile.NewRepo(pool), nil)
	svc.SetEscrow(w, 5000) // ₹50
	return svc, w, pool
}

func TestEscrow_HoldThenSettle(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 1")
	listener := makeAccount(t, pool, "listener", "List Ener 1")
	if _, err := w.Topup(ctx, seeker, 5000, "pay_seek"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}

	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance after hold = %d, want 0", bal)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	// The listener shows up (engages) — required for settlement.
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	if _, err := svc.End(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 5000 {
		t.Errorf("listener balance after settle = %d, want 5000", bal)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance should remain 0, got %d", bal)
	}
}

// A listener who accepts but never engages (ghost) must NOT be paid: the fee is
// released to the seeker and the listener takes a ghost mark.
func TestEscrow_GhostReleasesAndPenalizes(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 5")
	listener := makeAccount(t, pool, "listener", "List Ener 5")
	_, _ = w.Topup(ctx, seeker, 5000, "pay_ghost")
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	// No engagement — end straight away (the listener ghosted).
	if _, err := svc.End(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 0 {
		t.Errorf("ghost listener balance = %d, want 0 (not paid)", bal)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after ghost = %d, want 5000 (refunded)", bal)
	}
	var ghosts, sessions int
	_ = pool.QueryRow(ctx, `SELECT ghost_count, total_sessions FROM listeners WHERE account_id=$1`, listener).
		Scan(&ghosts, &sessions)
	if ghosts != 1 {
		t.Errorf("ghost_count = %d, want 1", ghosts)
	}
	if sessions != 0 {
		t.Errorf("total_sessions = %d, want 0 (a ghost is not a completed session)", sessions)
	}
}

func TestEscrow_NoListenerReleases(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 2")
	_, _ = w.Topup(ctx, seeker, 5000, "pay2")

	if _, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil); err != ErrNoListeners {
		t.Fatalf("request = %v, want ErrNoListeners", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after no-listener = %d, want 5000 (released)", bal)
	}
}

func TestEscrow_Insufficient(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 3")
	listener := makeAccount(t, pool, "listener", "List Ener 3")
	_, _ = w.Topup(ctx, seeker, 3000, "pay3") // ₹30 < ₹50 fee
	_ = svc.SetAvailability(ctx, listener, true)

	if _, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil); err != ErrInsufficientBalance {
		t.Fatalf("request = %v, want ErrInsufficientBalance", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 3000 {
		t.Errorf("seeker balance after failed hold = %d, want 3000 (unchanged)", bal)
	}
}

func TestEscrow_CancelReleases(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 4")
	listener := makeAccount(t, pool, "listener", "List Ener 4")
	_, _ = w.Topup(ctx, seeker, 5000, "pay4")
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Fatalf("seeker balance after hold = %d, want 0", bal)
	}
	if err := svc.Cancel(ctx, seeker, rr.RequestID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after cancel = %d, want 5000 (released)", bal)
	}
}
