package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// These tests require a live Postgres + Redis. They are skipped unless
// HMO_TEST_DATABASE_URL and HMO_TEST_REDIS_ADDR are set.

func testDeps(t *testing.T) (*pgxpool.Pool, *redis.Client) {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	raddr := os.Getenv("HMO_TEST_REDIS_ADDR")
	if dsn == "" || raddr == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL and HMO_TEST_REDIS_ADDR")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect pg: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE accounts, profiles RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: raddr})
	if err := rdb.FlushDB(ctx).Err(); err != nil {
		t.Fatalf("flush redis: %v", err)
	}
	t.Cleanup(func() { pool.Close(); _ = rdb.Close() })
	return pool, rdb
}

func newService(t *testing.T) (*Service, *MockSMSSender) {
	pool, rdb := testDeps(t)
	sms := NewMockSMSSender(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	svc := NewService(
		NewRepo(pool),
		NewOTPService(rdb, sms, ""),
		NewTokenIssuer("test-key"),
		"test-hmac",
	)
	return svc, sms
}

func TestOTP_RequestVerifyFlow(t *testing.T) {
	svc, sms := newService(t)
	ctx := context.Background()
	phone := "+919876500001"

	if err := svc.RequestOTP(ctx, phone); err != nil {
		t.Fatalf("RequestOTP: %v", err)
	}
	code := sms.LastCode[phone]
	if len(code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", code)
	}

	// wrong code fails
	if _, _, err := svc.VerifyOTP(ctx, phone, "seeker", "000000"); err == nil {
		t.Error("expected wrong code to fail")
	}
	// correct code succeeds and creates an account
	acc, tokens, err := svc.VerifyOTP(ctx, phone, "seeker", code)
	if err != nil {
		t.Fatalf("VerifyOTP: %v", err)
	}
	if acc.Role != "seeker" || acc.Alias == "" {
		t.Errorf("unexpected account: %+v", acc)
	}
	if tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Error("expected non-empty tokens")
	}

	// code is single-use: re-verify should now report expired
	if _, _, err := svc.VerifyOTP(ctx, phone, "seeker", code); err == nil {
		t.Error("expected expired error on reused code")
	}
}

func TestOTP_Cooldown(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()
	phone := "+919876500002"
	if err := svc.RequestOTP(ctx, phone); err != nil {
		t.Fatalf("first request: %v", err)
	}
	if err := svc.RequestOTP(ctx, phone); err != ErrOTPTooSoon {
		t.Errorf("second request error = %v, want ErrOTPTooSoon", err)
	}
}

func TestAuth_ReturningUserSameAccount(t *testing.T) {
	svc, sms := newService(t)
	ctx := context.Background()
	phone := "+919876500003"

	login := func() Account {
		if err := svc.RequestOTP(ctx, phone); err != nil {
			// clear cooldown by flushing handled per-call? cooldown blocks; use distinct flow
			t.Fatalf("request: %v", err)
		}
		acc, _, err := svc.VerifyOTP(ctx, phone, "listener", sms.LastCode[phone])
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		return acc
	}
	first := login()
	// successful verify clears cooldown, so a second login is allowed
	second := login()
	if first.ID != second.ID {
		t.Errorf("returning user got different account: %s vs %s", first.ID, second.ID)
	}
}

func TestAuth_RefreshAndMe(t *testing.T) {
	svc, sms := newService(t)
	ctx := context.Background()
	phone := "+919876500004"
	_ = svc.RequestOTP(ctx, phone)
	acc, tokens, err := svc.VerifyOTP(ctx, phone, "seeker", sms.LastCode[phone])
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	// refresh
	newTokens, err := svc.Refresh(ctx, tokens.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if newTokens.AccessToken == "" {
		t.Error("refresh returned empty access token")
	}
	// me
	got, err := svc.Me(ctx, acc.ID)
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if got.ID != acc.ID {
		t.Errorf("Me returned %s, want %s", got.ID, acc.ID)
	}
	// refresh with an access token must fail
	if _, err := svc.Refresh(ctx, tokens.AccessToken); err == nil {
		t.Error("refresh with access token should fail")
	}
}

func TestHandler_HTTPFlow(t *testing.T) {
	svc, sms := newService(t)
	h := NewHandler(svc)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	phone := "+919876500005"

	// request OTP
	resp := postJSON(t, ts.URL+"/v1/auth/otp/request", map[string]string{"phone": phone})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("otp request status = %d, want 202", resp.StatusCode)
	}

	// verify OTP
	var verifyOut struct {
		Account accountDTO `json:"account"`
		Tokens  TokenPair  `json:"tokens"`
	}
	resp = postJSON(t, ts.URL+"/v1/auth/otp/verify", map[string]string{
		"phone": phone, "role": "seeker", "code": sms.LastCode[phone],
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verify status = %d, want 200", resp.StatusCode)
	}
	decodeBody(t, resp, &verifyOut)
	if verifyOut.Tokens.AccessToken == "" {
		t.Fatal("no access token returned")
	}

	// /v1/me without token -> 401
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/me", nil)
	r, _ := http.DefaultClient.Do(req)
	if r.StatusCode != http.StatusUnauthorized {
		t.Errorf("me without token = %d, want 401", r.StatusCode)
	}
	r.Body.Close()

	// /v1/me with token -> 200
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+verifyOut.Tokens.AccessToken)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("me request: %v", err)
	}
	if r.StatusCode != http.StatusOK {
		t.Errorf("me with token = %d, want 200", r.StatusCode)
	}
	r.Body.Close()
}

func postJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

func decodeBody(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decode body: %v", err)
	}
}
