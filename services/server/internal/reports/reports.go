// Package reports handles user safety reporting + blocking. A report links a
// reporter to a session (and the other participant); a block hides two users
// from each other in matching. Both feed the admin moderation queue.
package reports

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Valid report reasons (the mobile reason chips).
var validReasons = map[string]bool{
	"harassment":       true,
	"inappropriate":    true,
	"uncomfortable":    true,
	"spam":             true,
	"money_or_contact": true,
	"safety":           true,
	"other":            true,
}

// Errors.
var (
	ErrInvalidReason  = errors.New("reports: invalid reason")
	ErrNotParticipant = errors.New("reports: reporter was not in this session")
)

// SessionLookup returns a session's two participants (implemented by session.Repo).
type SessionLookup interface {
	Participants(ctx context.Context, sessionID uuid.UUID) (seeker, listener uuid.UUID, err error)
}

// Repo persists reports + blocks.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds the reports repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// CreateReport stores a report; reportedID is the other session participant.
func (r *Repo) CreateReport(ctx context.Context, sessionID, reporterID, reportedID uuid.UUID, reason, details string) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.pool.QueryRow(ctx,
		`INSERT INTO reports (session_id, reporter_id, reported_id, reason, details, status)
		 VALUES ($1,$2,$3,$4,$5,'open') RETURNING id`,
		sessionID, reporterID, reportedID, reason, details).Scan(&id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("reports: create: %w", err)
	}
	return id, nil
}

// Block adds a one-way block (blocker hides blocked). Idempotent.
func (r *Repo) Block(ctx context.Context, blocker, blocked uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
		blocker, blocked)
	return err
}

// Unblock removes a block.
func (r *Repo) Unblock(ctx context.Context, blocker, blocked uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM blocks WHERE blocker_id=$1 AND blocked_id=$2`, blocker, blocked)
	return err
}

// BlockedBoth returns every account id that should be hidden from `accountID` in
// matching — anyone they blocked OR who blocked them (mutual exclusion).
func (r *Repo) BlockedBoth(ctx context.Context, accountID uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT blocked_id FROM blocks WHERE blocker_id=$1
		 UNION
		 SELECT blocker_id FROM blocks WHERE blocked_id=$1`, accountID)
	if err != nil {
		return nil, fmt.Errorf("reports: blocked: %w", err)
	}
	defer rows.Close()
	set := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		set[id] = true
	}
	return set, rows.Err()
}

// Service coordinates reporting/blocking with session-participant checks.
type Service struct {
	repo     *Repo
	sessions SessionLookup
}

// NewService wires the reports service.
func NewService(repo *Repo, sessions SessionLookup) *Service {
	return &Service{repo: repo, sessions: sessions}
}

// Report files a report. The reporter must be a participant in the session; the
// reported user is derived as the other participant. Optionally blocks them too.
func (s *Service) Report(ctx context.Context, sessionID, reporterID uuid.UUID, reason, details string, alsoBlock bool) (uuid.UUID, error) {
	if !validReasons[reason] {
		return uuid.Nil, ErrInvalidReason
	}
	seeker, listener, err := s.sessions.Participants(ctx, sessionID)
	if err != nil {
		return uuid.Nil, err
	}
	var reported uuid.UUID
	switch reporterID {
	case seeker:
		reported = listener
	case listener:
		reported = seeker
	default:
		return uuid.Nil, ErrNotParticipant
	}
	id, err := s.repo.CreateReport(ctx, sessionID, reporterID, reported, reason, details)
	if err != nil {
		return uuid.Nil, err
	}
	if alsoBlock {
		_ = s.repo.Block(ctx, reporterID, reported)
	}
	return id, nil
}

// Block / Unblock are direct user actions.
func (s *Service) Block(ctx context.Context, blocker, blocked uuid.UUID) error {
	if blocker == blocked {
		return nil
	}
	return s.repo.Block(ctx, blocker, blocked)
}

func (s *Service) Unblock(ctx context.Context, blocker, blocked uuid.UUID) error {
	return s.repo.Unblock(ctx, blocker, blocked)
}

// Blocked exposes the mutual block set for the matcher.
func (s *Service) Blocked(ctx context.Context, accountID uuid.UUID) (map[uuid.UUID]bool, error) {
	return s.repo.BlockedBoth(ctx, accountID)
}
