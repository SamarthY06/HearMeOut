package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
)

// Domain errors.
var (
	ErrForbiddenChannel = errors.New("realtime: not entitled to channel")
	ErrInvalidChannel   = errors.New("realtime: invalid channel")
	ErrNotMember        = errors.New("realtime: not a session member")
	ErrEmptyBody        = errors.New("realtime: empty message body")
	ErrSessionNotFound  = errors.New("realtime: session not found")
	// ErrSessionClosed means the thread no longer accepts new messages: it was
	// ended/terminated, or the two members share a permanent never-match bar.
	// History still reads (so a terminated thread stays viewable), only sending is
	// refused.
	ErrSessionClosed = errors.New("realtime: session closed to new messages")
)

const maxBodyLen = 4000

// Membership reports the two participants of a session. Implemented by the
// session repo (adapted in main) to keep this package decoupled.
type Membership interface {
	Participants(ctx context.Context, sessionID uuid.UUID) (seeker, listener uuid.UUID, err error)
}

// MembershipFunc adapts a function to the Membership interface.
type MembershipFunc func(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, uuid.UUID, error)

// Participants implements Membership.
func (f MembershipFunc) Participants(ctx context.Context, id uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	return f(ctx, id)
}

// Publisher fans out a message to a channel (implemented by events.Client).
type Publisher interface {
	Publish(ctx context.Context, channel string, data json.RawMessage) error
}

// Persister durably stores a message (encrypted) plus its safety verdict for
// auditing (implemented by chatlog.Sink). Optional; nil disables persistence.
// PersistCallEvent stores a system call-event row and reports whether it was
// newly written (false = already recorded; idempotent).
type Persister interface {
	Persist(ctx context.Context, sessionID, senderID uuid.UUID, senderAlias, body, clientMsgID string, ts time.Time, v safety.Verdict) error
	PersistCallEvent(ctx context.Context, sessionID uuid.UUID, event string, durationSec int, ts time.Time) (bool, error)
}

// systemSenderID stands in as the sender for system messages (call events); it
// is the seeded AI/system account (migration 0018) so the stored sender_id FK
// holds. The client lays call-event chips out sender-agnostically.
var systemSenderID = uuid.MustParse("00000000-0000-0000-0000-0000000a1c0a")

// DurableHistory reads a session's recent messages from durable storage
// (Postgres chatlog), oldest-first, already decrypted and mapped to the wire
// Message shape. It is the fallback when the ephemeral Redis window has expired.
// Implemented via a main.go adapter over chatlog.Repo. Optional; nil disables it.
type DurableHistory interface {
	RecentMessages(ctx context.Context, sessionID uuid.UUID, limit int) ([]Message, error)
}

// DurableHistoryFunc adapts a function to the DurableHistory interface.
type DurableHistoryFunc func(ctx context.Context, sessionID uuid.UUID, limit int) ([]Message, error)

// RecentMessages implements DurableHistory.
func (f DurableHistoryFunc) RecentMessages(ctx context.Context, sessionID uuid.UUID, limit int) ([]Message, error) {
	return f(ctx, sessionID, limit)
}

// MessageGater reports, in a single session lookup, whether a sender is a member
// of a thread AND whether that thread still accepts new messages (active and not
// under a never-match bar). Implemented by session.Service (adapted in main so
// its not-found error maps to ErrSessionNotFound). Optional; nil falls back to a
// plain membership check (any member may message).
type MessageGater interface {
	MessageGate(ctx context.Context, sessionID, senderID uuid.UUID) (member, open bool, err error)
}

// MessageGaterFunc adapts a function to the MessageGater interface.
type MessageGaterFunc func(ctx context.Context, sessionID, senderID uuid.UUID) (bool, bool, error)

// MessageGate implements MessageGater.
func (f MessageGaterFunc) MessageGate(ctx context.Context, sessionID, senderID uuid.UUID) (bool, bool, error) {
	return f(ctx, sessionID, senderID)
}

// Scanner classifies a message for safety risks (implemented by safety.Scanner).
// history is the recent conversation window (oldest first; may be nil).
type Scanner interface {
	Scan(ctx context.Context, text string, history []string) (safety.Verdict, error)
}

// Terminator ends a session for a safety violation (implemented by
// session.Service). Optional; nil disables auto-disconnect.
type Terminator interface {
	TerminateForSafety(ctx context.Context, sessionID, offender uuid.UUID, reason string, categories []string) error
}

