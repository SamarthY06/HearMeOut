package waitlist

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repo is the waitlist data layer.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a waitlist Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Entry is a waitlist row.
type Entry struct {
	Joined   bool
	Admitted bool
	Position int // 1-based position among pending (0 once admitted / not joined)
}

// Get returns the account's waitlist state, computing live queue position.
func (r *Repo) Get(ctx context.Context, accountID uuid.UUID) (Entry, error) {
	var joinedAt *string
	var admitted bool
	err := r.pool.QueryRow(ctx,
		`SELECT joined_at::text, admitted_at IS NOT NULL FROM waitlist WHERE account_id=$1`, accountID).
		Scan(&joinedAt, &admitted)
	if errors.Is(err, pgx.ErrNoRows) {
		return Entry{Joined: false}, nil
	}
	if err != nil {
		return Entry{}, fmt.Errorf("waitlist: get: %w", err)
	}
	e := Entry{Joined: true, Admitted: admitted}
	if !admitted {
		// Position = how many pending joined at or before me (1-based).
		if err := r.pool.QueryRow(ctx,
			`SELECT count(*) FROM waitlist
			  WHERE admitted_at IS NULL
			    AND joined_at <= (SELECT joined_at FROM waitlist WHERE account_id=$1)`, accountID).
			Scan(&e.Position); err != nil {
			return Entry{}, fmt.Errorf("waitlist: position: %w", err)
		}
	}
	return e, nil
}

// Join adds a pending row if absent (idempotent). No-op if already present.
func (r *Repo) Join(ctx context.Context, accountID uuid.UUID, source string) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO waitlist (account_id, source) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
		accountID, source)
	if err != nil {
		return fmt.Errorf("waitlist: join: %w", err)
	}
	return nil
}

// Admit marks one account admitted (idempotent). Also inserts an admitted row if
// the account was never on the list (skip-the-line, e.g. became a listener).
func (r *Repo) Admit(ctx context.Context, accountID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO waitlist (account_id, admitted_at) VALUES ($1, now())
		 ON CONFLICT (account_id) DO UPDATE SET admitted_at = COALESCE(waitlist.admitted_at, now())`,
		accountID)
	if err != nil {
		return fmt.Errorf("waitlist: admit: %w", err)
	}
	return nil
}

// AdmittedCount is the number of admitted seekers (capacity accounting).
func (r *Repo) AdmittedCount(ctx context.Context) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM waitlist WHERE admitted_at IS NOT NULL`).Scan(&n)
	return n, err
}

// Settings is the admission policy.
type Settings struct {
	MaxActiveSeekers int
	BatchSize        int
	AutoAdmit        bool
}

// Settings reads the singleton admission policy.
func (r *Repo) Settings(ctx context.Context) (Settings, error) {
	var s Settings
	err := r.pool.QueryRow(ctx,
		`SELECT max_active_seekers, batch_size, auto_admit FROM admission_settings WHERE id`).
		Scan(&s.MaxActiveSeekers, &s.BatchSize, &s.AutoAdmit)
	if errors.Is(err, pgx.ErrNoRows) {
		return Settings{MaxActiveSeekers: 25, BatchSize: 10, AutoAdmit: true}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("waitlist: settings: %w", err)
	}
	return s, nil
}

// AdmitOldest admits up to n oldest pending accounts and returns the admitted ids.
func (r *Repo) AdmitOldest(ctx context.Context, n int) ([]uuid.UUID, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx,
		`UPDATE waitlist SET admitted_at = now()
		  WHERE account_id IN (
		    SELECT account_id FROM waitlist WHERE admitted_at IS NULL
		    ORDER BY joined_at ASC LIMIT $1 FOR UPDATE SKIP LOCKED)
		  RETURNING account_id`, n)
	if err != nil {
		return nil, fmt.Errorf("waitlist: admit oldest: %w", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
