package reports

import (
	"context"
	"os"
	"testing"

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
		`TRUNCATE reports, blocks, accounts RESTART IDENTITY CASCADE`); err != nil {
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

// fakeSessions returns fixed participants for a session.
type fakeSessions struct{ seeker, listener uuid.UUID }

func (f fakeSessions) Participants(_ context.Context, _ uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	return f.seeker, f.listener, nil
}

func TestReport_DerivesReportedAndBlocks(t *testing.T) {
	pool := deps(t)
	ctx := context.Background()
	seeker, listener := acct(t, pool), acct(t, pool)
	svc := NewService(NewRepo(pool), fakeSessions{seeker, listener})
	sessionID := uuid.New()

	// Seeker reports the listener, with block.
	id, err := svc.Report(ctx, sessionID, seeker, "harassment", "was abusive", true)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	// The reported user is derived as the OTHER participant (the listener).
	var reported uuid.UUID
	var status string
	_ = pool.QueryRow(ctx, `SELECT reported_id, status FROM reports WHERE id=$1`, id).Scan(&reported, &status)
	if reported != listener {
		t.Errorf("reported_id = %v, want listener %v", reported, listener)
	}
	if status != "open" {
		t.Errorf("status = %q, want open", status)
	}
	// The block was created and shows up mutually.
	blocked, _ := svc.Blocked(ctx, seeker)
	if !blocked[listener] {
		t.Errorf("listener should be blocked by seeker")
	}
	// Mutual: the listener also sees the seeker as blocked (hidden in matching).
	bl2, _ := svc.Blocked(ctx, listener)
	if !bl2[seeker] {
		t.Errorf("block should be mutual for matching exclusion")
	}
}

func TestReport_Validation(t *testing.T) {
	pool := deps(t)
	ctx := context.Background()
	seeker, listener := acct(t, pool), acct(t, pool)
	svc := NewService(NewRepo(pool), fakeSessions{seeker, listener})

	if _, err := svc.Report(ctx, uuid.New(), seeker, "not_a_reason", "", false); err != ErrInvalidReason {
		t.Errorf("invalid reason = %v, want ErrInvalidReason", err)
	}
	// A non-participant can't report.
	stranger := acct(t, pool)
	if _, err := svc.Report(ctx, uuid.New(), stranger, "harassment", "", false); err != ErrNotParticipant {
		t.Errorf("non-participant = %v, want ErrNotParticipant", err)
	}
}

func TestBlock_Unblock(t *testing.T) {
	pool := deps(t)
	ctx := context.Background()
	a, b := acct(t, pool), acct(t, pool)
	svc := NewService(NewRepo(pool), fakeSessions{})

	if err := svc.Block(ctx, a, b); err != nil {
		t.Fatalf("block: %v", err)
	}
	if bl, _ := svc.Blocked(ctx, a); !bl[b] {
		t.Error("b should be blocked")
	}
	// Self-block is a no-op.
	_ = svc.Block(ctx, a, a)
	if bl, _ := svc.Blocked(ctx, a); bl[a] {
		t.Error("self-block must be ignored")
	}
	if err := svc.Unblock(ctx, a, b); err != nil {
		t.Fatalf("unblock: %v", err)
	}
	if bl, _ := svc.Blocked(ctx, a); bl[b] {
		t.Error("b should be unblocked")
	}
}
