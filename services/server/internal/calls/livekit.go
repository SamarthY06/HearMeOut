package calls

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// videoGrant is the LiveKit access-token "video" claim.
type videoGrant struct {
	Room         string `json:"room,omitempty"`
	RoomJoin     bool   `json:"roomJoin,omitempty"`
	RoomList     bool   `json:"roomList,omitempty"`
	RoomCreate   bool   `json:"roomCreate,omitempty"`
	CanPublish   bool   `json:"canPublish,omitempty"`
	CanSubscribe bool   `json:"canSubscribe,omitempty"`
}

// lkClaims is a LiveKit access token. LiveKit verifies HS256 JWTs whose issuer
// is the API key and signature is the API secret.
type lkClaims struct {
	Name  string     `json:"name,omitempty"`
	Video videoGrant `json:"video"`
	jwt.RegisteredClaims
}

// LiveKitMinter mints LiveKit access tokens directly (HS256), avoiding a
// heavyweight SDK while staying wire-compatible with the LiveKit server.
type LiveKitMinter struct {
	apiKey    string
	apiSecret string
	now       func() time.Time
}

// NewLiveKitMinter builds a minter from the LiveKit API key/secret.
func NewLiveKitMinter(apiKey, apiSecret string) *LiveKitMinter {
	return &LiveKitMinter{apiKey: apiKey, apiSecret: apiSecret, now: time.Now}
}

// RoomToken mints a join token for a participant: audio publish + subscribe in
// the given room (= session id), identity is the UUID only (no PII).
func (m *LiveKitMinter) RoomToken(identity, name, room string, ttl time.Duration) (string, error) {
	return m.mint(identity, name, videoGrant{
		Room:         room,
		RoomJoin:     true,
		CanPublish:   true,
		CanSubscribe: true,
	}, ttl)
}

func (m *LiveKitMinter) mint(identity, name string, grant videoGrant, ttl time.Duration) (string, error) {
	now := m.now()
	claims := lkClaims{
		Name:  name,
		Video: grant,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.apiKey,
			Subject:   identity,
			NotBefore: jwt.NewNumericDate(now.Add(-10 * time.Second)),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(m.apiSecret))
}
