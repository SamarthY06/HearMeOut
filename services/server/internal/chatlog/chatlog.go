// Package chatlog durably persists chat messages to Postgres for safety
// auditing. Message bodies are encrypted at rest (see internal/crypto): only
// ciphertext is stored, and the admin conversation viewer decrypts through the
// audited API path. Each message's safety verdict + any flags are recorded for
// the operator timeline. It is the write path behind realtime.Persister and the
// read path for the admin viewer.
package chatlog

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/crypto"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// systemSenderID stands in as the sender for system messages (call events). It
// is the seeded AI/system account (migration 0018), so the NOT NULL sender_id
// FK is satisfied without a real participant. The client lays call-event chips
// out sender-agnostically, so this id is never surfaced.
var systemSenderID = uuid.MustParse("00000000-0000-0000-0000-0000000a1c0a")

// Message is a stored chat message (pseudonymous: alias + account UUID only).
// Kind is 'text' for normal chat and 'call_event' for a system call chip; a
// call-event row carries Event ('call_started'/'call_ended') and, when known,
// DurationSec.
type Message struct {
	ID          uuid.UUID `json:"id"`
	SessionID   uuid.UUID `json:"session_id"`
	SenderID    uuid.UUID `json:"sender_id"`
	SenderAlias string    `json:"sender_alias"`
	Body        string    `json:"body"`
	Kind        string    `json:"kind"`
	Event       string    `json:"event,omitempty"`
	DurationSec *int      `json:"duration_sec,omitempty"`
	SentAt      time.Time `json:"sent_at"`
}

// Repo persists and reads chat messages, encrypting bodies at rest.
type Repo struct {
	pool   *pgxpool.Pool
	sealer *crypto.Sealer // nil => plaintext (dev only)
}

// NewRepo builds a chatlog Repo. sealer may be nil to disable encryption.
func NewRepo(pool *pgxpool.Pool, sealer *crypto.Sealer) *Repo {
	return &Repo{pool: pool, sealer: sealer}
}