// SafetyLogger receives best-effort notices about scan failures (so an outage
// is visible). Implemented by *slog.Logger via a small adapter, or nil.
type SafetyLogger interface {
	Warn(msg string, args ...any)
}

// Message is the chat wire format published to session channels and stored.
// Field names follow the snake_case contract the clients consume; every message
// carries a stable id so clients can dedupe the optimistic echo against the
// realtime broadcast (clients drop messages without an id).
type Message struct {
	Type        string `json:"type"`
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	SenderID    string `json:"sender_id"`
	SenderAlias string `json:"sender_alias"`
	Body        string `json:"body"`
	TS          int64  `json:"ts"`
	SentAt      string `json:"sent_at"`
	ClientMsgID string `json:"client_msg_id,omitempty"`
	// Kind distinguishes a normal chat message (omitted / "text") from a system
	// call-event chip ("call_event"). A call event carries Event
	// ("call_started"/"call_ended") and, for an ended call, DurationSec.
	Kind        string `json:"kind,omitempty"`
	Event       string `json:"event,omitempty"`
	DurationSec int    `json:"duration_sec,omitempty"`
}

// Service coordinates token minting, membership checks, safety, storage and
// fan-out.
type Service struct {
	minter     *TokenMinter
	store      *ChatStore
	pub        Publisher
	member     Membership
	persist    Persister
	scanner    Scanner
	terminator Terminator
	engage     Engager
	tier2      *AsyncModerator
	pusher     Notifier
	durable    DurableHistory
	gate       MessageGater
	log        SafetyLogger
	now        func() time.Time
}

// Engager records session engagement (implemented by session.Service). Used to
// gate settlement: a listener who chats has "shown up".
type Engager interface {
	MarkEngaged(ctx context.Context, sessionID, accountID uuid.UUID)
}

// Notifier fans a visible tray push out to every device an account owns, so the
// message recipient is alerted even when their app is backgrounded/killed and
// their realtime channel is asleep. Implemented by *push.Pusher via a thin
// main.go adapter (keeps this package free of the push import). Optional; nil
// disables new-message pushes (live delivery via the session channel is
// unaffected).
type Notifier interface {
	NotifyAccount(ctx context.Context, accountID uuid.UUID, title, body string, data map[string]string) error
}

// NewService wires the realtime service.
func NewService(minter *TokenMinter, store *ChatStore, pub Publisher, member Membership) *Service {
	return &Service{minter: minter, store: store, pub: pub, member: member, now: time.Now}
}

// SetPersister attaches durable encrypted storage (best-effort on send).
func (s *Service) SetPersister(p Persister) { s.persist = p }

// SetDurableHistory attaches the durable-log fallback History reads when the
// ephemeral Redis window has expired. nil disables it (Redis-only history).
func (s *Service) SetDurableHistory(d DurableHistory) { s.durable = d }

// SetMessageGate attaches the membership + thread-open check used by SendMessage,
// so a terminated or never-matched thread refuses new messages. nil falls back to
// a plain membership check.
func (s *Service) SetMessageGate(g MessageGater) { s.gate = g }

// SetEngagement attaches the engagement recorder (best-effort per message).
func (s *Service) SetEngagement(e Engager) { s.engage = e }

// SetNotifier attaches the device push fan-out used to alert a message recipient
// when their app is backgrounded. Optional; nil disables new-message pushes.
func (s *Service) SetNotifier(n Notifier) { s.pusher = n }

// SetAsyncModeration enables two-tier moderation: Tier-1 PII redaction stays
// synchronous, while the (slow) semantic scan moves off the hot path into the
// async moderator. When set, the inline semantic scan is skipped.
func (s *Service) SetAsyncModeration(m *AsyncModerator) { s.tier2 = m }

// SetSafety attaches the safety scanner, the terminator (auto-disconnect), and
// a logger for scan failures. Any may be nil to disable that aspect.
func (s *Service) SetSafety(scanner Scanner, terminator Terminator, log SafetyLogger) {
	s.scanner = scanner
	s.terminator = terminator
	s.log = log
}

// ConnectionToken mints a Centrifugo connection token for the user.
func (s *Service) ConnectionToken(userID uuid.UUID) (string, int64, error) {
	tok, ttl, err := s.minter.ConnectionToken(userID.String())
	return tok, int64(ttl.Seconds()), err
}

