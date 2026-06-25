package discovery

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
	if _, err := pool.Exec(ctx, `TRUNCATE accounts, profiles, listeners RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func makeListener(t *testing.T, pool *pgxpool.Pool, alias, gender string, langs, topics []string, verified bool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	h := uuid.New()
	status := "pending"
	if verified {
		status = "verified"
	}
	// Discovery now gates on the account-level identity status.
	if err := pool.QueryRow(ctx,
		`INSERT INTO accounts (phone_hash, role, verification_status) VALUES ($1,'seeker',$2::verification_status) RETURNING id`,
		h[:], status).Scan(&id); err != nil {
		t.Fatalf("account: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO profiles (account_id, alias, gender, languages, topics, onboarded)
		 VALUES ($1,$2,$3::gender_type,$4,$5,true)`, id, alias, gender, langs, topics); err != nil {
		t.Fatalf("profile: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO listeners (account_id, bio, verification_status) VALUES ($1,'hi',$2::verification_status)`,
		id, status); err != nil {
		t.Fatalf("listener: %v", err)
	}
	return id
}

func TestDiscovery_ListFilters(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool)
	ctx := context.Background()

	self := makeListener(t, pool, "Self", "male", []string{"Hindi"}, []string{"Work"}, true)
	makeListener(t, pool, "Meera", "female", []string{"Hindi", "Marathi"}, []string{"Anxiety"}, true)
	makeListener(t, pool, "Kabir", "male", []string{"Punjabi"}, []string{"Studies"}, true)
	makeListener(t, pool, "Hidden", "female", []string{"English"}, []string{"Grief"}, false) // unverified

	// No filters: verified, excluding self and the unverified one -> Meera, Kabir.
	all, err := repo.List(ctx, self, Filters{}, 100)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("List() = %d cards, want 2 (got %+v)", len(all), all)
	}
	for _, c := range all {
		if c.ID == self.String() {
			t.Error("self should be excluded")
		}
		if c.Alias == "Hidden" {
			t.Error("unverified listener should be excluded")
		}
	}

	// Gender filter.
	women, _ := repo.List(ctx, self, Filters{Gender: "female"}, 100)
	if len(women) != 1 || women[0].Alias != "Meera" {
		t.Errorf("gender filter = %+v, want [Meera]", women)
	}

	// Language filter.
	punjabi, _ := repo.List(ctx, self, Filters{Language: "Punjabi"}, 100)
	if len(punjabi) != 1 || punjabi[0].Alias != "Kabir" {
		t.Errorf("language filter = %+v, want [Kabir]", punjabi)
	}

	// Topic filter.
	anxiety, _ := repo.List(ctx, self, Filters{Topic: "Anxiety"}, 100)
	if len(anxiety) != 1 || anxiety[0].Alias != "Meera" {
		t.Errorf("topic filter = %+v, want [Meera]", anxiety)
	}
}