// Save inserts a message (encrypting the body when a sealer is configured) and
// returns its id.
func (r *Repo) Save(ctx context.Context, sessionID, senderID uuid.UUID, alias, body, clientMsgID string, ts time.Time) (uuid.UUID, error) {
	var cmid *string
	if clientMsgID != "" {
		cmid = &clientMsgID
	}
	var id uuid.UUID
	if r.sealer != nil {
		cipher, nonce, err := r.sealer.Seal([]byte(body), aad(sessionID))
		if err != nil {
			return uuid.Nil, fmt.Errorf("chatlog: seal: %w", err)
		}
		kid := r.sealer.KeyID()
		err = r.pool.QueryRow(ctx,
			`INSERT INTO messages (session_id, sender_id, sender_alias, body_cipher, body_nonce, key_id, client_msg_id, sent_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
			sessionID, senderID, alias, cipher, nonce, kid, cmid, ts).Scan(&id)
		if err != nil {
			return uuid.Nil, fmt.Errorf("chatlog: save: %w", err)
		}
		return id, nil
	}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO messages (session_id, sender_id, sender_alias, body, client_msg_id, sent_at)
		 VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		sessionID, senderID, alias, body, cmid, ts).Scan(&id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("chatlog: save: %w", err)
	}
	return id, nil
}

// List returns messages for a session, oldest first (admin conversation view),
// decrypting bodies as needed.
func (r *Repo) List(ctx context.Context, sessionID uuid.UUID, limit int) ([]Message, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, session_id, sender_id, sender_alias, body, body_cipher, body_nonce, kind, event, duration_sec, sent_at
		   FROM messages WHERE session_id=$1 ORDER BY sent_at ASC LIMIT $2`, sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("chatlog: list: %w", err)
	}
	return r.scanMessages(sessionID, rows)
}

// ListRecent returns the MOST RECENT `limit` messages for a session in
// chronological order (oldest-first). It backs the realtime history fallback:
// when a session's ephemeral Redis window has expired (1h TTL) the durable log
// is the source of truth so a returning participant still sees the thread.
func (r *Repo) ListRecent(ctx context.Context, sessionID uuid.UUID, limit int) ([]Message, error) {
	if limit <= 0 || limit > 1000 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, session_id, sender_id, sender_alias, body, body_cipher, body_nonce, kind, event, duration_sec, sent_at
		   FROM (
		     SELECT id, session_id, sender_id, sender_alias, body, body_cipher, body_nonce, kind, event, duration_sec, sent_at
		       FROM messages WHERE session_id=$1 ORDER BY sent_at DESC LIMIT $2
		   ) recent
		  ORDER BY sent_at ASC`, sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("chatlog: list recent: %w", err)
	}
	return r.scanMessages(sessionID, rows)
}

// scanMessages decodes a message result set (decrypting bodies) and closes it.
func (r *Repo) scanMessages(sessionID uuid.UUID, rows pgx.Rows) ([]Message, error) {
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var plain *string
		var cipher, nonce []byte
		var event *string
		if err := rows.Scan(&m.ID, &m.SessionID, &m.SenderID, &m.SenderAlias, &plain, &cipher, &nonce, &m.Kind, &event, &m.DurationSec, &m.SentAt); err != nil {
			return nil, fmt.Errorf("chatlog: scan: %w", err)
		}
		if event != nil {
			m.Event = *event
		}
		m.Body = r.decrypt(sessionID, plain, cipher, nonce)
		out = append(out, m)
	}
	return out, rows.Err()
}

// SaveCallEvent inserts a system call-event message (kind='call_event') for a
// session. The sender is the seeded system account so the NOT NULL sender_id FK
// holds. durationSec is stored only when > 0 (an unknown/zero duration is left
// NULL so the chip renders without one). It is idempotent: the partial unique
// index on (session_id, event) makes a retry / double-end a no-op, and
// `inserted` reports whether a new row was actually written so the caller only
// fans the chip out once.
func (r *Repo) SaveCallEvent(ctx context.Context, sessionID uuid.UUID, event string, durationSec int, ts time.Time) (id uuid.UUID, inserted bool, err error) {
	var dur *int
	if durationSec > 0 {
		dur = &durationSec
	}
	err = r.pool.QueryRow(ctx,
		`INSERT INTO messages (session_id, sender_id, sender_alias, kind, event, duration_sec, sent_at)
		 VALUES ($1,$2,'','call_event',$3,$4,$5)
		 ON CONFLICT (session_id, event) WHERE kind = 'call_event' DO NOTHING
		 RETURNING id`,
		sessionID, systemSenderID, event, dur, ts).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil // already recorded (idempotent)
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("chatlog: save call event: %w", err)
	}
	return id, true, nil
}

// decrypt resolves a row's body from either the ciphertext or legacy plaintext.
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

// aad binds ciphertext to its session so it cannot be replayed elsewhere.
func aad(sessionID uuid.UUID) []byte { b := sessionID; return b[:] }

// saveFlag records one safety finding (category only; no raw text).
func (r *Repo) saveFlag(ctx context.Context, sessionID uuid.UUID, messageID, accountID uuid.UUID, category string, severity int, model string) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO moderation_flags (session_id, message_id, account_id, source, category, severity, rule, snippet)
		 VALUES ($1,$2,$3,'chat',$4,$5,$6,NULL)`,
		sessionID, messageID, accountID, category, severity, model)
	if err != nil {
		return fmt.Errorf("chatlog: save flag: %w", err)
	}
	return nil
}

// Sink implements realtime.Persister: it stores the (encrypted) message and
// records its safety verdict + flags. Scanning happens in the realtime service
// (so it can act on the verdict before delivery); the verdict is passed in.
type Sink struct {
	repo     *Repo
	verdicts *safety.Repo
}

// NewSink builds the persistence sink.
func NewSink(repo *Repo, verdicts *safety.Repo) *Sink {
	return &Sink{repo: repo, verdicts: verdicts}
}

// Persist stores a message and records its verdict + flags. Implements
// realtime.Persister.
func (s *Sink) Persist(ctx context.Context, sessionID, senderID uuid.UUID, senderAlias, body, clientMsgID string, ts time.Time, v safety.Verdict) error {
	id, err := s.repo.Save(ctx, sessionID, senderID, senderAlias, body, clientMsgID, ts)
	if err != nil {
		return err
	}
	if v.Flagged {
		for _, f := range v.Findings() {
			if ferr := s.repo.saveFlag(ctx, sessionID, id, senderID, f.Category, f.Severity, f.Rule); ferr != nil {
				return ferr
			}
		}
		if s.verdicts != nil {
			mid := id
			_ = s.verdicts.Save(ctx, sessionID, &mid, safety.SourceChat, v)
		}
	}
	return nil
}

// PersistCallEvent durably records a system call-event message and reports
// whether a new row was written (false = the event was already recorded, so the
// live fan-out should be skipped for idempotency).
func (s *Sink) PersistCallEvent(ctx context.Context, sessionID uuid.UUID, event string, durationSec int, ts time.Time) (bool, error) {
	_, inserted, err := s.repo.SaveCallEvent(ctx, sessionID, event, durationSec, ts)
	return inserted, err
}
