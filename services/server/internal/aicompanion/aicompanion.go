// Package aicompanion is the AI speech-to-speech fallback for when no human
// listener is free. A LiveKit agent (services/agent, OpenAI Realtime) joins the
// room as the AI participant; this package owns the session lifecycle and the
// metered per-minute wallet billing (the platform's first margin line).
//
// The AI is explicitly NOT a crisis service: callers must route crisis to
// helplines and never offer the AI for a crisis path.
package aicompanion

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
)

// Errors.
var (
	ErrDisabled     = errors.New("aicompanion: disabled")
	ErrInsufficient = errors.New("aicompanion: insufficient balance")
	ErrNotOwner     = errors.New("aicompanion: not the session owner")
	ErrNotActive    = errors.New("aicompanion: session not active")
)

// InsufficientError enriches ErrInsufficient with the amounts the client needs
// to render its top-up screen ("you need ₹X, you have ₹Y"). It unwraps to
// ErrInsufficient so existing errors.Is checks keep working.
type InsufficientError struct {
	RequiredPaise int64 // the amount that couldn't be covered (start floor or per-minute rate)
	BalancePaise  int64 // the seeker's current wallet balance
}

func (e *InsufficientError) Error() string { return ErrInsufficient.Error() }
func (e *InsufficientError) Unwrap() error { return ErrInsufficient }

// Wallet is the metered-billing dependency (implemented by *wallet.Repo).
type Wallet interface {
	Balance(ctx context.Context, accountID uuid.UUID) (int64, error)
	Charge(ctx context.Context, accountID uuid.UUID, amount int64, refType, refID, idem string) (int64, error)
}

// Sessions creates/ends an ai-mode session row (implemented by *session.Repo via
// an adapter). Kept minimal so the package doesn't depend on the whole session
// service.
type Sessions interface {
	CreateAISession(ctx context.Context, seekerID uuid.UUID) (uuid.UUID, error)
	EndAISession(ctx context.Context, sessionID uuid.UUID) error
	AISessionOwner(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, error)
}

// TickResult is returned each minute: the live meter + whether the call may
// continue (false => wind down, balance won't cover the next minute).
type TickResult struct {
	SessionID    string `json:"session_id"`
	MinuteIndex  int    `json:"minute_index"`
	ChargedPaise int64  `json:"charged_paise"`
	BalancePaise int64  `json:"balance_paise"`
	Continue     bool   `json:"continue"`
}

// Service owns AI session start/meter/stop.
type Service struct {
	wallet     Wallet
	sessions   Sessions
	enabled    bool
	ratePerMin int64 // paise charged per minute (price, includes margin)
	minStart   int64 // wallet floor (paise) required to START a session
	memory     *MemoryRepo
}

// NewService wires the AI companion service. minStartPaise is the wallet floor a
// seeker must clear to begin a session (>= the per-minute rate); a value <= 0
// falls back to one minute of balance.
func NewService(w Wallet, s Sessions, enabled bool, ratePaisePerMin, minStartPaise int64) *Service {
	if minStartPaise < ratePaisePerMin {
		minStartPaise = ratePaisePerMin
	}
	return &Service{wallet: w, sessions: s, enabled: enabled, ratePerMin: ratePaisePerMin, minStart: minStartPaise}
}

// SetMemory attaches the memory/persona store (persona persistence on Start).
func (s *Service) SetMemory(m *MemoryRepo) { s.memory = m }

// Enabled reports whether the AI companion is available.
func (s *Service) Enabled() bool { return s.enabled && s.ratePerMin > 0 }

// RatePerMin exposes the per-minute price (for the client's cost meter).
func (s *Service) RatePerMin() int64 { return s.ratePerMin }

// Start opens an AI session for a seeker. It requires the seeker to clear the
// start floor (minStart) up front, so we never start a session for a wallet that
// can't sustain a meaningful call.
// Crisis routing is the caller's responsibility — never call Start for a crisis.
func (s *Service) Start(ctx context.Context, seekerID uuid.UUID, persona, language string) (uuid.UUID, error) {
	if !s.Enabled() {
		return uuid.Nil, ErrDisabled
	}
	bal, err := s.wallet.Balance(ctx, seekerID)
	if err != nil {
		return uuid.Nil, err
	}
	if bal < s.minStart {
		return uuid.Nil, &InsufficientError{RequiredPaise: s.minStart, BalancePaise: bal}
	}
	// Persist the chosen companion + language (best-effort; a missing/invalid value
	// keeps the prior choice). The agent reads them back via the internal context
	// endpoint so it can embody the persona and speak the selected language.
	if s.memory != nil && persona != "" {
		_ = s.memory.SetPersona(ctx, seekerID, persona)
	}
	if s.memory != nil && language != "" {
		_ = s.memory.SetLanguage(ctx, seekerID, language)
	}
	sessionID, err := s.sessions.CreateAISession(ctx, seekerID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("aicompanion: start: %w", err)
	}
	return sessionID, nil
}

// Tick charges for one elapsed minute and reports whether the call may continue.
// Idempotent per (session, minuteIndex): the client pings once a minute and a
// duplicate/retry never double-charges. When the remaining balance can't cover
// the NEXT minute, Continue is false and the client winds the call down.
func (s *Service) Tick(ctx context.Context, seekerID, sessionID uuid.UUID, minuteIndex int) (TickResult, error) {
	if !s.Enabled() {
		return TickResult{}, ErrDisabled
	}
	idem := "ai:" + sessionID.String() + ":" + strconv.Itoa(minuteIndex)
	bal, err := s.wallet.Charge(ctx, seekerID, s.ratePerMin, "ai_session", sessionID.String(), idem)
	if err != nil {
		if errors.Is(err, wallet.ErrInsufficient) {
			return TickResult{}, ErrInsufficient
		}
		return TickResult{}, err
	}
	return TickResult{
		SessionID:    sessionID.String(),
		MinuteIndex:  minuteIndex,
		ChargedPaise: s.ratePerMin,
		BalancePaise: bal,
		Continue:     bal >= s.ratePerMin, // can we afford the next minute?
	}, nil
}

// Stop ends an AI session (final minute already charged by the last Tick).
// Stop ends an AI session. callerID must be the seeker who owns it — otherwise
// any authenticated user could kill a stranger's session by guessing its id.
func (s *Service) Stop(ctx context.Context, sessionID, callerID uuid.UUID) error {
	owner, err := s.sessions.AISessionOwner(ctx, sessionID)
	if err != nil {
		return err
	}
	if owner != callerID {
		return ErrNotOwner
	}
	return s.sessions.EndAISession(ctx, sessionID)
}