// SubscriptionToken validates entitlement and mints a channel subscription
// token. Supported channels: user:<self>, session:<member>, presence:listeners.
func (s *Service) SubscriptionToken(ctx context.Context, userID uuid.UUID, channel string) (string, error) {
	if err := s.authorizeChannel(ctx, userID, channel); err != nil {
		return "", err
	}
	return s.minter.SubscriptionToken(userID.String(), channel)
}

func (s *Service) authorizeChannel(ctx context.Context, userID uuid.UUID, channel string) error {
	name, arg, ok := strings.Cut(channel, ":")
	if !ok {
		return ErrInvalidChannel
	}
	switch name {
	case "user":
		if arg != userID.String() {
			return ErrForbiddenChannel
		}
		return nil
	case "presence":
		if arg != "listeners" {
			return ErrInvalidChannel
		}
		return nil // any authenticated user may observe curated availability
	case "session":
		sid, err := uuid.Parse(arg)
		if err != nil {
			return ErrInvalidChannel
		}
		return s.requireMember(ctx, sid, userID)
	default:
		return ErrInvalidChannel
	}
}

func (s *Service) requireMember(ctx context.Context, sessionID, userID uuid.UUID) error {
	seeker, listener, err := s.member.Participants(ctx, sessionID)
	if err != nil {
		return err
	}
	if userID != seeker && userID != listener {
		return ErrNotMember
	}
	return nil
}

// SendMessage validates membership, runs the safety scanner, acts on the
// verdict (redact / warn / crisis / auto-disconnect), stores the message
// (encrypted) and publishes the delivered body to the session channel.
func (s *Service) SendMessage(ctx context.Context, sessionID, senderID uuid.UUID, senderAlias, body, clientMsgID string) (Message, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return Message{}, ErrEmptyBody
	}
	if len(body) > maxBodyLen {
		body = body[:maxBodyLen]
	}
	// Gate the send: the sender must be a member AND the thread must still be open
	// (active, not never-matched). Persistent threads let a member drop a message
	// anytime the thread exists — no live session/call required — so this is a pure
	// membership+open check, never an "active call" precondition. When no gate is
	// wired (tests) fall back to a plain membership check.
	if s.gate != nil {
		member, open, err := s.gate.MessageGate(ctx, sessionID, senderID)
		if err != nil {
			return Message{}, err
		}
		if !member {
			return Message{}, ErrNotMember
		}
		if !open {
			return Message{}, ErrSessionClosed
		}
	} else if err := s.requireMember(ctx, sessionID, senderID); err != nil {
		return Message{}, err
	}

	// Record engagement (only the listener's activity counts; gating happens in
	// the session service). Best-effort.
	if s.engage != nil {
		s.engage.MarkEngaged(ctx, sessionID, senderID)
	}

	// Moderation. Two-tier when an async moderator is wired:
	//   Tier-1 (sync, sub-ms): mask PII before the message is stored/delivered.
	//   Tier-2 (async): the slow semantic scan runs off the hot path (enqueued
	//                   below, after the message id exists).
	// Without an async moderator we fall back to the legacy synchronous scan.
	verdict := safety.Allowed()
	deliverBody := body
	terminate := false
	if s.tier2 != nil {
		if redacted, kinds := safety.RedactPII(body); len(kinds) > 0 {
			deliverBody = redacted
			verdict = safety.Verdict{
				Flagged: true, Categories: []string{safety.CatPII}, Severity: 1,
				Action: safety.ActionRedact, Redacted: redacted, Model: "pii-tier1",
			}
		}
	} else if s.scanner != nil {
		// Legacy synchronous, fail-safe path (single message, no history).
		v, err := s.scanner.Scan(ctx, body, nil)
		if err != nil && s.log != nil {
			s.log.Warn("safety scan failed", "session", sessionID.String(), "err", err)
		}
		verdict = v
		if verdict.Action == safety.ActionRedact && verdict.Redacted != "" {
			deliverBody = verdict.Redacted
		}
		terminate = verdict.Action == safety.ActionTerminate
	}

	now := s.now()
	msg := Message{
		Type:        "message",
		ID:          uuid.NewString(),
		SessionID:   sessionID.String(),
		SenderID:    senderID.String(),
		SenderAlias: senderAlias,
		Body:        deliverBody,
		TS:          now.UnixMilli(),
		SentAt:      now.UTC().Format(time.RFC3339Nano),
		ClientMsgID: clientMsgID,
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return Message{}, fmt.Errorf("realtime: marshal: %w", err)
	}

	// Deliver the (possibly redacted) message unless we're terminating - a
	// terminate-grade message is never relayed to the other party.
	if !terminate {
		// Redis history is the delivery source of truth: GET /messages reads it, so
		// the peer sees the message on its next fetch / reconnect. This must succeed.
		if err := s.store.Append(ctx, sessionID, raw); err != nil {
			return Message{}, err
		}
		// Live fan-out is best-effort: a Centrifugo hiccup (or outage) must not fail
		// a send whose message is already durably stored (Redis history + the
		// Postgres audit below). The client reconciles missed live events via
		// history on reconnect, so we log and carry on rather than 500 the sender
		// and make them think a stored message was lost.
		if err := s.pub.Publish(ctx, "session:"+sessionID.String(), raw); err != nil && s.log != nil {
			s.log.Warn("realtime: live publish failed (message stored, delivered via history)", "session", sessionID.String(), "err", err)
		}
		// Wake the RECIPIENT's phone (never the sender) so a backgrounded/killed app
		// still surfaces the message. Best-effort, off the hot path.
		s.notifyRecipient(ctx, sessionID, senderID)
		// Sending is activity: refresh the sender's per-conversation presence so the
		// peer's chat header shows them "online" with an up-to-date last-seen. This is
		// the message-send half of the server-driven presence (transitions are
		// published by the session service). Best-effort.
		s.publishSenderPresence(ctx, sessionID, senderID)
	}

	// Durably persist (encrypted) + record the verdict. Best-effort: a hiccup in
	// the audit write must not fail the live chat.
	if s.persist != nil {
		_ = s.persist.Persist(ctx, sessionID, senderID, senderAlias, deliverBody, clientMsgID, time.UnixMilli(msg.TS), verdict)
	}

	s.notifySender(ctx, senderID, verdict)

	// Tier-2: hand the delivered body to async semantic moderation (sub-ms
	// enqueue). Best-effort — a queue hiccup must not fail the live chat.
	if s.tier2 != nil {
		if mid, err := uuid.Parse(msg.ID); err == nil {
			_ = s.tier2.Enqueue(ctx, sessionID, senderID, mid, deliverBody)
		}
	}

	if terminate && s.terminator != nil {
		_ = s.terminator.TerminateForSafety(ctx, sessionID, senderID, safety.ActionTerminate, verdict.Categories)
	}
	return msg, nil
}

