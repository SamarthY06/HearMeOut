// Package realtime implements the Centrifugo-backed chat, presence and
// signaling layer: token minting, ephemeral message storage, and fan-out.
package realtime

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	connectionTokenTTL   = time.Hour
	subscriptionTokenTTL = 2 * time.Hour
)

// connClaims is a Centrifugo connection token (who you are).
type connClaims struct {
	jwt.RegisteredClaims
}

// subClaims is a Centrifugo subscription token (which channel you may join).
type subClaims struct {
	Channel string `json:"channel"`
	jwt.RegisteredClaims
}

// TokenMinter issues Centrifugo JWTs signed with the shared HMAC secret.
type TokenMinter struct {
	secret []byte
	now    func() time.Time
}

// NewTokenMinter builds a minter from the Centrifugo token HMAC secret.
func NewTokenMinter(secret string) *TokenMinter {
	return &TokenMinter{secret: []byte(secret), now: time.Now}
}

// ConnectionToken mints a Centrifugo connection token for a user.
func (m *TokenMinter) ConnectionToken(userID string) (string, time.Duration, error) {
	now := m.now()
	claims := connClaims{RegisteredClaims: jwt.RegisteredClaims{
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(connectionTokenTTL)),
	}}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
	return s, connectionTokenTTL, err
}

// SubscriptionToken mints a Centrifugo subscription token binding a user to a
// specific channel.
func (m *TokenMinter) SubscriptionToken(userID, channel string) (string, error) {
	now := m.now()
	claims := subClaims{
		Channel: channel,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(subscriptionTokenTTL)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
}
