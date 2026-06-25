package admin

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	adminTokenType = "admin"
	adminTTL       = 8 * time.Hour
)

// ErrInvalidToken is returned for any invalid/expired/wrong-type admin token.
var ErrInvalidToken = errors.New("admin: invalid token")

type adminClaims struct {
	Type     string `json:"typ"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

// TokenIssuer mints and verifies admin session tokens (HS256).
type TokenIssuer struct {
	key []byte
	now func() time.Time
}

// NewTokenIssuer builds an admin token issuer.
func NewTokenIssuer(key string) *TokenIssuer {
	return &TokenIssuer{key: []byte(key), now: time.Now}
}

// Issue mints an admin session token.
func (ti *TokenIssuer) Issue(adminID uuid.UUID, username string) (string, int64, error) {
	now := ti.now()
	claims := adminClaims{
		Type:     adminTokenType,
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   adminID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(adminTTL)),
			ID:        uuid.NewString(),
		},
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(ti.key)
	if err != nil {
		return "", 0, err
	}
	return tok, int64(adminTTL.Seconds()), nil
}

// Parse validates an admin token and returns the admin id + username.
func (ti *TokenIssuer) Parse(tokenStr string) (uuid.UUID, string, error) {
	claims := &adminClaims{}
	tok, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return ti.key, nil
	}, jwt.WithTimeFunc(ti.now))
	if err != nil || !tok.Valid || claims.Type != adminTokenType {
		return uuid.Nil, "", ErrInvalidToken
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, "", ErrInvalidToken
	}
	return id, claims.Username, nil
}