// safetyNotice builds the private, sender-only notice payload for a verdict, or
// ok=false when the verdict warrants no notice. Shared by the synchronous send
// path and the async Tier-2 moderator.
func safetyNotice(v safety.Verdict) (map[string]any, bool) {
	switch v.Action {
	case safety.ActionCrisis:
		return map[string]any{
			"type":    "safety.crisis",
			"message": "It sounds like you're going through something really hard. You're not alone - support is available right now.",
		}, true
	case safety.ActionRedact:
		return map[string]any{
			"type":    "safety.warning",
			"message": "For your safety, contact details are hidden. Please keep conversations on the app.",
		}, true
	case safety.ActionWarn:
		return map[string]any{
			"type":    "safety.warning",
			"message": "Please keep this a supportive, respectful conversation.",
		}, true
	default:
		return nil, false
	}
}

// notifySender delivers a private, sender-only notice for warn/redact/crisis
// verdicts (on the sender's user channel). Best-effort.
func (s *Service) notifySender(ctx context.Context, senderID uuid.UUID, v safety.Verdict) {
	payload, ok := safetyNotice(v)
	if !ok {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_ = s.pub.Publish(ctx, "user:"+senderID.String(), raw)
}

// notifyRecipient wakes the OTHER session participant's devices with a generic
// new-message push. It is best-effort and privacy-conscious: the body carries no
// message content (this app's conversations are sensitive, so nothing is surfaced
// on a lock screen), only that a message arrived. The sender is never notified,
// and the AI/system listener bot is skipped (it has no device to push to). Runs
// in a detached goroutine so a slow FCM/APNs round-trip never touches the send
// hot path. Called only from SendMessage, whose messages are always kind "text"
// (system call-event chips go through EmitCallEvent and are never pushed here).
func (s *Service) notifyRecipient(ctx context.Context, sessionID, senderID uuid.UUID) {
	if s.pusher == nil {
		return
	}
	seeker, listener, err := s.member.Participants(ctx, sessionID)
	if err != nil {
		return
	}
	recipient := listener
	if senderID == listener {
		recipient = seeker
	}
	// Don't push to the sender themselves, or to the AI/system listener bot.
	if recipient == senderID || recipient == systemSenderID {
		return
	}
	go func() {
		nctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.pusher.NotifyAccount(nctx, recipient, "New message", "You have a new message.",
			map[string]string{"type": "message", "sessionId": sessionID.String()}); err != nil && s.log != nil {
			s.log.Warn("realtime: new-message push failed", "session", sessionID.String(), "err", err)
		}
	}()
}

// History returns recent messages for a member of the session. Redis is the
// fast path (the live 1h window); when it has expired/emptied, the durable
// Postgres chatlog is the fallback so a returning participant still sees the
// whole persistent thread ("previous messages not visible" fix). The membership
// check gates both paths.
func (s *Service) History(ctx context.Context, sessionID, userID uuid.UUID, limit int) ([]Message, error) {
	if err := s.requireMember(ctx, sessionID, userID); err != nil {
		return nil, err
	}
	raws, err := s.store.History(ctx, sessionID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(raws))
	for _, r := range raws {
		var m Message
		if err := json.Unmarshal(r, &m); err != nil {
			continue // skip corrupt entries rather than failing the whole read
		}
		out = append(out, m)
	}
	// Ephemeral window gone (TTL expired) but the thread persists: fall back to the
	// durable encrypted log so the member still sees their history.
	if len(out) == 0 && s.durable != nil {
		durable, derr := s.durable.RecentMessages(ctx, sessionID, limit)
		if derr != nil {
			return nil, derr
		}
		return durable, nil
	}
	return out, nil
}

// publishSenderPresence emits a per-conversation presence chip for the sender on
// the session channel: {type:"presence","state":"online","accountId":<sender>,
// "lastSeen":<now>}. The peer's chat header consumes it to show live status. The
// accountId lets a client ignore its own echo. Best-effort.
func (s *Service) publishSenderPresence(ctx context.Context, sessionID, senderID uuid.UUID) {
	now := s.now()
	payload, err := json.Marshal(map[string]any{
		"type":      "presence",
		"state":     "online",
		"accountId": senderID.String(),
		"lastSeen":  now.UTC().Format(time.RFC3339),
	})
	if err != nil {
		return
	}
	_ = s.pub.Publish(ctx, "session:"+sessionID.String(), payload)
}

// EmitCallEvent posts a system call-event message (kind="call_event") into a
// session's thread: it durably persists the event, appends it to the live
// history (so a reload shows it), and publishes it on the session channel (so
// both participants see the chip immediately). event is "call_started",
// "call_ended", or "call_declined" (seeker stayed on chat); durationSec is the
// call length (0 = unknown, omitted from the chip). It is idempotent: the
// durable insert (partial unique index on session_id+event) is the source of
// truth, so a duplicate event is persisted once and never re-broadcast — note
// this caps a persistent thread at one row per distinct event value.
func (s *Service) EmitCallEvent(ctx context.Context, sessionID uuid.UUID, event string, durationSec int) error {
	now := s.now()
	// Persist first: the durable row dedupes on (session_id, event). If it was
	// already recorded, skip the live fan-out so the peer never sees a dup chip.
	if s.persist != nil {
		inserted, err := s.persist.PersistCallEvent(ctx, sessionID, event, durationSec, now)
		if err != nil {
			return err
		}
		if !inserted {
			return nil
		}
	}
	msg := Message{
		Type:        "message",
		ID:          uuid.NewString(),
		SessionID:   sessionID.String(),
		SenderID:    systemSenderID.String(),
		Kind:        "call_event",
		Event:       event,
		DurationSec: durationSec,
		TS:          now.UnixMilli(),
		SentAt:      now.UTC().Format(time.RFC3339Nano),
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("realtime: marshal call event: %w", err)
	}
	if err := s.store.Append(ctx, sessionID, raw); err != nil {
		return err
	}
	return s.pub.Publish(ctx, "session:"+sessionID.String(), raw)
}

// EndSession clears a session's ephemeral chat (called when a session ends).
func (s *Service) EndSession(ctx context.Context, sessionID uuid.UUID) error {
	return s.store.Clear(ctx, sessionID)
}
