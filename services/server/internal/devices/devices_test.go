package devices

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	if _, err := pool.Exec(context.Background(), `TRUNCATE accounts, profiles, device_tokens RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func seedAccount(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	h := uuid.New()
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO accounts (phone_hash, role) VALUES ($1,'listener') RETURNING id`, h[:]).Scan(&id); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	return id
}

func TestRepo_UpsertAndList(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool)
	ctx := context.Background()
	acc := seedAccount(t, pool)

	if err := repo.Upsert(ctx, acc, Device{Platform: "android", FCMToken: "tok1"}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// upsert same platform updates rather than duplicates
	if err := repo.Upsert(ctx, acc, Device{Platform: "android", FCMToken: "tok2"}); err != nil {
		t.Fatalf("upsert update: %v", err)
	}
	if err := repo.Upsert(ctx, acc, Device{Platform: "ios", VoIPToken: "voip1"}); err != nil {
		t.Fatalf("upsert ios: %v", err)
	}

	devs, err := repo.ListByAccount(ctx, acc)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(devs) != 2 {
		t.Fatalf("device count = %d, want 2 (android upserted, ios added)", len(devs))
	}
	for _, d := range devs {
		if d.Platform == "android" && d.FCMToken != "tok2" {
			t.Errorf("android token = %q, want tok2 (updated)", d.FCMToken)
		}
	}
}

func TestHTTP_RegisterDevice(t *testing.T) {
	pool := testPool(t)
	acc := seedAccount(t, pool)
	issuer := auth.NewTokenIssuer("k")
	authSvc := auth.NewService(auth.NewRepo(nil), nil, issuer, "hmac")
	h := NewHandler(NewRepo(pool), authSvc.Middleware())
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	pair, _ := issuer.Issue(acc, "listener", "alias")

	do := func(token, body string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/devices", strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("req: %v", err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if code := do(pair.AccessToken, `{"platform":"android","fcm_token":"abc"}`); code != http.StatusOK {
		t.Errorf("register = %d, want 200", code)
	}
	if code := do(pair.AccessToken, `{"platform":"windows","fcm_token":"abc"}`); code != http.StatusBadRequest {
		t.Errorf("bad platform = %d, want 400", code)
	}
	if code := do(pair.AccessToken, `{"platform":"android"}`); code != http.StatusBadRequest {
		t.Errorf("no token = %d, want 400", code)
	}
	if code := do("", `{"platform":"android","fcm_token":"abc"}`); code != http.StatusUnauthorized {
		t.Errorf("unauth = %d, want 401", code)
	}
}
