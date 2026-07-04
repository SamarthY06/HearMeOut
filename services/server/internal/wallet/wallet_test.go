package wallet

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Integration tests; skipped unless HMO_TEST_DATABASE_URL is set and the 0011
// wallet migration has been applied.

func deps(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`TRUNCATE wallet_ledger, escrows, payment_intents, listener_payouts, wallets RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func acct(t *testing.T, pool *pgxpool.Pool, role string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	hash := uuid.New()
	var id uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO accounts (phone_hash, role) VALUES ($1,$2) RETURNING id`, hash[:], role).Scan(&id); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	return id
}

func TestTopup_Idempotent(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	a := acct(t, pool, "seeker")

	if _, err := r.Topup(ctx, a, 5000, "pay_1"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	// Same payment id again -> no double credit.
	if _, err := r.Topup(ctx, a, 5000, "pay_1"); err != nil {
		t.Fatalf("topup repeat: %v", err)
	}
	if bal, _ := r.Balance(ctx, a); bal != 5000 {
		t.Errorf("balance = %d, want 5000 (idempotent topup)", bal)
	}
}

func TestHold_Settle(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	listener := acct(t, pool, "listener")
	_, _ = r.Topup(ctx, seeker, 5000, "pay_s")

	if err := r.Hold(ctx, seeker, 5000, "session", "sess_1"); err != nil {
		t.Fatalf("hold: %v", err)
	}
	if bal, _ := r.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance after hold = %d, want 0", bal)
	}
	// Hold is idempotent.
	if err := r.Hold(ctx, seeker, 5000, "session", "sess_1"); err != nil {
		t.Fatalf("hold repeat: %v", err)
	}
	if bal, _ := r.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance after repeat hold = %d, want 0 (no double debit)", bal)
	}

	if err := r.Settle(ctx, "session", "sess_1", listener); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 5000 {
		t.Errorf("listener balance after settle = %d, want 5000", bal)
	}
	// Settle is idempotent.
	if err := r.Settle(ctx, "session", "sess_1", listener); err != nil {
		t.Fatalf("settle repeat: %v", err)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 5000 {
		t.Errorf("listener balance after repeat settle = %d, want 5000 (no double credit)", bal)
	}
}

func TestHold_Release(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	_, _ = r.Topup(ctx, seeker, 5000, "pay_s2")
	_ = r.Hold(ctx, seeker, 5000, "session", "sess_2")

	if err := r.Release(ctx, "session", "sess_2"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if bal, _ := r.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after release = %d, want 5000 (returned to wallet)", bal)
	}
	// Cannot then settle a released escrow (no-op, no money created).
	if err := r.Settle(ctx, "session", "sess_2", acct(t, pool, "listener")); err != nil {
		t.Fatalf("settle-after-release: %v", err)
	}
	if bal, _ := r.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance must stay 5000 after settle-of-released, got %d", bal)
	}
}

func TestListenerEarnings(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	listener := acct(t, pool, "listener")
	// Listener reliability stats live on the listeners row.
	if _, err := pool.Exec(ctx,
		`INSERT INTO listeners (account_id, verification_status, rating, total_sessions, ghost_count)
		 VALUES ($1,'verified',4.50,2,1)`, listener); err != nil {
		t.Fatalf("listeners row: %v", err)
	}
	// Two genuinely settled sessions -> ₹100 earned.
	for _, ref := range []string{"sess_a", "sess_b"} {
		if _, err := r.Topup(ctx, seeker, 5000, "pay_"+ref); err != nil {
			t.Fatalf("topup: %v", err)
		}
		if err := r.Hold(ctx, seeker, 5000, "session", ref); err != nil {
			t.Fatalf("hold: %v", err)
		}
		if err := r.Settle(ctx, "session", ref, listener); err != nil {
			t.Fatalf("settle: %v", err)
		}
	}

	e, err := r.ListenerEarnings(ctx, listener)
	if err != nil {
		t.Fatalf("earnings: %v", err)
	}
	if e.BalancePaise != 10000 {
		t.Errorf("balance = %d, want 10000", e.BalancePaise)
	}
	if e.LifetimePaise != 10000 {
		t.Errorf("lifetime = %d, want 10000", e.LifetimePaise)
	}
	if e.TotalSessions != 2 || e.GhostCount != 1 {
		t.Errorf("sessions/ghosts = %d/%d, want 2/1", e.TotalSessions, e.GhostCount)
	}
	if e.Rating != 4.5 {
		t.Errorf("rating = %v, want 4.5", e.Rating)
	}
}

func TestHold_Insufficient(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	_, _ = r.Topup(ctx, seeker, 3000, "pay_low") // only ₹30

	if err := r.Hold(ctx, seeker, 5000, "session", "sess_3"); err != ErrInsufficient {
		t.Errorf("hold with low balance = %v, want ErrInsufficient", err)
	}
	if bal, _ := r.Balance(ctx, seeker); bal != 3000 {
		t.Errorf("balance must be unchanged at 3000 after failed hold, got %d", bal)
	}
}

// TestWithdrawable_ExcludesTopups locks in the HIGH cash-out fix: only EARNED
// funds (settle_in) are withdrawable, never seeker top-ups. A non-earner cannot
// cash out money they merely deposited.
func TestWithdrawable_ExcludesTopups(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	listener := acct(t, pool, "listener")

	// Seeker deposits 5000 of their own money — none of it is withdrawable.
	if _, err := r.Topup(ctx, seeker, 5000, "pay_wd1"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	if wd, err := r.WithdrawableBalance(ctx, seeker); err != nil || wd != 0 {
		t.Fatalf("seeker withdrawable = %d err=%v, want 0 (top-ups are not earnings)", wd, err)
	}
	// Even with a payout method set, the seeker cannot withdraw their top-up.
	if err := r.SetUPI(ctx, seeker, "attacker@okbank"); err != nil {
		t.Fatalf("setUPI: %v", err)
	}
	if _, err := r.Withdraw(ctx, seeker, "weekly"); err != ErrNothingToPayout {
		t.Fatalf("seeker withdraw = %v, want ErrNothingToPayout", err)
	}

	// A genuine earning IS withdrawable.
	_ = r.Hold(ctx, seeker, 5000, "session", "wd_sess")
	_ = r.Settle(ctx, "session", "wd_sess", listener)
	if wd, _ := r.WithdrawableBalance(ctx, listener); wd != 5000 {
		t.Fatalf("listener withdrawable = %d, want 5000 (earned)", wd)
	}
}

// TestSettleRelease_NoDoublePay locks in the escrow-race fix: once an escrow is
// settled to the listener, a later release must NOT also refund the seeker.
func TestSettleRelease_NoDoublePay(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	listener := acct(t, pool, "listener")
	_, _ = r.Topup(ctx, seeker, 5000, "pay_dp")
	_ = r.Hold(ctx, seeker, 5000, "session", "dp_sess")

	if err := r.Settle(ctx, "session", "dp_sess", listener); err != nil {
		t.Fatalf("settle: %v", err)
	}
	// Release after settle must be a no-op (escrow already claimed).
	if err := r.Release(ctx, "session", "dp_sess"); err != nil {
		t.Fatalf("release after settle: %v", err)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 5000 {
		t.Errorf("listener balance = %d, want 5000", bal)
	}
	if bal, _ := r.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance = %d, want 0 (must NOT be refunded after settle)", bal)
	}
}
