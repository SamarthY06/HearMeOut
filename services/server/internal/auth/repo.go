package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrAccountNotFound is returned when an account lookup misses.
var ErrAccountNotFound = errors.New("auth: account not found")

// Account is the minimal anonymous identity record. Role is legacy/default
// only; capability to listen is ListenerVerified (a verified `listeners` row).
type Account struct {
	ID                 uuid.UUID
	Role               string
	Status             string
	Alias              string
	Gender             *string
	Onboarded          bool
	IsListener         bool
	ListenerVerified   bool
	VerificationStatus *string // account-level identity status; nil = not submitted
}

// accountSelect is the shared projection for loading an account with its
// profile (alias/gender/onboarded) and listener capability.
const accountSelect = `
	SELECT a.id, a.role, a.status,
	       COALESCE(p.alias, ''), p.gender, COALESCE(p.onboarded, false),
	       (l.account_id IS NOT NULL) AS is_listener,
	       COALESCE(l.verification_status = 'verified', false) AS listener_verified,
	       a.verification_status::text
	  FROM accounts a
	  LEFT JOIN profiles  p ON p.account_id = a.id
	  LEFT JOIN listeners l ON l.account_id = a.id`

// Repo persists accounts and profiles.
type Repo struct {
	pool *pgxpool.Pool
}

// NewRepo builds a Repo over a pgx pool.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// FindOrCreateAccount returns the account for a phone hash, creating it (and a
// profile with a generated alias) on first sight. The bool reports creation.
func (r *Repo) FindOrCreateAccount(ctx context.Context, phoneHash []byte, role string) (Account, bool, error) {
	// Fast path: existing account.
	if acc, err := r.getByPhoneHash(ctx, phoneHash); err == nil {
		return acc, false, nil
	} else if !errors.Is(err, ErrAccountNotFound) {
		return Account{}, false, err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Account{}, false, fmt.Errorf("repo: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var id uuid.UUID
	err = tx.QueryRow(ctx,
		`INSERT INTO accounts (phone_hash, role) VALUES ($1, $2)
		 ON CONFLICT (phone_hash) DO NOTHING RETURNING id`,
		phoneHash, role).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// Lost a race; the account already exists. Re-read.
		if err := tx.Commit(ctx); err != nil {
			return Account{}, false, err
		}
		acc, err := r.getByPhoneHash(ctx, phoneHash)
		return acc, false, err
	}
	if err != nil {
		return Account{}, false, fmt.Errorf("repo: insert account: %w", err)
	}

	alias := GenerateAlias()
	if _, err := tx.Exec(ctx,
		`INSERT INTO profiles (account_id, alias) VALUES ($1, $2)`, id, alias); err != nil {
		return Account{}, false, fmt.Errorf("repo: insert profile: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Account{}, false, fmt.Errorf("repo: commit: %w", err)
	}
	return Account{ID: id, Role: role, Status: "active", Alias: alias}, true, nil
}

func (r *Repo) getByPhoneHash(ctx context.Context, phoneHash []byte) (Account, error) {
	var a Account
	err := r.pool.QueryRow(ctx, accountSelect+` WHERE a.phone_hash = $1`, phoneHash).
		Scan(&a.ID, &a.Role, &a.Status, &a.Alias, &a.Gender, &a.Onboarded, &a.IsListener, &a.ListenerVerified, &a.VerificationStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("repo: query phone hash: %w", err)
	}
	return a, nil
}

// GetByID loads an account (with alias, gender, onboarded, listener capability).
func (r *Repo) GetByID(ctx context.Context, id uuid.UUID) (Account, error) {
	var a Account
	err := r.pool.QueryRow(ctx, accountSelect+` WHERE a.id = $1`, id).
		Scan(&a.ID, &a.Role, &a.Status, &a.Alias, &a.Gender, &a.Onboarded, &a.IsListener, &a.ListenerVerified, &a.VerificationStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("repo: query id: %w", err)
	}
	return a, nil
}
