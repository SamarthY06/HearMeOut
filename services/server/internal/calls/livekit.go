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

// roomAgentDispatch mirrors LiveKit's RoomAgentDispatch: it names an agent to
// explicitly dispatch into the room. Field names are the protojson (camelCase)
// form the LiveKit server parses out of the token's roomConfig claim.
type roomAgentDispatch struct {
	AgentName string `json:"agentName"`
}

// roomConfiguration mirrors the parts of LiveKit's RoomConfiguration we use: the
// list of agents to dispatch when the room is first created. Embedded in the join
// token's "roomConfig" claim. We deliberately omit RoomAgentDispatch.metadata to
// stay compatible across server versions (some reject the field); the agent reads
// everything it needs from /internal/v1/ai/context keyed by the room = session id.
type roomConfiguration struct {
	Agents []roomAgentDispatch `json:"agents,omitempty"`
}

// lkClaims is a LiveKit access token. LiveKit verifies HS256 JWTs whose issuer
// is the API key and signature is the API secret.
type lkClaims struct {
	Name       string             `json:"name,omitempty"`
	Video      videoGrant         `json:"video"`
	RoomConfig *roomConfiguration `json:"roomConfig,omitempty"`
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
// the given room (= session id), identity is the UUID only (no PII). No agent is
// dispatched, so human call rooms never get the AI companion.
func (m *LiveKitMinter) RoomToken(identity, name, room string, ttl time.Duration) (string, error) {
	return m.mint(identity, name, callGrant(room), nil, ttl)
}

// RoomTokenWithAgent is RoomToken plus an EXPLICIT dispatch of the named LiveKit
// agent into the room when it is first created. Used only for AI-companion rooms:
// the companion worker registers under this name (so LiveKit no longer auto-joins
// every room), and the seeker's token is what creates the AI room, so the agent
// is dispatched exactly once, and only ever to AI sessions.
func (m *LiveKitMinter) RoomTokenWithAgent(identity, name, room, agentName string, ttl time.Duration) (string, error) {
	rc := &roomConfiguration{Agents: []roomAgentDispatch{{AgentName: agentName}}}
	return m.mint(identity, name, callGrant(room), rc, ttl)
}

// callGrant is the standard audio publish+subscribe grant for a call room.
func callGrant(room string) videoGrant {
	return videoGrant{
		Room:         room,
		RoomJoin:     true,
		CanPublish:   true,
		CanSubscribe: true,
	}
}

func (m *LiveKitMinter) mint(identity, name string, grant videoGrant, rc *roomConfiguration, ttl time.Duration) (string, error) {
	now := m.now()
	claims := lkClaims{
		Name:       name,
		Video:      grant,
		RoomConfig: rc,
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
