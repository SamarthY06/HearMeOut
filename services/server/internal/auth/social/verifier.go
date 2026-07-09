// Package social verifies OpenID Connect ID tokens from social sign-in
// providers (Google, Apple). Each provider publishes a JWKS of RSA public keys;
// we verify the token's RS256 signature against those keys and check the issuer,
// audience, and expiry, then return the verified Identity. This is the standard,
// self-contained way to trust a client-supplied ID token without a provider SDK.
package social

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ErrInvalidToken is returned when a token fails signature, issuer, audience, or
// expiry verification.
var ErrInvalidToken = errors.New("social: invalid token")

// Identity is the verified subject of a social ID token.
type Identity struct {
	Provider      string // "google" | "apple"
	Subject       string // stable per-provider user id (the JWT `sub`)
	Email         string // may be empty (e.g. Apple only returns it on first auth)
	EmailVerified bool
}

// Verifier verifies a provider ID token and returns its Identity.
type Verifier interface {
	Verify(ctx context.Context, rawToken string) (Identity, error)
}

// Option customises a verifier (primarily for testing: inject an HTTP client,
// clock, or JWKS URL).
type Option func(*oidcVerifier)

// WithHTTPClient overrides the HTTP client used to fetch the JWKS.
func WithHTTPClient(c *http.Client) Option { return func(v *oidcVerifier) { v.httpClient = c } }

// WithClock overrides the time source (for deterministic tests).
func WithClock(now func() time.Time) Option { return func(v *oidcVerifier) { v.now = now } }

// WithJWKSURL overrides the JWKS endpoint (for tests / self-hosted mirrors).
func WithJWKSURL(url string) Option { return func(v *oidcVerifier) { v.jwksURL = url } }

// WithJWKSCacheTTL overrides how long fetched keys are cached.
func WithJWKSCacheTTL(ttl time.Duration) Option { return func(v *oidcVerifier) { v.jwksTTL = ttl } }

// oidcVerifier verifies RS256 OIDC ID tokens against a provider JWKS.
type oidcVerifier struct {
	provider   string
	issuers    map[string]bool
	audience   string
	jwksURL    string
	jwksTTL    time.Duration
	httpClient *http.Client
	now        func() time.Time

	keys *jwksCache
}

// newOIDCVerifier builds a verifier for a provider. issuers is the set of
// acceptable `iss` values (Google publishes two), audience is our OAuth client
// id / app bundle id, defaultJWKSURL is the provider's key endpoint.
func newOIDCVerifier(provider string, issuers map[string]bool, audience, defaultJWKSURL string, opts ...Option) *oidcVerifier {
	v := &oidcVerifier{
		provider:   provider,
		issuers:    issuers,
		audience:   audience,
		jwksURL:    defaultJWKSURL,
		jwksTTL:    time.Hour,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		now:        time.Now,
	}
	for _, o := range opts {
		o(v)
	}
	v.keys = newJWKSCache(v.jwksURL, v.httpClient, v.jwksTTL, v.now)
	return v
}

// Verify checks the token's RS256 signature against the provider JWKS, then its
// audience, issuer, and expiry, and returns the verified Identity.
func (v *oidcVerifier) Verify(ctx context.Context, rawToken string) (Identity, error) {
	keyFunc := func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, fmt.Errorf("social: token missing kid")
		}
		return v.keys.key(ctx, kid)
	}

	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(rawToken, claims, keyFunc,
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithAudience(v.audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(v.now),
	)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}

	iss, _ := claims["iss"].(string)
	if !v.issuers[iss] {
		return Identity{}, fmt.Errorf("%w: unexpected issuer %q", ErrInvalidToken, iss)
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return Identity{}, fmt.Errorf("%w: missing subject", ErrInvalidToken)
	}
	email, _ := claims["email"].(string)

	return Identity{
		Provider:      v.provider,
		Subject:       sub,
		Email:         email,
		EmailVerified: parseEmailVerified(claims["email_verified"]),
	}, nil
}

// parseEmailVerified accepts the flag as a bool or a string ("true"/"false"),
// since Apple sends it as a string and Google as a bool.
func parseEmailVerified(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t == "true"
	default:
		return false
	}
}
