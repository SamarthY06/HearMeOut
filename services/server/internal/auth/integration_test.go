package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hearmeout/hearmeout/services/server/internal/auth/social"
)

// These tests require a live Postgres. They are skipped unless
// HMO_TEST_DATABASE_URL is set. (Social login needs no Redis.)

// fakeVerifier returns a fixed Identity regardless of the token, so the social
// login flow can be exercised without contacting a real provider.
type fakeVerifier struct{ id social.Identity }

func (f fakeVerifier) Verify(_ context.Context, _ string) (social.Identity, error) {
	return f.id, nil
}

// captureMailer records the emails it is asked to send.
type captureMailer struct {
	mu   sync.Mutex
	sent []string // recipient addresses
}

func (m *captureMailer) Send(_ context.Context, to, _ /*subject*/, _ /*html*/, _ /*text*/ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, to)
	return nil
}

func (m *captureMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect pg: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE accounts, profiles RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

// newService builds an auth service wired for Google social login with the given
// identity, a phone validator, and a capturing mailer.
func newService(t *testing.T, id social.Identity) (*Service, *captureMailer) {
	pool := testPool(t)
	svc := NewService(NewRepo(pool), NewTokenIssuer("test-key"), "test-hmac")
	svc.SetSocialVerifiers(fakeVerifier{id: id}, nil)
	svc.SetPhoneValidator(NewPhoneValidator("IN", nil))
	mailer := &captureMailer{}
	svc.SetMailer(mailer)
	return svc, mailer
}

func TestSocial_LoginCreatesAccountOnce(t *testing.T) {
	id := social.Identity{Provider: "google", Subject: "google-sub-1", Email: "a@example.com", EmailVerified: true}
	svc, mailer := newService(t, id)
	ctx := context.Background()

	acc, tokens, err := svc.LoginWithGoogle(ctx, "token")
	if err != nil {
		t.Fatalf("LoginWithGoogle: %v", err)
	}
	if acc.Alias == "" || tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatalf("unexpected login result: %+v", acc)
	}
	if mailer.count() != 1 {
		t.Errorf("welcome emails after first login = %d, want 1", mailer.count())
	}

	// Same identity -> same account, and no second welcome email.
	acc2, _, err := svc.LoginWithGoogle(ctx, "token")
	if err != nil {
		t.Fatalf("second login: %v", err)
	}
	if acc2.ID != acc.ID {
		t.Errorf("returning user got different account: %s vs %s", acc.ID, acc2.ID)
	}
	if mailer.count() != 1 {
		t.Errorf("welcome emails after second login = %d, want 1 (once only)", mailer.count())
	}
}

func TestSocial_DisabledProvider(t *testing.T) {
	svc, _ := newService(t, social.Identity{Provider: "google", Subject: "x"})
	// Apple was never configured.
	if _, _, err := svc.LoginWithApple(context.Background(), "token"); err != ErrProviderDisabled {
		t.Errorf("apple login error = %v, want ErrProviderDisabled", err)
	}
}

func TestSocial_SetPhone(t *testing.T) {
	id := social.Identity{Provider: "google", Subject: "google-sub-2", Email: "b@example.com", EmailVerified: true}
	svc, _ := newService(t, id)
	ctx := context.Background()
	acc, _, err := svc.LoginWithGoogle(ctx, "token")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	// A malformed number is rejected.
	if _, err := svc.SetPhone(ctx, acc.ID, "12345"); err == nil {
		t.Error("expected invalid phone to be rejected")
	}
	// A valid Indian mobile number is accepted and canonicalised to E.164.
	e164, err := svc.SetPhone(ctx, acc.ID, "9876543210")
	if err != nil {
		t.Fatalf("SetPhone valid: %v", err)
	}
	if e164 != "+919876543210" {
		t.Errorf("canonical phone = %q, want +919876543210", e164)
	}
}

