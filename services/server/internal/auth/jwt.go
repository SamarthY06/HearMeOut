package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// TokenType distinguishes access and refresh tokens.
type TokenType string

const (
	AccessToken  TokenType = "access"
	RefreshToken TokenType = "refresh"

	accessTTL  = 15 * time.Minute
	refreshTTL = 30 * 24 * time.Hour
)

// ErrInvalidToken is returned for any invalid/expired/wrong-type token.
var ErrInvalidToken = errors.New("auth: invalid token")

// Claims is the JWT payload for Hear Me Out tokens.
type Claims struct {
	Role  string    `json:"role"`
	Alias string    `json:"alias,omitempty"`
	Type  TokenType `json:"typ"`
	jwt.RegisteredClaims
}

// TokenIssuer mints and verifies JWTs with a symmetric key (HS256).
type TokenIssuer struct {
	key   []byte
	now   func() time.Time // injectable for tests
}

// NewTokenIssuer creates an issuer from the signing key.
func NewTokenIssuer(signingKey string) *TokenIssuer {
	return &TokenIssuer{key: []byte(signingKey), now: time.Now}
}

// TokenPair is an access + refresh token pair.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"` // access token TTL seconds
}

// Issue mints a fresh access+refresh pair for an account.
func (ti *TokenIssuer) Issue(accountID uuid.UUID, role, alias string) (TokenPair, error) {
	access, err := ti.sign(accountID, role, alias, AccessToken, accessTTL)
	if err != nil {
		return TokenPair{}, err
	}
	refresh, err := ti.sign(accountID, role, alias, RefreshToken, refreshTTL)
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: access, RefreshToken: refresh, ExpiresIn: int64(accessTTL.Seconds())}, nil
}

func (ti *TokenIssuer) sign(accountID uuid.UUID, role, alias string, typ TokenType, ttl time.Duration) (string, error) {
	now := ti.now()
	claims := Claims{
		Role:  role,
		Alias: alias,
		Type:  typ,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   accountID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			ID:        uuid.NewString(),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(ti.key)
}

// Parse validates a token, enforces the expected type, and returns its claims.
func (ti *TokenIssuer) Parse(tokenStr string, expected TokenType) (*Claims, error) {
	claims := &Claims{}
	tok, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return ti.key, nil
	}, jwt.WithTimeFunc(ti.now))
	if err != nil || !tok.Valid {
		return nil, ErrInvalidToken
	}
	if claims.Type != expected {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
