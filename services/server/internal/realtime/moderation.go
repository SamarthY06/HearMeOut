package realtime

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/queue"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
)

// VerdictRecorder persists a Tier-2 verdict (implemented by *safety.Repo).
type VerdictRecorder interface {
	Save(ctx context.Context, sessionID uuid.UUID, messageID *uuid.UUID, source string, v safety.Verdict) error
}

// HistoryFunc returns the recent message bodies for a session (oldest first),
// excluding excludeID, so the scanner has conversation context (intent/PII can
// span messages). May return nil.
type HistoryFunc func(ctx context.Context, sessionID, excludeID uuid.UUID) []string

// AsyncModerator runs Tier-2 semantic moderation OFF the chat hot path. Messages
// are enqueued (sub-ms) at send time; a pool of workers consumes the queue, runs
// the (slow) semantic scanner, and applies warn/terminate/crisis actions. Lag
// here never blocks chat — by design the obvious PII case is already handled
// synchronously in Tier-1.
type AsyncModerator struct {
	q          *queue.Queue
	scanner    safety.Scanner
	terminator Terminator
	pub        Publisher
	verdicts   VerdictRecorder
	history    HistoryFunc
	log        SafetyLogger
}

// NewAsyncModerator builds the Tier-2 moderator. terminator/pub/verdicts/log may
// be nil to disable that aspect.
func NewAsyncModerator(q *queue.Queue, scanner safety.Scanner, terminator Terminator, pub Publisher, verdicts VerdictRecorder, log SafetyLogger) *AsyncModerator {
	return &AsyncModerator{q: q, scanner: scanner, terminator: terminator, pub: pub, verdicts: verdicts, log: log}
}

// SetHistory attaches a recent-conversation provider so the scanner gets context.
func (m *AsyncModerator) SetHistory(h HistoryFunc) { m.history = h }

// Enqueue submits a delivered message for asynchronous semantic moderation.
// Sub-millisecond; safe on the hot path.
func (m *AsyncModerator) Enqueue(ctx context.Context, sessionID, senderID, messageID uuid.UUID, text string) error {
	_, err := m.q.Enqueue(ctx, map[string]string{
		"session": sessionID.String(),
		"sender":  senderID.String(),
		"message": messageID.String(),
		"text":    text,
	})
	return err
}

// Run consumes the moderation queue until ctx is cancelled. Spin up several for
// throughput; they share the consumer group and never double-act (idempotent).
func (m *AsyncModerator) Run(ctx context.Context, consumer string) error {
	return m.q.Run(ctx, consumer, m.handle)
}

func (m *AsyncModerator) handle(ctx context.Context, msg queue.Message) error {
	sessionID, err1 := uuid.Parse(msg.Values["session"])
	senderID, err2 := uuid.Parse(msg.Values["sender"])
	messageID, err3 := uuid.Parse(msg.Values["message"])
	if err1 != nil || err2 != nil || err3 != nil {
		// Malformed payload (our own bug) — drop it rather than retry forever.
		if m.log != nil {
			m.log.Warn("moderation: bad job payload", "id", msg.ID)
		}
		return nil
	}
	text := msg.Values["text"]
	if m.scanner == nil {
		return nil
	}

	var history []string
	if m.history != nil {
		history = m.history(ctx, sessionID, messageID)
	}
	v, err := m.scanner.Scan(ctx, text, history)
	if err != nil {
		// Transient scanner outage: return the error so the queue retries this job
		// (reclaim) instead of silently dropping a moderation decision.
		if m.log != nil {
			m.log.Warn("moderation: scan failed", "session", sessionID.String(), "err", err)
		}
		return err
	}

	if v.Flagged && m.verdicts != nil {
		_ = m.verdicts.Save(ctx, sessionID, &messageID, "chat-async", v)
	}

	switch v.Action {
	case safety.ActionTerminate:
		if m.terminator != nil {
			_ = m.terminator.TerminateForSafety(ctx, sessionID, senderID, safety.ActionTerminate, v.Categories)
		}
	case safety.ActionCrisis, safety.ActionWarn, safety.ActionRedact:
		// Redact reaches here when Tier-2 LLM catches PII the sync Tier-1 regex
		// missed; notify the sender (the message was already delivered, but they
		// learn contact-sharing isn't allowed).
		m.notify(ctx, senderID, v)
	}
	return nil
}

// notify sends a private, sender-only safety notice (best-effort).
func (m *AsyncModerator) notify(ctx context.Context, senderID uuid.UUID, v safety.Verdict) {
	if m.pub == nil {
		return
	}
	payload, ok := safetyNotice(v)
	if !ok {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_ = m.pub.Publish(ctx, "user:"+senderID.String(), raw)
}
