package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrSessionNotFound is returned when a session lookup misses.
var ErrSessionNotFound = errors.New("session: not found")

// Session is a seeker<->listener conversation record.
type Session struct {
	ID          uuid.UUID  `json:"id"`
	SeekerID    uuid.UUID  `json:"seeker_id"`
	ListenerID  uuid.UUID  `json:"listener_id"`
	Mode        string     `json:"mode"`
	Status      string     `json:"status"`
	Intent      *string    `json:"intent,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	DurationSec *int       `json:"duration_sec,omitempty"`
}

// Connection is a past listener a seeker can reconnect with ("Your People").
type Connection struct {
	ListenerID    uuid.UUID `json:"listener_id"`
	ListenerAlias string    `json:"listener_alias"`
	LastSeen      time.Time `json:"last_seen"`
	SessionCount  int       `json:"session_count"`
}

// Repo persists sessions.
type Repo struct {
	pool *pgxpool.Pool
}

// NewRepo builds a session Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// AliasOf returns the alias for an account id (empty string if none).
func (r *Repo) AliasOf(ctx context.Context, id uuid.UUID) (string, error) {
	var alias string
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(alias,'') FROM profiles WHERE account_id=$1`, id).Scan(&alias)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("repo: alias: %w", err)
	}
	return alias, nil
}

// Create inserts a new active session, optionally carrying the seeker's intent.
func (r *Repo) Create(ctx context.Context, seekerID, listenerID uuid.UUID, mode string, intent *string) (Session, error) {
	s := Session{SeekerID: seekerID, ListenerID: listenerID, Mode: mode, Status: "active", Intent: intent}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO sessions (seeker_id, listener_id, mode, status, intent)
		 VALUES ($1,$2,$3,'active',$4) RETURNING id, started_at`,
		seekerID, listenerID, mode, intent).Scan(&s.ID, &s.StartedAt)
	if err != nil {
		return Session{}, fmt.Errorf("repo: create session: %w", err)
	}
	return s, nil
}

// SetMode changes an active session's mode (e.g. chat -> call when a participant
// starts a voice call from within the chat).
func (r *Repo) SetMode(ctx context.Context, id uuid.UUID, mode string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE sessions SET mode=$2 WHERE id=$1 AND status='active'`, id, mode)
	if err != nil {
		return fmt.Errorf("repo: set mode: %w", err)
	}
	return nil
}

// Get loads a session by id.
func (r *Repo) Get(ctx context.Context, id uuid.UUID) (Session, error) {
	var s Session
	err := r.pool.QueryRow(ctx,
		`SELECT id, seeker_id, listener_id, mode, status, intent, started_at, ended_at, duration_sec
		   FROM sessions WHERE id=$1`, id).
		Scan(&s.ID, &s.SeekerID, &s.ListenerID, &s.Mode, &s.Status, &s.Intent, &s.StartedAt, &s.EndedAt, &s.DurationSec)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("repo: get session: %w", err)
	}
	return s, nil
}

// End marks a session ended and computes its duration. It is idempotent for
// already-ended sessions (returns the stored row).
func (r *Repo) End(ctx context.Context, id uuid.UUID) (Session, error) {
	var s Session
	err := r.pool.QueryRow(ctx,
		`UPDATE sessions
		    SET status='ended', ended_at=now(),
		        duration_sec=EXTRACT(EPOCH FROM (now()-started_at))::int
		  WHERE id=$1 AND status='active'
		  RETURNING id, seeker_id, listener_id, mode, status, intent, started_at, ended_at, duration_sec`, id).
		Scan(&s.ID, &s.SeekerID, &s.ListenerID, &s.Mode, &s.Status, &s.Intent, &s.StartedAt, &s.EndedAt, &s.DurationSec)
	if errors.Is(err, pgx.ErrNoRows) {
		// Either not found or already ended; fall back to a plain read.
		return r.Get(ctx, id)
	}
	if err != nil {
		return Session{}, fmt.Errorf("repo: end session: %w", err)
	}
	return s, nil
}

// IncrementSessionCount bumps a listener's lifetime completed-session counter.
// A no-op for accounts without a listeners row.
func (r *Repo) IncrementSessionCount(ctx context.Context, listenerID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE listeners SET total_sessions = total_sessions + 1, updated_at = now()
		  WHERE account_id = $1`, listenerID)
	if err != nil {
		return fmt.Errorf("repo: increment session count: %w", err)
	}
	return nil
}

// SaveFeedback upserts a participant's post-session rating. sentiment is +1
// (helped) or -1 (didn't). One row per (session, rater).
func (r *Repo) SaveFeedback(ctx context.Context, sessionID, raterID, rateeID uuid.UUID, sentiment int, wouldReconnect bool, tags []string) error {
	if tags == nil {
		tags = []string{}
	}
	_, err := r.pool.Exec(ctx,
		`INSERT INTO session_feedback (session_id, rater_id, ratee_id, sentiment, would_reconnect, tags)
		 VALUES ($1,$2,$3,$4,$5,$6)
		 ON CONFLICT (session_id, rater_id) DO UPDATE
		   SET sentiment=EXCLUDED.sentiment, would_reconnect=EXCLUDED.would_reconnect,
		       tags=EXCLUDED.tags, created_at=now()`,
		sessionID, raterID, rateeID, sentiment, wouldReconnect, tags)
	if err != nil {
		return fmt.Errorf("repo: save feedback: %w", err)
	}
	return nil
}

// RecomputeListenerRating refreshes a listener's aggregate rating from all the
// feedback they've received, using a Bayesian average (prior 3.5/5 with weight
// 5) so a single rating can't swing the score and the unrated aren't punished.
func (r *Repo) RecomputeListenerRating(ctx context.Context, listenerID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE listeners l
		    SET rating = (((5 * 0.7) + a.pos) / (5 + a.n)) * 5,
		        updated_at = now()
		   FROM (
		     SELECT COUNT(*) AS n,
		            COUNT(*) FILTER (WHERE sentiment > 0) AS pos
		       FROM session_feedback WHERE ratee_id = $1
		   ) a
		  WHERE l.account_id = $1`, listenerID)
	if err != nil {
		return fmt.Errorf("repo: recompute rating: %w", err)
	}
	return nil
}

// Connections returns the distinct listeners a seeker has talked to, most
// recent first - the data behind the "Your People" reconnect map.
func (r *Repo) Connections(ctx context.Context, seekerID uuid.UUID, limit int) ([]Connection, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT s.listener_id, COALESCE(p.alias,''), MAX(s.started_at) AS last_seen, COUNT(*)
		   FROM sessions s
		   LEFT JOIN profiles p ON p.account_id = s.listener_id
		  WHERE s.seeker_id=$1
		  GROUP BY s.listener_id, p.alias
		  ORDER BY last_seen DESC
		  LIMIT $2`, seekerID, limit)
	if err != nil {
		return nil, fmt.Errorf("repo: connections: %w", err)
	}
	defer rows.Close()

	var out []Connection
	for rows.Next() {
		var c Connection
		if err := rows.Scan(&c.ListenerID, &c.ListenerAlias, &c.LastSeen, &c.SessionCount); err != nil {
			return nil, fmt.Errorf("repo: scan connection: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