func TestSocial_RefreshAndMe(t *testing.T) {
	id := social.Identity{Provider: "google", Subject: "google-sub-3", Email: "c@example.com", EmailVerified: true}
	svc, _ := newService(t, id)
	ctx := context.Background()
	acc, tokens, err := svc.LoginWithGoogle(ctx, "token")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	newTokens, err := svc.Refresh(ctx, tokens.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if newTokens.AccessToken == "" {
		t.Error("refresh returned empty access token")
	}
	got, err := svc.Me(ctx, acc.ID)
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if got.ID != acc.ID {
		t.Errorf("Me returned %s, want %s", got.ID, acc.ID)
	}
	// Refreshing with an access token must fail.
	if _, err := svc.Refresh(ctx, tokens.AccessToken); err == nil {
		t.Error("refresh with access token should fail")
	}
}

// TestRevocation_SuspendedOrDeletedAccount proves the token-revocation fix
// (Strix vuln-0003): once an account is suspended or deleted, its previously
// issued — still cryptographically valid — access and refresh tokens must stop
// working, on both the auth middleware (GET /v1/me) and the refresh exchange
// (POST /v1/auth/refresh). An active account is the control: both paths pass.
func TestRevocation_SuspendedOrDeletedAccount(t *testing.T) {
	id := social.Identity{Provider: "google", Subject: "google-sub-revoke", Email: "revoke@example.com", EmailVerified: true}
	svc, _ := newService(t, id)
	h := NewHandler(svc)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	ctx := context.Background()

	acc, tokens, err := svc.LoginWithGoogle(ctx, "token")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	// GET /v1/me with a bearer access token -> HTTP status (exercises middleware).
	getMe := func(access string) int {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/me", nil)
		req.Header.Set("Authorization", "Bearer "+access)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("me request: %v", err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	// POST /v1/auth/refresh -> HTTP status (exercises the refresh exchange).
	doRefresh := func(refresh string) int {
		resp := postJSON(t, ts.URL+"/v1/auth/refresh", map[string]string{"refresh_token": refresh})
		resp.Body.Close()
		return resp.StatusCode
	}
	// setStatus flips the account's status directly (mirrors admin suspend and the
	// deleted tombstone) so the revocation check is tested independent of the
	// delete/suspend plumbing.
	setStatus := func(status string) {
		if _, err := svc.repo.pool.Exec(ctx,
			`UPDATE accounts SET status = $2::account_status WHERE id = $1`, acc.ID, status); err != nil {
			t.Fatalf("set status %s: %v", status, err)
		}
	}

	// Control: an active account passes both paths.
	if code := getMe(tokens.AccessToken); code != http.StatusOK {
		t.Errorf("active GET /v1/me = %d, want 200", code)
	}
	if code := doRefresh(tokens.RefreshToken); code != http.StatusOK {
		t.Errorf("active refresh = %d, want 200", code)
	}
	if _, err := svc.Refresh(ctx, tokens.RefreshToken); err != nil {
		t.Errorf("active service Refresh: %v", err)
	}

	// Suspended: the same valid tokens are rejected on both paths.
	setStatus("suspended")
	if code := getMe(tokens.AccessToken); code != http.StatusUnauthorized {
		t.Errorf("suspended GET /v1/me = %d, want 401", code)
	}
	if code := doRefresh(tokens.RefreshToken); code != http.StatusUnauthorized {
		t.Errorf("suspended refresh = %d, want 401", code)
	}
	if _, err := svc.Refresh(ctx, tokens.RefreshToken); err == nil {
		t.Error("suspended service Refresh should fail, got nil error")
	}

	// Deleted (soft-delete tombstone): identical enforcement.
	setStatus("deleted")
	if code := getMe(tokens.AccessToken); code != http.StatusUnauthorized {
		t.Errorf("deleted GET /v1/me = %d, want 401", code)
	}
	if code := doRefresh(tokens.RefreshToken); code != http.StatusUnauthorized {
		t.Errorf("deleted refresh = %d, want 401", code)
	}
	if _, err := svc.Refresh(ctx, tokens.RefreshToken); err == nil {
		t.Error("deleted service Refresh should fail, got nil error")
	}
}

func TestHandler_HTTPFlow(t *testing.T) {
	id := social.Identity{Provider: "google", Subject: "google-sub-4", Email: "d@example.com", EmailVerified: true}
	svc, _ := newService(t, id)
	h := NewHandler(svc)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	var out struct {
		Account accountDTO `json:"account"`
		Tokens  TokenPair  `json:"tokens"`
	}
	resp := postJSON(t, ts.URL+"/v1/auth/google", map[string]string{"id_token": "token"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("google login status = %d, want 200", resp.StatusCode)
	}
	decodeBody(t, resp, &out)
	if out.Tokens.AccessToken == "" {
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
	req.Header.Set("Authorization", "Bearer "+out.Tokens.AccessToken)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("me request: %v", err)
	}
	if r.StatusCode != http.StatusOK {
		t.Errorf("me with token = %d, want 200", r.StatusCode)
	}
	r.Body.Close()

	// The retired OTP route must no longer exist.
	resp = postJSON(t, ts.URL+"/v1/auth/otp/verify", map[string]string{"phone": "+910000000000", "code": "123456"})
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("retired otp route status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
}

// TestSocial_DeleteFreesIdentity verifies that SoftDelete archives the account
// but unlinks the social identity, so signing in again with the same Google
// identity provisions a genuinely fresh account: the old flags (agreement
// acceptance, onboarding, listener capability) do not carry over, so the T&C
// gate and onboarding fire again.
func TestSocial_DeleteFreesIdentity(t *testing.T) {
	id := social.Identity{Provider: "google", Subject: "google-sub-del", Email: "del@example.com", EmailVerified: true}
	svc, _ := newService(t, id)
	ctx := context.Background()

	acc1, _, err := svc.LoginWithGoogle(ctx, "token")
	if err != nil {
		t.Fatalf("first login: %v", err)
	}
	// Simulate a fully onboarded user: accept the seeker agreement.
	if _, err := svc.AcceptAgreement(ctx, acc1.ID, "seeker"); err != nil {
		t.Fatalf("accept agreement: %v", err)
	}
	accepted, err := svc.Me(ctx, acc1.ID)
	if err != nil {
		t.Fatalf("me after accept: %v", err)
	}
	if !accepted.SeekerAgreementAccepted {
		t.Fatalf("precondition: seeker agreement not recorded")
	}

	// Delete the account.
	if err := svc.DeleteMe(ctx, acc1.ID); err != nil {
		t.Fatalf("DeleteMe: %v", err)
	}
	// The archived account is now tombstoned; GET /v1/me on the old id reflects it.
	if gone, err := svc.Me(ctx, acc1.ID); err != nil {
		t.Fatalf("me on deleted id: %v", err)
	} else if gone.Status != "deleted" {
		t.Errorf("deleted account status = %q, want deleted", gone.Status)
	}

	// Signing in again with the SAME identity must mint a brand-new account.
	acc2, _, err := svc.LoginWithGoogle(ctx, "token")
	if err != nil {
		t.Fatalf("re-login after delete: %v", err)
	}
	if acc2.ID == acc1.ID {
		t.Fatalf("re-login returned the archived account %s; identity was not freed", acc1.ID)
	}
	if acc2.SeekerAgreementAccepted {
		t.Error("fresh account has seeker agreement accepted; T&C gate would be skipped")
	}
	if acc2.Onboarded {
		t.Error("fresh account is marked onboarded; onboarding would be skipped")
	}
	if acc2.IsListener || acc2.ListenerVerified {
		t.Error("fresh account inherited listener capability")
	}
	if acc2.Status != "active" {
		t.Errorf("fresh account status = %q, want active", acc2.Status)
	}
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
