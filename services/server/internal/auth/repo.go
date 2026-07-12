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
	// Per-role agreement acceptance (derived from the *_agreement_accepted_at
	// timestamps being non-null). Tells the client whether to show each agreement.
	SeekerAgreementAccepted   bool
	ListenerAgreementAccepted bool
}

// accountSelect is the shared projection for loading an account with its
// profile (alias/gender/onboarded) and listener capability.
const accountSelect = `
	SELECT a.id, a.role, a.status,
	       COALESCE(p.alias, ''), p.gender, COALESCE(p.onboarded, false),
	       (l.account_id IS NOT NULL) AS is_listener,
	       COALESCE(l.verification_status = 'verified', false) AS listener_verified,
	       a.verification_status::text,
	       (a.seeker_agreement_accepted_at IS NOT NULL) AS seeker_agreement_accepted,
	       (a.listener_agreement_accepted_at IS NOT NULL) AS listener_agreement_accepted
	  FROM accounts a
	  LEFT JOIN profiles  p ON p.account_id = a.id
	  LEFT JOIN listeners l ON l.account_id = a.id`

// Repo persists accounts and profiles.
type Repo struct {
	pool *pgxpool.Pool
}

// NewRepo builds a Repo over a pgx pool.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// FindOrCreateByProvider returns the account for a social identity
// (provider + subject), creating it (and a profile with a generated alias) on
// first sight. The provider-verified email is stored and email_verified is set,
// so the existing seeker email gate is satisfied without a separate OTP. The
// bool reports whether the account was created by this call.
func (r *Repo) FindOrCreateByProvider(ctx context.Context, provider, sub, providerEmail string) (Account, bool, error) {
	if acc, err := r.getByProvider(ctx, provider, sub); err == nil {
		return acc, false, nil
	} else if !errors.Is(err, ErrAccountNotFound) {
		return Account{}, false, err
	}

	var email any
	if providerEmail != "" {
		email = providerEmail
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Account{}, false, fmt.Errorf("repo: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var id uuid.UUID
	err = tx.QueryRow(ctx,
		`INSERT INTO accounts (auth_provider, provider_sub, email, email_verified, role)
		 VALUES ($1, $2, $3::text, ($3::text IS NOT NULL), 'seeker')
		 ON CONFLICT (auth_provider, provider_sub) WHERE provider_sub IS NOT NULL
		 DO NOTHING RETURNING id`,
		provider, sub, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// Lost a race; the account already exists. Re-read.
		if err := tx.Commit(ctx); err != nil {
			return Account{}, false, err
		}
		acc, err := r.getByProvider(ctx, provider, sub)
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
	return Account{ID: id, Role: "seeker", Status: "active", Alias: alias}, true, nil
}

func (r *Repo) getByProvider(ctx context.Context, provider, sub string) (Account, error) {
	var a Account
	// provider_sub is nulled on SoftDelete, so an archived account can never match
	// here (its provider_sub is NULL, never equal to $2). The status guard is
	// belt-and-suspenders: even if some row kept a provider_sub, a 'deleted'
	// account is never re-linked, so re-login always falls through to a fresh INSERT.
	err := r.pool.QueryRow(ctx, accountSelect+` WHERE a.auth_provider = $1 AND a.provider_sub = $2 AND a.status <> 'deleted'`, provider, sub).
		Scan(&a.ID, &a.Role, &a.Status, &a.Alias, &a.Gender, &a.Onboarded, &a.IsListener, &a.ListenerVerified, &a.VerificationStatus, &a.SeekerAgreementAccepted, &a.ListenerAgreementAccepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("repo: query provider: %w", err)
	}
	return a, nil
}

// SetPhone stores a validated E.164 phone number on the account (a contact
// attribute, not the identity). Returns ErrAccountNotFound if the id is unknown.
func (r *Repo) SetPhone(ctx context.Context, id uuid.UUID, e164 string) error {
	ct, err := r.pool.Exec(ctx,
		`UPDATE accounts SET phone_e164 = $2, updated_at = now() WHERE id = $1`, id, e164)
	if err != nil {
		return fmt.Errorf("repo: set phone: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrAccountNotFound
	}
	return nil
}

// AcceptAgreement records that the caller accepted the guidelines for a role by
// stamping the matching *_agreement_accepted_at column with now(). Idempotent:
// re-accepting simply refreshes the timestamp. role must be "seeker" or
// "listener" (validated by the caller). Returns the account's refreshed flags.
func (r *Repo) AcceptAgreement(ctx context.Context, id uuid.UUID, role string) (Account, error) {
	var col string
	switch role {
	case "seeker":
		col = "seeker_agreement_accepted_at"
	case "listener":
		col = "listener_agreement_accepted_at"
	default:
		return Account{}, ErrInvalidInput
	}
	ct, err := r.pool.Exec(ctx,
		`UPDATE accounts SET `+col+` = now(), updated_at = now() WHERE id = $1`, id)
	if err != nil {
		return Account{}, fmt.Errorf("repo: accept agreement: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return Account{}, ErrAccountNotFound
	}
	return r.GetByID(ctx, id)
}

// MarkWelcomed atomically flips welcomed false->true, returning true only if
// THIS call performed the flip. Used to send the welcome email exactly once,
// race-free across concurrent logins.
func (r *Repo) MarkWelcomed(ctx context.Context, id uuid.UUID) (bool, error) {
	ct, err := r.pool.Exec(ctx,
		`UPDATE accounts SET welcomed = true WHERE id = $1 AND welcomed = false`, id)
	if err != nil {
		return false, fmt.Errorf("repo: mark welcomed: %w", err)
	}
	return ct.RowsAffected() > 0, nil
}

// SoftDelete anonymises and tombstones an account so the user can no longer
// authenticate. Session and report history is kept for the safety audit trail.
// The phone_hash is scrambled so the same number can re-register as a new account.
func (r *Repo) SoftDelete(ctx context.Context, id uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: delete: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Clear all identity linkage + PII and mark deleted. Nulling the provider
	// identity lets the same Google/Apple account (or phone) re-register fresh as a
	// brand-new account. Subsequent GET /v1/me on any cached JWT returns
	// account_not_found, signalling the client to clear local state.
	if _, err := tx.Exec(ctx,
		`UPDATE accounts
		    SET phone_hash = gen_random_bytes(32),
		        auth_provider = NULL,
		        provider_sub = NULL,
		        email = NULL,
		        email_verified = false,
		        phone_e164 = NULL,
		        status = 'deleted',
		        updated_at = now()
		  WHERE id = $1`,
		id); err != nil {
		return fmt.Errorf("auth: delete: accounts: %w", err)
	}
	// Wipe PII from the profile row (kept to avoid FK violations from sessions).
	if _, err := tx.Exec(ctx,
		`UPDATE profiles SET alias = 'Deleted User', about = null, prompts = '[]'::jsonb,
		                     languages = '{}', topics = '{}', city = null
		 WHERE account_id = $1`,
		id); err != nil {
		return fmt.Errorf("auth: delete: profile: %w", err)
	}
	// Revoke push tokens and remove listener capability.
	if _, err := tx.Exec(ctx, `DELETE FROM device_tokens WHERE account_id = $1`, id); err != nil {
		return fmt.Errorf("auth: delete: device_tokens: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM listeners WHERE account_id = $1`, id); err != nil {
		return fmt.Errorf("auth: delete: listeners: %w", err)
	}
	return tx.Commit(ctx)
}

// GetByID loads an account (with alias, gender, onboarded, listener capability).
func (r *Repo) GetByID(ctx context.Context, id uuid.UUID) (Account, error) {
	var a Account
	err := r.pool.QueryRow(ctx, accountSelect+` WHERE a.id = $1`, id).
		Scan(&a.ID, &a.Role, &a.Status, &a.Alias, &a.Gender, &a.Onboarded, &a.IsListener, &a.ListenerVerified, &a.VerificationStatus, &a.SeekerAgreementAccepted, &a.ListenerAgreementAccepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("repo: query id: %w", err)
	}
	return a, nil
}

// SeekerAgreementAccepted reports whether the account has accepted the seeker
// agreement (seeker_agreement_accepted_at IS NOT NULL). A single indexed
// primary-key lookup; used for server-side consent enforcement on the seek /
// AI-start paths (belt-and-suspenders over the client redirect).
func (r *Repo) SeekerAgreementAccepted(ctx context.Context, id uuid.UUID) (bool, error) {
	return r.agreementAccepted(ctx, id, "seeker_agreement_accepted_at")
}

// ListenerAgreementAccepted reports whether the account has accepted the
// listener agreement (listener_agreement_accepted_at IS NOT NULL). Used to gate
// going online (belt-and-suspenders over the client redirect).
func (r *Repo) ListenerAgreementAccepted(ctx context.Context, id uuid.UUID) (bool, error) {
	return r.agreementAccepted(ctx, id, "listener_agreement_accepted_at")
}

// agreementAccepted reads whether a per-role agreement timestamp is set. col is
// a fixed internal constant (never user input), so string-building the column is
// safe here.
func (r *Repo) agreementAccepted(ctx context.Context, id uuid.UUID, col string) (bool, error) {
	var ok bool
	err := r.pool.QueryRow(ctx, `SELECT `+col+` IS NOT NULL FROM accounts WHERE id = $1`, id).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrAccountNotFound
	}
	if err != nil {
		return false, fmt.Errorf("repo: agreement accepted: %w", err)
	}
	return ok, nil
}

// ErrNoDB signals the repo has no database configured (only happens in unit
// tests that stub auth with a nil pool). Callers treat it as "cannot verify" and
// skip the check; production always has a real pool.
var ErrNoDB = errors.New("auth: no database configured")

// AccountStatus returns just the account_status ('active'|'suspended'|'deleted')
// for a single account by primary key. Cheap enough to call on every
// authenticated request so revocation (delete/suspend) takes effect immediately
// rather than lingering until the token expires.
func (r *Repo) AccountStatus(ctx context.Context, id uuid.UUID) (string, error) {
	if r.pool == nil {
		return "", ErrNoDB
	}
	var status string
	err := r.pool.QueryRow(ctx, `SELECT status::text FROM accounts WHERE id = $1`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAccountNotFound
	}
	if err != nil {
		return "", fmt.Errorf("repo: account status: %w", err)
	}
	return status, nil
}
