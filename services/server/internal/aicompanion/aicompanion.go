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
	// ErrSeekerAgreementRequired means the seeker has not accepted the seeker
	// agreement yet (server-side consent gate; -> 403 seeker_agreement_required).
	ErrSeekerAgreementRequired = errors.New("aicompanion: seeker agreement not accepted")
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
	// CreateAISession opens a new AI session. conversationID uuid.Nil mints a fresh
	// conversation; a non-nil value resumes that conversation (the new room joins
	// it). Returns the session id and the conversation id actually used.
	CreateAISession(ctx context.Context, seekerID, conversationID uuid.UUID) (sessionID, convID uuid.UUID, err error)
	EndAISession(ctx context.Context, sessionID uuid.UUID) error
	AISessionOwner(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, error)
	// ConversationOwner returns the seeker that owns a conversation (for resume
	// ownership validation). uuid.Nil (no error) means unknown conversation.
	ConversationOwner(ctx context.Context, conversationID uuid.UUID) (uuid.UUID, error)
	// PauseAISession marks a session ended with a resumable reason (zero balance)
	// and returns its conversation_id so the client can resume it after topping up.
	PauseAISession(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, error)
}

// AgreementGate reports whether a seeker has accepted the seeker agreement
// (implemented by *auth.Repo). Optional; nil disables server-side consent
// enforcement. A single indexed accounts lookup.
type AgreementGate interface {
	SeekerAgreementAccepted(ctx context.Context, accountID uuid.UUID) (bool, error)
}

// StartResult is what Start reports back: the new room/session, its stable
// conversation identity, and whether this start resumed an existing conversation.
type StartResult struct {
	SessionID      uuid.UUID
	ConversationID uuid.UUID
	Resumed        bool
}

// TickResult is returned each minute: the live meter + whether the call may
// continue (false => wind down, balance won't cover the next minute). When the
// call winds down because the wallet hit zero, Paused is true and ConversationID
// is set, so the client can offer "top up and resume" instead of a hard end.
type TickResult struct {
	SessionID      string `json:"session_id"`
	ConversationID string `json:"conversation_id,omitempty"`
	MinuteIndex    int    `json:"minute_index"`
	ChargedPaise   int64  `json:"charged_paise"`
	BalancePaise   int64  `json:"balance_paise"`
	Continue       bool   `json:"continue"`
	Paused         bool   `json:"paused"`
}

// Service owns AI session start/meter/stop.
type Service struct {
	wallet     Wallet
	sessions   Sessions
	enabled    bool
	ratePerMin int64 // paise charged per minute (price, includes margin)
	minStart   int64 // wallet floor (paise) required to START a session
	memory     *MemoryRepo
	agreements AgreementGate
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

// SetAgreementGate attaches seeker-agreement enforcement to Start. nil = disabled.
func (s *Service) SetAgreementGate(g AgreementGate) { s.agreements = g }

// Enabled reports whether the AI companion is available.
func (s *Service) Enabled() bool { return s.enabled && s.ratePerMin > 0 }

// RatePerMin exposes the per-minute price (for the client's cost meter).
func (s *Service) RatePerMin() int64 { return s.ratePerMin }

// Start opens an AI session for a seeker. It requires the seeker to clear the
// start floor (minStart) up front, so we never start a session for a wallet that
// can't sustain a meaningful call.
//
// conversationID is optional (uuid.Nil = start a brand-new conversation). A
// non-nil value RESUMES that conversation after a top-up: the new room reuses the
// same conversation_id so the memory + saved transcript carry over. The caller
// must own the conversation — someone else's id is rejected with ErrNotOwner. The
// start floor applies to both new and resumed starts.
// Crisis routing is the caller's responsibility — never call Start for a crisis.
func (s *Service) Start(ctx context.Context, seekerID uuid.UUID, persona, language string, conversationID uuid.UUID) (StartResult, error) {
	if !s.Enabled() {
		return StartResult{}, ErrDisabled
	}
	// Consent gate (server-side belt-and-suspenders over the client redirect): a
	// seeker must have accepted the seeker agreement before starting an AI session.
	if s.agreements != nil {
		ok, err := s.agreements.SeekerAgreementAccepted(ctx, seekerID)
		if err != nil {
			return StartResult{}, err
		}
		if !ok {
			return StartResult{}, ErrSeekerAgreementRequired
		}
	}
	bal, err := s.wallet.Balance(ctx, seekerID)
	if err != nil {
		return StartResult{}, err
	}
	if bal < s.minStart {
		return StartResult{}, &InsufficientError{RequiredPaise: s.minStart, BalancePaise: bal}
	}
	// Resume: validate ownership before we create anything. An unknown id (owner
	// uuid.Nil) or a stranger's id is rejected the same way, so we never leak
	// whether a conversation exists and never let a caller hijack one.
	resumed := false
	if conversationID != uuid.Nil {
		owner, err := s.sessions.ConversationOwner(ctx, conversationID)
		if err != nil {
			return StartResult{}, fmt.Errorf("aicompanion: start: %w", err)
		}
		if owner != seekerID {
			return StartResult{}, ErrNotOwner
		}
		resumed = true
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
	sessionID, convID, err := s.sessions.CreateAISession(ctx, seekerID, conversationID)
	if err != nil {
		return StartResult{}, fmt.Errorf("aicompanion: start: %w", err)
	}
	return StartResult{SessionID: sessionID, ConversationID: convID, Resumed: resumed}, nil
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
			// The client ticked a minute it couldn't afford. Mark the session
			// paused (best-effort) so the same conversation stays resumable even
			// on this edge; the client already holds the conversation_id from
			// start and can resume after a top-up.
			_, _ = s.sessions.PauseAISession(ctx, sessionID)
			return TickResult{}, ErrInsufficient
		}
		return TickResult{}, err
	}
	res := TickResult{
		SessionID:    sessionID.String(),
		MinuteIndex:  minuteIndex,
		ChargedPaise: s.ratePerMin,
		BalancePaise: bal,
		Continue:     bal >= s.ratePerMin, // can we afford the next minute?
	}
	// Wallet hit zero: this was the last affordable minute. Pause (not end) the
	// session so the client can offer "top up and resume" instead of a hard end,
	// and surface the conversation_id it resumes with.
	if !res.Continue {
		if convID, perr := s.sessions.PauseAISession(ctx, sessionID); perr == nil {
			res.Paused = true
			res.ConversationID = convID.String()
		}
	}
	return res, nil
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
