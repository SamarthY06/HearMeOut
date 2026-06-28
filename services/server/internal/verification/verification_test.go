package verification

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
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
	if _, err := pool.Exec(ctx, `TRUNCATE accounts, profiles, verifications RESTART IDENTITY CASCADE`); err != nil {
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
	return id
}

func TestVerification_StatusAndSubmit(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool)
	ctx := context.Background()
	id := seedAccount(t, pool)

	// Never submitted -> empty status.
	if s, err := repo.Status(ctx, id); err != nil || s != "" {
		t.Fatalf("initial status = %q err=%v, want empty", s, err)
	}

	// Dev auto-verify path.
	status, err := repo.Submit(ctx, id, "selfies/x.jpg", "image/jpeg", "selfie", "", true)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if status != "verified" {
		t.Errorf("auto-verify status = %q, want verified", status)
	}
	if s, _ := repo.Status(ctx, id); s != "verified" {
		t.Errorf("status after auto-verify = %q, want verified", s)
	}

	// Prod path on a second account stays pending.
	id2 := seedAccount(t, pool)
	if status, err := repo.Submit(ctx, id2, "selfies/y.jpg", "image/jpeg", "selfie", "", false); err != nil || status != "pending" {
		t.Fatalf("prod submit status = %q err=%v, want pending", status, err)
	}
}

func TestVerification_RequireVerifiedGate(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool)
	ctx := context.Background()
	id := seedAccount(t, pool)

	issuer := auth.NewTokenIssuer("test-key")
	pair, err := issuer.Issue(id, "seeker", "alias")
	if err != nil {
		t.Fatalf("mint token: %v", err)
	}

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mw := auth.NewService(auth.NewRepo(pool), nil, issuer, "test-hmac").Middleware()
	handler := mw(RequireVerified(repo)(ok))

	req := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/v1/listeners", nil)
		r.Header.Set("Authorization", "Bearer "+pair.AccessToken)
		return r
	}

	// Unverified -> 403 verification_required.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unverified gate = %d, want 403", rec.Code)
	}

	// Verify, then the gate lets the request through.
	if _, err := repo.Submit(ctx, id, "selfies/z.jpg", "image/jpeg", "selfie", "", true); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req())
	if rec.Code != http.StatusOK {
		t.Fatalf("verified gate = %d, want 200", rec.Code)
	}
}
