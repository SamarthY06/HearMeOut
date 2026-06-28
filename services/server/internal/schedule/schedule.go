// Package schedule lets a seeker and listener agree to talk at a later time (the
// fallback when no one is free now). At the agreed time a worker prompts the
// seeker to reconnect via the normal pinned-listener flow, so matching, escrow,
// and the call/chat path are all reused — scheduling adds no new money logic.
package schedule

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Statuses.
const (
	StatusProposed  = "proposed"
	StatusAccepted  = "accepted"
	StatusCancelled = "cancelled"
	StatusFulfilled = "fulfilled"
	StatusNoShow    = "no_show"
)

// Domain errors.
var (
	ErrNotFound  = errors.New("schedule: not found")
	ErrForbidden = errors.New("schedule: not a participant")
	ErrPastTime  = errors.New("schedule: time must be in the future")
	ErrState     = errors.New("schedule: invalid state for this action")
)

// Scheduled is one proposed/agreed future session.
type Scheduled struct {
	ID          uuid.UUID `json:"id"`
	SeekerID    uuid.UUID `json:"seeker_id"`
	ListenerID  uuid.UUID `json:"listener_id"`
	ProposedBy  uuid.UUID `json:"proposed_by"`
	ScheduledAt time.Time `json:"scheduled_at"`
	Mode        string    `json:"mode"`
	Status      string    `json:"status"`
}

// Repo is the scheduling data layer.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a scheduling repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Create inserts a proposed schedule.
func (r *Repo) Create(ctx context.Context, s Scheduled) (Scheduled, error) {
	err := r.pool.QueryRow(ctx,
		`INSERT INTO scheduled_sessions (seeker_id, listener_id, proposed_by, scheduled_at, mode, status)
		 VALUES ($1,$2,$3,$4,$5,'proposed') RETURNING id, status`,
		s.SeekerID, s.ListenerID, s.ProposedBy, s.ScheduledAt, s.Mode).Scan(&s.ID, &s.Status)
	if err != nil {
		return Scheduled{}, fmt.Errorf("schedule: create: %w", err)
	}
	return s, nil
}

// Get loads a schedule by id.
func (r *Repo) Get(ctx context.Context, id uuid.UUID) (Scheduled, error) {
	var s Scheduled
	err := r.pool.QueryRow(ctx,
		`SELECT id, seeker_id, listener_id, proposed_by, scheduled_at, mode, status
		   FROM scheduled_sessions WHERE id=$1`, id).
		Scan(&s.ID, &s.SeekerID, &s.ListenerID, &s.ProposedBy, &s.ScheduledAt, &s.Mode, &s.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Scheduled{}, ErrNotFound
	}
	if err != nil {
		return Scheduled{}, fmt.Errorf("schedule: get: %w", err)
	}
	return s, nil
}

// SetStatus transitions a schedule from one status to another, atomically.
// Returns ErrState if it isn't currently in `from`.
func (r *Repo) SetStatus(ctx context.Context, id uuid.UUID, from, to string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE scheduled_sessions SET status=$3, updated_at=now() WHERE id=$1 AND status=$2`,
		id, from, to)
	if err != nil {
		return fmt.Errorf("schedule: set status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrState
	}
	return nil
}

// Upcoming lists a user's future, non-terminal schedules (as seeker or listener).
func (r *Repo) Upcoming(ctx context.Context, accountID uuid.UUID) ([]Scheduled, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, seeker_id, listener_id, proposed_by, scheduled_at, mode, status
		   FROM scheduled_sessions
		  WHERE (seeker_id=$1 OR listener_id=$1)
		    AND status IN ('proposed','accepted')
		  ORDER BY scheduled_at ASC LIMIT 50`, accountID)
	if err != nil {
		return nil, fmt.Errorf("schedule: upcoming: %w", err)
	}
	defer rows.Close()
	var out []Scheduled
	for rows.Next() {
		var s Scheduled
		if err := rows.Scan(&s.ID, &s.SeekerID, &s.ListenerID, &s.ProposedBy, &s.ScheduledAt, &s.Mode, &s.Status); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DueForConnect returns accepted schedules whose time has arrived and that have
// not yet fired the connect prompt.
func (r *Repo) DueForConnect(ctx context.Context, now time.Time) ([]Scheduled, error) {
	return r.scanList(ctx,
		`SELECT id, seeker_id, listener_id, proposed_by, scheduled_at, mode, status
		   FROM scheduled_sessions
		  WHERE status='accepted' AND fired_at IS NULL AND scheduled_at <= $1
		  ORDER BY scheduled_at ASC LIMIT 100`, now)
}

// DueForReminder returns accepted schedules entering the reminder window that
// have not been reminded yet.
func (r *Repo) DueForReminder(ctx context.Context, from, to time.Time) ([]Scheduled, error) {
	return r.scanList(ctx,
		`SELECT id, seeker_id, listener_id, proposed_by, scheduled_at, mode, status
		   FROM scheduled_sessions
		  WHERE status='accepted' AND reminded_at IS NULL
		    AND scheduled_at > $1 AND scheduled_at <= $2
		  ORDER BY scheduled_at ASC LIMIT 100`, from, to)
}

func (r *Repo) scanList(ctx context.Context, q string, args ...any) ([]Scheduled, error) {
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Scheduled
	for rows.Next() {
		var s Scheduled
		if err := rows.Scan(&s.ID, &s.SeekerID, &s.ListenerID, &s.ProposedBy, &s.ScheduledAt, &s.Mode, &s.Status); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// MarkReminded / MarkFired stamp the worker's progress (idempotency guards).
func (r *Repo) MarkReminded(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE scheduled_sessions SET reminded_at=now() WHERE id=$1`, id)
	return err
}

func (r *Repo) MarkFired(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE scheduled_sessions SET fired_at=now() WHERE id=$1`, id)
	return err
}
