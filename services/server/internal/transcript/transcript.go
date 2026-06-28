// Package transcript durably persists call speech-to-text segments to Postgres
// and runs the same moderation scanner over them as chat, recording findings as
// moderation_flags with source='transcript'. It is the write path behind the
// analysis-plane ingest API and a read path for the admin conversation viewer.
//
// Everything stored is pseudonymous: a speaker account UUID plus the alias/role
// derived from the session. Raw audio never reaches this layer.
package transcript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/crypto"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/queue"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Errors surfaced to callers (mapped to HTTP status by the handler).
var (
	ErrSessionNotFound = errors.New("transcript: session not found")
	ErrEmptyText       = errors.New("transcript: empty text")
)

// Roles a speaker can have within a session.
const (
	RoleSeeker   = "seeker"
	RoleListener = "listener"
	RoleUnknown  = "unknown"
)

// Segment is one persisted speech-to-text utterance.
type Segment struct {
	ID           uuid.UUID  `json:"id"`
	SessionID    uuid.UUID  `json:"session_id"`
	SpeakerID    *uuid.UUID `json:"speaker_id,omitempty"`
	SpeakerAlias string     `json:"speaker_alias"`
	SpeakerRole  string     `json:"speaker_role"`
	Text         string     `json:"text"`
	Lang         *string    `json:"lang,omitempty"`
	StartMs      *int       `json:"start_ms,omitempty"`
	EndMs        *int       `json:"end_ms,omitempty"`
	IsFinal      bool       `json:"is_final"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Alerter receives best-effort notifications for high-severity findings (the
// real-time safety hook). Optional; nil disables alerting. The events client
// satisfies this via channel publish.
type Alerter interface {
	Publish(ctx context.Context, channel string, data json.RawMessage) error
}

// Terminator ends a call session on a terminate-grade verdict (implemented by
// session.Service). Optional; nil disables auto-disconnect for calls.
type Terminator interface {
	TerminateForSafety(ctx context.Context, sessionID, offender uuid.UUID, reason string, categories []string) error
}

// Repo persists and reads transcript segments + their moderation flags,
// encrypting segment text at rest.
type Repo struct {
	pool   *pgxpool.Pool
	sealer *crypto.Sealer // nil => plaintext (dev only)
}

// NewRepo builds a transcript Repo. sealer may be nil to disable encryption.
func NewRepo(pool *pgxpool.Pool, sealer *crypto.Sealer) *Repo {
	return &Repo{pool: pool, sealer: sealer}
}

func aad(sessionID uuid.UUID) []byte { b := sessionID; return b[:] }

// speakerContext resolves the speaker's role (relative to the session) and
// alias in a single query. It also confirms the session exists.
func (r *Repo) speakerContext(ctx context.Context, sessionID uuid.UUID, speakerID *uuid.UUID) (role, alias string, err error) {
	var seeker, listener uuid.UUID
	var a *string
	q := `SELECT s.seeker_id, s.listener_id, p.alias
	        FROM sessions s
	        LEFT JOIN profiles p ON p.account_id = $2
	       WHERE s.id = $1`
	var speakerArg any
	if speakerID != nil {
		speakerArg = *speakerID
	}
	err = r.pool.QueryRow(ctx, q, sessionID, speakerArg).Scan(&seeker, &listener, &a)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrSessionNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("transcript: speaker context: %w", err)
	}
	if a != nil {
		alias = *a
	}
	role = RoleUnknown
	if speakerID != nil {
		switch *speakerID {
		case seeker:
			role = RoleSeeker
		case listener:
			role = RoleListener
		}
	}
	return role, alias, nil
}

// Save inserts a segment (encrypting the text when a sealer is configured) and
// returns its id + created_at.
func (r *Repo) Save(ctx context.Context, seg Segment) (uuid.UUID, time.Time, error) {
	var id uuid.UUID
	var createdAt time.Time
	var speakerArg any
	if seg.SpeakerID != nil {
		speakerArg = *seg.SpeakerID
	}
	if r.sealer != nil {
		cipher, nonce, err := r.sealer.Seal([]byte(seg.Text), aad(seg.SessionID))
		if err != nil {
			return uuid.Nil, time.Time{}, fmt.Errorf("transcript: seal: %w", err)
		}
		err = r.pool.QueryRow(ctx,
			`INSERT INTO transcript_segments
			   (session_id, speaker_id, speaker_alias, speaker_role, text_cipher, text_nonce, key_id, lang, start_ms, end_ms, is_final)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			 RETURNING id, created_at`,
			seg.SessionID, speakerArg, seg.SpeakerAlias, seg.SpeakerRole, cipher, nonce, r.sealer.KeyID(),
			seg.Lang, seg.StartMs, seg.EndMs, seg.IsFinal).Scan(&id, &createdAt)
		if err != nil {
			return uuid.Nil, time.Time{}, fmt.Errorf("transcript: save: %w", err)
		}
		return id, createdAt, nil
	}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO transcript_segments
		   (session_id, speaker_id, speaker_alias, speaker_role, text, lang, start_ms, end_ms, is_final)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		 RETURNING id, created_at`,
		seg.SessionID, speakerArg, seg.SpeakerAlias, seg.SpeakerRole, seg.Text,
		seg.Lang, seg.StartMs, seg.EndMs, seg.IsFinal).Scan(&id, &createdAt)
	if err != nil {
		return uuid.Nil, time.Time{}, fmt.Errorf("transcript: save: %w", err)
	}
	return id, createdAt, nil
}

