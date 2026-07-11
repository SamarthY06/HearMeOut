package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hearmeout/hearmeout/services/server/internal/auth/social"
)

// stubVerifier lets the allowlist tests drive the Google path without a real
// Google ID token (or network).
type stubVerifier struct {
	ident social.Identity
	err   error
}

func (s stubVerifier) Verify(_ context.Context, _ string) (social.Identity, error) {
	return s.ident, s.err
}

func postGoogle(t *testing.T, h *Handler) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/auth/google",
		strings.NewReader(`{"id_token":"any"}`))
	rec := httptest.NewRecorder()
	h.googleLogin(rec, req)
	return rec
}

// TestGoogleLogin_Allowlist covers the gate that runs BEFORE any admin-row
// lookup, so no database is required. The success path (which issues a token and
// touches the admins table) is exercised by the DB-backed suite.
func TestGoogleLogin_Allowlist(t *testing.T) {
	verified := stubVerifier{ident: social.Identity{Email: "Ops@Example.com", EmailVerified: true}}

	// Empty/unset allowlist must reject everyone: the path never fails open.
	t.Run("empty allowlist -> 403", func(t *testing.T) {
		h := NewHandler(nil, NewTokenIssuer("k"), nil)
		h.SetGoogleAuth(verified, nil, "admin")
		if code := postGoogle(t, h).Code; code != http.StatusForbidden {
			t.Fatalf("code = %d, want 403", code)
		}
	})

	// A verified email that is not allow-listed is rejected.
	t.Run("not in allowlist -> 403", func(t *testing.T) {
		h := NewHandler(nil, NewTokenIssuer("k"), nil)
		h.SetGoogleAuth(verified, []string{"someone-else@example.com"}, "admin")
		if code := postGoogle(t, h).Code; code != http.StatusForbidden {
			t.Fatalf("code = %d, want 403", code)
		}
	})

	// An allow-listed but unverified email is rejected at 401 (email_verified gate).
	t.Run("unverified email -> 401", func(t *testing.T) {
		h := NewHandler(nil, NewTokenIssuer("k"), nil)
		h.SetGoogleAuth(
			stubVerifier{ident: social.Identity{Email: "ops@example.com", EmailVerified: false}},
			[]string{"ops@example.com"}, "admin")
		if code := postGoogle(t, h).Code; code != http.StatusUnauthorized {
			t.Fatalf("code = %d, want 401", code)
		}
	})

	// A failed token verification is a 401.
	t.Run("bad token -> 401", func(t *testing.T) {
		h := NewHandler(nil, NewTokenIssuer("k"), nil)
		h.SetGoogleAuth(stubVerifier{err: social.ErrInvalidToken}, []string{"ops@example.com"}, "admin")
		if code := postGoogle(t, h).Code; code != http.StatusUnauthorized {
			t.Fatalf("code = %d, want 401", code)
		}
	})

	// No verifier configured (Google admin login disabled) -> 401.
	t.Run("provider disabled -> 401", func(t *testing.T) {
		h := NewHandler(nil, NewTokenIssuer("k"), nil)
		if code := postGoogle(t, h).Code; code != http.StatusUnauthorized {
			t.Fatalf("code = %d, want 401", code)
		}
	})

	// Allowlist membership is case- and whitespace-insensitive on both sides.
	t.Run("normalization", func(t *testing.T) {
		h := NewHandler(nil, NewTokenIssuer("k"), nil)
		h.SetGoogleAuth(verified, []string{"  OPS@Example.com ", "", "  "}, "admin")
		if !h.emailAllowed("ops@example.com") {
			t.Fatal("expected normalized allowlist to match ops@example.com")
		}
		if h.emailAllowed("other@example.com") {
			t.Fatal("did not expect a match for other@example.com")
		}
	})
}
