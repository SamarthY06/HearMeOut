package calls

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Domain errors.
var (
	ErrNotMember       = errors.New("calls: not a session member")
	ErrSessionNotFound = errors.New("calls: session not found")
	ErrNotCall         = errors.New("calls: session is not a call")
	ErrNotActive       = errors.New("calls: session is not active")
)

const (
	callTokenTTL = 2 * time.Hour
	turnCredTTL  = 2 * time.Hour
	ringTTLSec   = 20
	// aiCompanionAgentName is the registered name of the LiveKit AI-companion
	// worker (services/agent/companion.py). It MUST match that worker's
	// WorkerOptions(agent_name=...) so LiveKit routes the explicit dispatch. Only
	// AI (mode="ai") rooms embed it in the join token; human call rooms never do,
	// so the AI agent can only ever join AI sessions, never a human call.
	aiCompanionAgentName = "companion"
)

// SessionInfo is the minimal session data needed to authorize a call.
type SessionInfo struct {
	Seeker   uuid.UUID
	Listener uuid.UUID
	Mode     string
	Status   string
}

// SessionLookup loads session info (implemented by the session repo in main).
type SessionLookup interface {
	Lookup(ctx context.Context, sessionID uuid.UUID) (SessionInfo, error)
}

// SessionLookupFunc adapts a function to the SessionLookup interface.
type SessionLookupFunc func(ctx context.Context, sessionID uuid.UUID) (SessionInfo, error)

// Lookup implements SessionLookup.
func (f SessionLookupFunc) Lookup(ctx context.Context, id uuid.UUID) (SessionInfo, error) {
	return f(ctx, id)
}

// Publisher fans out events to a channel (implemented by events.Client).
type Publisher interface {
	Publish(ctx context.Context, channel string, data json.RawMessage) error
}

// Waker sends a push-to-wake notification to a callee (implemented by push.Pusher).
type Waker interface {
	Wake(ctx context.Context, calleeID, sessionID uuid.UUID, callerAlias string)
}

// CallToken is everything a client needs to join the media room anonymously.
type CallToken struct {
	LiveKitURL         string      `json:"livekit_url"`
	Room               string      `json:"room"`
	Token              string      `json:"token"`
	IceServers         []IceServer `json:"ice_servers"`
	IceTransportPolicy string      `json:"ice_transport_policy"`
}

// Service issues call tokens and rings the callee.
type Service struct {
	lk         *LiveKitMinter
	livekitURL string
	turnHost   string
	turnSecret string
	lookup     SessionLookup
	pub        Publisher
	waker      Waker
	now        func() time.Time
}

// NewService wires the calls service. waker may be nil (no push-to-wake).
func NewService(lk *LiveKitMinter, livekitURL, turnHost, turnSecret string, lookup SessionLookup, pub Publisher, waker Waker) *Service {
	return &Service{
		lk:         lk,
		livekitURL: livekitURL,
		turnHost:   turnHost,
		turnSecret: turnSecret,
		lookup:     lookup,
		pub:        pub,
		waker:      waker,
		now:        time.Now,
	}
}

// GetCallToken authorizes the caller as a session member, mints LiveKit + TURN
// credentials, and (when the seeker calls) rings the listener.
func (s *Service) GetCallToken(ctx context.Context, sessionID, userID uuid.UUID, alias string) (CallToken, error) {
	info, err := s.lookup.Lookup(ctx, sessionID)
	if err != nil {
		return CallToken{}, err
	}
	if userID != info.Seeker && userID != info.Listener {
		return CallToken{}, ErrNotMember
	}
	// Voice sessions ("call") and AI-companion sessions ("ai") both use LiveKit
	// rooms; chat-only sessions don't get a call token.
	if info.Mode != "call" && info.Mode != "ai" {
		return CallToken{}, ErrNotCall
	}
	if info.Status != "active" {
		return CallToken{}, ErrNotActive
	}

	// An AI session dispatches the companion agent into the room via the token;
	// a human call gets a plain token so no agent is ever dispatched into it.
	var token string
	if info.Mode == "ai" {
		token, err = s.lk.RoomTokenWithAgent(userID.String(), alias, sessionID.String(), aiCompanionAgentName, callTokenTTL)
	} else {
		token, err = s.lk.RoomToken(userID.String(), alias, sessionID.String(), callTokenTTL)
	}
	if err != nil {
		return CallToken{}, fmt.Errorf("calls: mint room token: %w", err)
	}

	// When our own TURN relay is configured (prod), force relay-only so peers
	// never exchange real IPs. Otherwise (dev / LiveKit Cloud) let the provider's
	// own ICE negotiate - the emulator and Cloud both supply reachable servers.
	ice := []IceServer{}
	policy := "all"
	if s.turnHost != "" {
		ice = append(ice, buildICEServers(s.turnHost, s.turnSecret, sessionID.String(), s.now().Add(turnCredTTL)))
		policy = "relay"
	}

	// The seeker initiates: ring the listener (in-app channel + push-to-wake).
	if userID == info.Seeker {
		if s.pub != nil {
			s.ring(ctx, info.Listener, sessionID, alias)
		}
		if s.waker != nil {
			s.waker.Wake(ctx, info.Listener, sessionID, alias)
		}
	}

	return CallToken{
		LiveKitURL:         s.livekitURL,
		Room:               sessionID.String(),
		Token:              token,
		IceServers:         ice,
		IceTransportPolicy: policy,
	}, nil
}

func (s *Service) ring(ctx context.Context, listenerID, sessionID uuid.UUID, seekerAlias string) {
	payload, err := json.Marshal(map[string]any{
		"type":         "ring",
		"sessionId":    sessionID.String(),
		"mode":         "call",
		"seekerAlias":  seekerAlias,
		"expiresInSec": ringTTLSec,
	})
	if err != nil {
		return
	}
	// Best-effort: a ring failure shouldn't block the caller's own join.
	_ = s.pub.Publish(ctx, "user:"+listenerID.String(), payload)
}
