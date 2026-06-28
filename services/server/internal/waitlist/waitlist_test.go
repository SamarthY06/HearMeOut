package waitlist

import (
	"context"
	"errors"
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
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE waitlist RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func setCapacity(t *testing.T, pool *pgxpool.Pool, max, batch int, auto bool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO admission_settings (id, max_active_seekers, batch_size, auto_admit)
		 VALUES (true,$1,$2,$3)
		 ON CONFLICT (id) DO UPDATE SET max_active_seekers=$1, batch_size=$2, auto_admit=$3`,
		max, batch, auto); err != nil {
		t.Fatalf("set capacity: %v", err)
	}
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

func TestDisabled_EveryoneAdmitted(t *testing.T) {
	pool := deps(t)
	svc := NewService(NewRepo(pool), false)
	if err := svc.RequireAdmitted(context.Background(), acct(t, pool)); err != nil {
		t.Errorf("disabled gate = %v, want nil (everyone admitted)", err)
	}
}

func TestEnabled_GatesWhenFull(t *testing.T) {
	pool := deps(t)
	setCapacity(t, pool, 0, 10, true) // zero capacity -> nobody auto-admitted
	svc := NewService(NewRepo(pool), true)
	ctx := context.Background()
	a := acct(t, pool)

	if err := svc.RequireAdmitted(ctx, a); !errors.Is(err, ErrWaitlisted) {
		t.Fatalf("gate = %v, want ErrWaitlisted", err)
	}
	// Status auto-joined them with a position.
	e, err := svc.Status(ctx, a)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !e.Joined || e.Admitted || e.Position != 1 {
		t.Errorf("status = %+v, want joined+pending at position 1", e)
	}
}

func TestEnabled_AutoAdmitsWithinCapacity(t *testing.T) {
	pool := deps(t)
	setCapacity(t, pool, 25, 10, true)
	svc := NewService(NewRepo(pool), true)
	ctx := context.Background()
	a := acct(t, pool)

	// Room available -> the very first seek is admitted immediately.
	if err := svc.RequireAdmitted(ctx, a); err != nil {
		t.Errorf("gate with capacity = %v, want nil", err)
	}
	e, _ := svc.Status(ctx, a)
	if !e.Admitted {
		t.Errorf("expected admitted within capacity, got %+v", e)
	}
}

func TestAutoAdmitTick_PromotesOldestFirst(t *testing.T) {
	pool := deps(t)
	setCapacity(t, pool, 2, 10, true) // capacity 2
	svc := NewService(NewRepo(pool), true)
	ctx := context.Background()
	repo := NewRepo(pool)

	// Three pending, joined in order a1<a2<a3 (no auto-admit via Status — join direct).
	a1, a2, a3 := acct(t, pool), acct(t, pool), acct(t, pool)
	for _, a := range []uuid.UUID{a1, a2, a3} {
		if err := repo.Join(ctx, a, "organic"); err != nil {
			t.Fatalf("join: %v", err)
		}
	}
	// Stagger join times so order is deterministic.
	_, _ = pool.Exec(ctx, `UPDATE waitlist SET joined_at = now() - interval '30 min' WHERE account_id=$1`, a1)
	_, _ = pool.Exec(ctx, `UPDATE waitlist SET joined_at = now() - interval '20 min' WHERE account_id=$1`, a2)
	_, _ = pool.Exec(ctx, `UPDATE waitlist SET joined_at = now() - interval '10 min' WHERE account_id=$1`, a3)

	admitted, err := svc.AutoAdmitTick(ctx)
	if err != nil {
		t.Fatalf("tick: %v", err)
	}
	if len(admitted) != 2 {
		t.Fatalf("admitted %d, want 2 (capacity)", len(admitted))
	}
	// a1 and a2 (oldest) admitted; a3 still pending at position 1.
	if e, _ := repo.Get(ctx, a3); e.Admitted {
		t.Errorf("a3 should still be pending")
	} else if e.Position != 1 {
		t.Errorf("a3 position = %d, want 1 (front of remaining queue)", e.Position)
	}
	// A second tick has no room.
	more, _ := svc.AutoAdmitTick(ctx)
	if len(more) != 0 {
		t.Errorf("second tick admitted %d, want 0 (full)", len(more))
	}
}

func TestAdmit_SkipsTheLine(t *testing.T) {
	pool := deps(t)
	setCapacity(t, pool, 0, 10, true) // full
	svc := NewService(NewRepo(pool), true)
	ctx := context.Background()
	a := acct(t, pool)

	// Full -> gated.
	if err := svc.RequireAdmitted(ctx, a); !errors.Is(err, ErrWaitlisted) {
		t.Fatalf("expected gated, got %v", err)
	}
	// Becoming a listener admits them despite zero capacity.
	if err := svc.Admit(ctx, a); err != nil {
		t.Fatalf("admit: %v", err)
	}
	if err := svc.RequireAdmitted(ctx, a); err != nil {
		t.Errorf("after skip-the-line gate = %v, want nil", err)
	}
}