// List returns a session's transcript segments in spoken order.
func (r *Repo) List(ctx context.Context, sessionID uuid.UUID, limit int) ([]Segment, error) {
	if limit <= 0 || limit > 2000 {
		limit = 1000
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, session_id, speaker_id, speaker_alias, speaker_role, text, text_cipher, text_nonce, lang, start_ms, end_ms, is_final, created_at
		   FROM transcript_segments
		  WHERE session_id=$1
		  ORDER BY COALESCE(start_ms, 0) ASC, created_at ASC
		  LIMIT $2`, sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("transcript: list: %w", err)
	}
	defer rows.Close()
	out := []Segment{}
	for rows.Next() {
		var s Segment
		var plain *string
		var cipher, nonce []byte
		if err := rows.Scan(&s.ID, &s.SessionID, &s.SpeakerID, &s.SpeakerAlias, &s.SpeakerRole,
			&plain, &cipher, &nonce, &s.Lang, &s.StartMs, &s.EndMs, &s.IsFinal, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("transcript: scan: %w", err)
		}
		s.Text = r.decrypt(sessionID, plain, cipher, nonce)
		out = append(out, s)
	}
	return out, rows.Err()
}

// RecentTexts returns up to limit recent segment texts (oldest first) for a
// session, excluding excludeID — the moderation context window for a call.
func (r *Repo) RecentTexts(ctx context.Context, sessionID, excludeID uuid.UUID, limit int) []string {
	rows, err := r.pool.Query(ctx,
		`SELECT text, text_cipher, text_nonce FROM transcript_segments
		  WHERE session_id=$1 AND id <> $2
		  ORDER BY created_at DESC LIMIT $3`, sessionID, excludeID, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var texts []string
	for rows.Next() {
		var plain *string
		var cipher, nonce []byte
		if err := rows.Scan(&plain, &cipher, &nonce); err != nil {
			return nil
		}
		texts = append(texts, r.decrypt(sessionID, plain, cipher, nonce))
	}
	// Reverse to oldest-first.
	for i, j := 0, len(texts)-1; i < j; i, j = i+1, j-1 {
		texts[i], texts[j] = texts[j], texts[i]
	}
	return texts
}

// decrypt resolves a segment's text from ciphertext or legacy plaintext.
func (r *Repo) decrypt(sessionID uuid.UUID, plain *string, cipher, nonce []byte) string {
	if len(cipher) > 0 && r.sealer != nil {
		if pt, err := r.sealer.Open(cipher, nonce, aad(sessionID)); err == nil {
			return string(pt)
		}
		return "[unable to decrypt]"
	}
	if plain != nil {
		return *plain
	}
	return ""
}

// saveFlag records one safety finding against a transcript segment (category
// only; no raw text).
func (r *Repo) saveFlag(ctx context.Context, sessionID, segmentID uuid.UUID, accountID *uuid.UUID, category string, severity int, model string) error {
	var accountArg any
	if accountID != nil {
		accountArg = *accountID
	}
	_, err := r.pool.Exec(ctx,
		`INSERT INTO moderation_flags
		   (session_id, transcript_segment_id, account_id, source, category, severity, rule, snippet)
		 VALUES ($1,$2,$3,'transcript',$4,$5,$6,NULL)`,
		sessionID, segmentID, accountArg, category, severity, model)
	if err != nil {
		return fmt.Errorf("transcript: save flag: %w", err)
	}
	return nil
}

// contextWindow is how many recent segments feed the scanner as context.
const contextWindow = 10

// Scanner classifies transcript text for safety risks (safety.Scanner). history
// is the recent transcript window (oldest first; may be nil).
type Scanner interface {
	Scan(ctx context.Context, text string, history []string) (safety.Verdict, error)
}

// Service stores transcript segments, derives speaker context, runs the safety
// scanner, records verdicts/flags, alerts on high severity, and auto-disconnects
// terminate-grade calls.
type Service struct {
	repo       *Repo
	scanner    Scanner
	verdicts   *safety.Repo
	alerter    Alerter
	terminator Terminator
	modQueue   *queue.Queue // when set, segment moderation runs async off the ingest path
}

// NewService builds the transcript ingest service. scanner, verdicts, alerter
// and terminator may be nil.
func NewService(repo *Repo, scanner Scanner, verdicts *safety.Repo, alerter Alerter, terminator Terminator) *Service {
	return &Service{repo: repo, scanner: scanner, verdicts: verdicts, alerter: alerter, terminator: terminator}
}

// SetAsyncModeration moves the (slow) semantic scan off the ingest hot path:
// Ingest persists the segment and enqueues it; HandleModerationJob workers scan
// and act. Keeps the analysis worker's POSTs fast under load.
func (s *Service) SetAsyncModeration(q *queue.Queue) { s.modQueue = q }

// IngestInput is what the ingest API supplies (alias/role are resolved here).
type IngestInput struct {
	SessionID uuid.UUID
	SpeakerID *uuid.UUID
	Text      string
	Lang      string
	StartMs   *int
	EndMs     *int
	IsFinal   bool
}

// Ingest validates + persists a segment (encrypted), scans it, records the
// verdict + flags, alerts admins on high severity, and auto-disconnects the
// call on a terminate-grade verdict.
func (s *Service) Ingest(ctx context.Context, in IngestInput) (Segment, safety.Verdict, error) {
	if strings.TrimSpace(in.Text) == "" {
		return Segment{}, safety.Allowed(), ErrEmptyText
	}
	role, alias, err := s.repo.speakerContext(ctx, in.SessionID, in.SpeakerID)
	if err != nil {
		return Segment{}, safety.Allowed(), err
	}
	seg := Segment{
		SessionID:    in.SessionID,
		SpeakerID:    in.SpeakerID,
		SpeakerAlias: alias,
		SpeakerRole:  role,
		Text:         in.Text,
		IsFinal:      in.IsFinal,
		StartMs:      in.StartMs,
		EndMs:        in.EndMs,
	}
	if in.Lang != "" {
		seg.Lang = &in.Lang
	}
	id, createdAt, err := s.repo.Save(ctx, seg)
	if err != nil {
		return Segment{}, safety.Allowed(), err
	}
	seg.ID = id
	seg.CreatedAt = createdAt

	if s.scanner == nil {
		return seg, safety.Allowed(), nil
	}

	// Async path: hand the persisted segment to a moderation worker (sub-ms
	// enqueue) so this ingest POST returns fast under load. The verdict is
	// resolved later by HandleModerationJob.
	if s.modQueue != nil {
		fields := map[string]string{
			"session": seg.SessionID.String(),
			"segment": seg.ID.String(),
			"text":    seg.Text,
		}
		if seg.SpeakerID != nil {
			fields["speaker"] = seg.SpeakerID.String()
		}
		if _, err := s.modQueue.Enqueue(ctx, fields); err != nil {
			return seg, safety.Allowed(), nil // best-effort; never fail ingest on a queue hiccup
		}
		return seg, safety.Allowed(), nil
	}

	// Legacy synchronous path.
	verdict, _ := s.scanner.Scan(ctx, seg.Text, nil)
	s.applyVerdict(ctx, seg, verdict)
	return seg, verdict, nil
}

// applyVerdict records flags + the verdict, alerts admins, and auto-disconnects
// on a terminate-grade verdict. Shared by the sync and async paths.
func (s *Service) applyVerdict(ctx context.Context, seg Segment, verdict safety.Verdict) {
	if !verdict.Flagged {
		return
	}
	for _, f := range verdict.Findings() {
		_ = s.repo.saveFlag(ctx, seg.SessionID, seg.ID, seg.SpeakerID, f.Category, f.Severity, f.Rule)
	}
	if s.verdicts != nil {
		mid := seg.ID
		_ = s.verdicts.Save(ctx, seg.SessionID, &mid, safety.SourceTranscript, verdict)
	}
	s.alert(ctx, seg, verdict)
	if verdict.Terminates() && s.terminator != nil {
		offender := uuid.Nil
		if seg.SpeakerID != nil {
			offender = *seg.SpeakerID
		}
		_ = s.terminator.TerminateForSafety(ctx, seg.SessionID, offender, safety.ActionTerminate, verdict.Categories)
	}
}

// HandleModerationJob is the async worker handler: it scans one enqueued segment
// and applies the verdict. Returns an error (for queue retry) only on scanner
// outage, so no moderation decision is silently dropped.
func (s *Service) HandleModerationJob(ctx context.Context, m queue.Message) error {
	sessionID, err1 := uuid.Parse(m.Values["session"])
	segmentID, err2 := uuid.Parse(m.Values["segment"])
	if err1 != nil || err2 != nil {
		return nil // malformed payload (our bug) — drop rather than retry forever
	}
	seg := Segment{SessionID: sessionID, ID: segmentID, Text: m.Values["text"]}
	if spk := m.Values["speaker"]; spk != "" {
		if id, err := uuid.Parse(spk); err == nil {
			seg.SpeakerID = &id
		}
	}
	if s.scanner == nil {
		return nil
	}
	history := s.repo.RecentTexts(ctx, sessionID, segmentID, contextWindow)
	verdict, err := s.scanner.Scan(ctx, seg.Text, history)
	if err != nil {
		return err // transient — let the queue retry
	}
	s.applyVerdict(ctx, seg, verdict)
	return nil
}

// alert publishes high-severity verdicts to the admin safety channel.
func (s *Service) alert(ctx context.Context, seg Segment, v safety.Verdict) {
	if s.alerter == nil || v.Severity < 3 {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"type":       "safety_flag",
		"source":     "transcript",
		"sessionId":  seg.SessionID.String(),
		"role":       seg.SpeakerRole,
		"categories": v.Categories,
		"severity":   v.Severity,
		"action":     v.Action,
	})
	if err != nil {
		return
	}
	_ = s.alerter.Publish(ctx, "admin:safety", payload)
}
