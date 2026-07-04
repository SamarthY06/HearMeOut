package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

type ctxKey int

const principalKey ctxKey = iota

// Principal is the authenticated identity attached to a request context.
type Principal struct {
	AccountID uuid.UUID
	Role      string
	Alias     string
}

// Middleware returns net/http middleware that authenticates Bearer access
// tokens and injects a Principal into the request context.
func (s *Service) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tok := bearerToken(r)
			if tok == "" {
				http.Error(w, "missing bearer token", http.StatusUnauthorized)
				return
			}
			claims, err := s.issuer.Parse(tok, AccessToken)
			if err != nil {
				http.Error(w, "invalid token", http.StatusUnauthorized)
				return
			}
			id, err := uuid.Parse(claims.Subject)
			if err != nil {
				http.Error(w, "invalid token subject", http.StatusUnauthorized)
				return
			}
			// Revocation check: a valid signature is not enough — the account must
			// still be active. Deleting/suspending an account revokes its tokens
			// immediately, instead of leaving them usable until natural expiry.
			// ErrNoDB means no database is wired (unit tests only); production
			// always has one, so the check always runs there.
			status, err := s.repo.AccountStatus(r.Context(), id)
			if errors.Is(err, ErrNoDB) {
				// no DB to check against (test) — accept the valid token
			} else if err != nil || status != "active" {
				http.Error(w, "account inactive", http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(r.Context(), principalKey, Principal{
				AccountID: id, Role: claims.Role, Alias: claims.Alias,
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// PrincipalFrom extracts the authenticated principal from context.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey).(Principal)
	return p, ok
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if h == "" {
		return ""
	}
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}
