package profile

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testPool(t *testing.T) *pgxpool.Pool {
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
	if _, err := pool.Exec(ctx, `TRUNCATE accounts, profiles RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func seedAccount(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	h := uuid.New()
	if err := pool.QueryRow(ctx,
		`INSERT INTO accounts (phone_hash, role) VALUES ($1,'seeker') RETURNING id`, h[:]).Scan(&id); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO profiles (account_id, alias) VALUES ($1,'Calm River 1')`, id); err != nil {
		t.Fatalf("insert profile: %v", err)
	}
	return id
}

func TestProfile_GetAndUpdate(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool)
	ctx := context.Background()
	id := seedAccount(t, pool)

	got, err := repo.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Alias != "Calm River 1" {
		t.Errorf("alias = %q, want Calm River 1", got.Alias)
	}
	if len(got.Languages) != 0 || len(got.Topics) != 0 {
		t.Errorf("expected empty slices, got %+v", got)
	}

	city := "Gurgaon"
	alias := "Rahul"
	gender := "male"
	about := "I like long walks and listening."
	prompts := []Prompt{{Q: "A good day is", A: "coffee and quiet"}}
	updated, err := repo.Update(ctx, id, &alias, &gender, []string{"hi", "en"}, []string{"anxiety", "work"}, &city, &about, prompts, true)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(updated.Languages) != 2 || len(updated.Topics) != 2 {
		t.Errorf("update did not persist arrays: %+v", updated)
	}
	if updated.About == nil || *updated.About != about {
		t.Errorf("about not persisted: %+v", updated.About)
	}
	if len(updated.Prompts) != 1 || updated.Prompts[0].A != "coffee and quiet" {
		t.Errorf("prompts not persisted: %+v", updated.Prompts)
	}
	if updated.City == nil || *updated.City != "Gurgaon" {
		t.Errorf("city not persisted: %+v", updated.City)
	}
	if updated.Alias != "Rahul" {
		t.Errorf("alias not updated: %q", updated.Alias)
	}
	if updated.Gender == nil || *updated.Gender != "male" {
		t.Errorf("gender not persisted: %+v", updated.Gender)
	}
	if !updated.Onboarded {
		t.Errorf("onboarded should be true after wizard finish")
	}
}

func TestProfile_BecomeListener(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool)
	ctx := context.Background()
	id := seedAccount(t, pool)

	if ok, _ := repo.IsVerifiedListener(ctx, id); ok {
		t.Fatal("new account should not be a verified listener")
	}
	if err := repo.BecomeListener(ctx, id, "I'm here to listen", true); err != nil {
		t.Fatalf("BecomeListener: %v", err)
	}
	ok, err := repo.IsVerifiedListener(ctx, id)
	if err != nil || !ok {
		t.Fatalf("expected verified listener, got ok=%v err=%v", ok, err)
	}
	prof, _ := repo.Get(ctx, id)
	if !prof.IsListener || prof.Bio == nil || *prof.Bio != "I'm here to listen" {
		t.Errorf("listener profile not reflected: %+v", prof)
	}
}

func TestProfile_UpdateMissing(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool)
	if _, err := repo.Update(context.Background(), uuid.New(), nil, nil, nil, nil, nil, nil, nil, false); err != ErrNotFound {
		t.Errorf("update missing = %v, want ErrNotFound", err)
	}
}
