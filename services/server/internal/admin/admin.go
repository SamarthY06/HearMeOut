// Package admin is the secure operator plane for monitoring and safety. It
// exposes a separate-auth (bcrypt + admin JWT) API used only by the admin web
// dashboard - never the mobile app. All data is pseudonymous: operators see
// aliases and account UUIDs, never phone numbers or real names. Every read of
// conversation content and every action is recorded in admin_audit.
package admin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/chatlog"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
	"github.com/hearmeout/hearmeout/services/server/internal/transcript"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// Login errors. ErrInvalidCredentials is intentionally generic to avoid user
// enumeration; the others let the UI guide the operator.
var (
	ErrInvalidCredentials = errors.New("admin: invalid credentials")
	ErrLocked             = errors.New("admin: account temporarily locked")
	ErrMFARequired        = errors.New("admin: mfa code required")
	ErrInvalidMFA         = errors.New("admin: invalid mfa code")
)

// Brute-force lockout policy.
const (
	maxFailedAttempts = 5
	lockoutDuration   = 15 * time.Minute
)

// Availability reports currently-available listener ids (Redis pool).
type Availability interface {
	AvailableIDs(ctx context.Context, now int64) (map[string]bool, error)
}

// SelfieStore mints short-lived URLs the operator browser can use to view a
// pending selfie (implemented by platform/objectstore). May be nil.
type SelfieStore interface {
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// OnlineUser is a currently-available listener shown on the live board.
type OnlineUser struct {
	ID     string  `json:"id"`
	Alias  string  `json:"alias"`
	Gender *string `json:"gender,omitempty"`
}

// SessionRow summarizes a session for the admin list.
type SessionRow struct {
	ID            string     `json:"id"`
	SeekerID      string     `json:"seeker_id"`
	ListenerID    string     `json:"listener_id"`
	SeekerAlias   string     `json:"seeker_alias"`
	ListenerAlias string     `json:"listener_alias"`
	Mode          string     `json:"mode"`
	Status        string     `json:"status"`
	Intent        *string    `json:"intent,omitempty"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	DurationSec   *int       `json:"duration_sec,omitempty"`
	FlagCount     int        `json:"flag_count"`
}

// Flag is a moderation finding for the review queue.
type Flag struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"session_id"`
	MessageID   *string   `json:"message_id,omitempty"`
	SenderAlias *string   `json:"sender_alias,omitempty"`
	Source      string    `json:"source"`
	Category    string    `json:"category"`
	Severity    int       `json:"severity"`
	Rule        string    `json:"rule"`
	Snippet     string    `json:"snippet"`
	Resolved    bool      `json:"resolved"`
	CreatedAt   time.Time `json:"created_at"`
}

// Report is a user-submitted safety report for the moderation queue.
type Report struct {
	ID            string    `json:"id"`
	SessionID     string    `json:"session_id"`
	ReporterAlias *string   `json:"reporter_alias,omitempty"`
	ReportedID    *string   `json:"reported_id,omitempty"`
	ReportedAlias *string   `json:"reported_alias,omitempty"`
	Reason        string    `json:"reason"`
	Details       string    `json:"details"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

// Reports returns the user-report queue (open-first when openOnly).
// PaymentRow is a wallet top-up (money-in) for the admin Payments view. Alias is
// the payer's pseudonym; the Razorpay ids let an operator cross-check the
// gateway dashboard.
type PaymentRow struct {
	ID                string    `json:"id"`
	AccountID         string    `json:"account_id"`
	Alias             string    `json:"alias"`
	AmountPaise       int64     `json:"amount_paise"`
	Status            string    `json:"status"` // created | paid | failed
	RazorpayOrderID   string    `json:"razorpay_order_id"`
	RazorpayPaymentID string    `json:"razorpay_payment_id"`
	CreatedAt         time.Time `json:"created_at"`
}

// RecentPayments lists the most recent wallet top-ups (paid first-class, but
// created/failed are shown too so an operator can see attempts). Newest first.
func (r *Repo) RecentPayments(ctx context.Context, limit int) ([]PaymentRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx,
		`SELECT pi.id, pi.account_id, COALESCE(pr.alias,''), pi.amount_paise, pi.status,
		        COALESCE(pi.razorpay_order_id,''), COALESCE(pi.razorpay_payment_id,''), pi.created_at
		   FROM payment_intents pi
		   LEFT JOIN profiles pr ON pr.account_id = pi.account_id
		  ORDER BY pi.created_at DESC
		  LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("admin: payments: %w", err)
	}
	defer rows.Close()
	var out []PaymentRow
	for rows.Next() {
		var p PaymentRow
		if err := rows.Scan(&p.ID, &p.AccountID, &p.Alias, &p.AmountPaise, &p.Status,
			&p.RazorpayOrderID, &p.RazorpayPaymentID, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) Reports(ctx context.Context, openOnly bool, limit int) ([]Report, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx,
		`SELECT rp.id, rp.session_id, pr.alias, rp.reported_id, pd.alias,
		        rp.reason, COALESCE(rp.details,''), rp.status, rp.created_at
		   FROM reports rp
		   LEFT JOIN profiles pr ON pr.account_id = rp.reporter_id
		   LEFT JOIN profiles pd ON pd.account_id = rp.reported_id
		  WHERE ($1 = false OR rp.status = 'open')
		  ORDER BY rp.created_at DESC
		  LIMIT $2`, openOnly, limit)
	if err != nil {
		return nil, fmt.Errorf("admin: reports: %w", err)
	}
	defer rows.Close()
	var out []Report
	for rows.Next() {
		var rp Report
		if err := rows.Scan(&rp.ID, &rp.SessionID, &rp.ReporterAlias, &rp.ReportedID,
			&rp.ReportedAlias, &rp.Reason, &rp.Details, &rp.Status, &rp.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rp)
	}
	return out, rows.Err()
}

// ResolveReport sets a report's status (reviewing|resolved) + resolution note.
func (r *Repo) ResolveReport(ctx context.Context, id, status, resolution string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE reports SET status=$2, resolution=$3 WHERE id=$1`, id, status, resolution)
	return err
}

// SessionDetail is a full conversation view for auditing (chat + transcript +
// the AI safety verdict timeline).
type SessionDetail struct {
	Session     SessionRow             `json:"session"`
	Messages    []chatlog.Message      `json:"messages"`
	Transcripts []transcript.Segment   `json:"transcripts"`
	Flags       []Flag                 `json:"flags"`
	Verdicts    []safety.VerdictRecord `json:"verdicts"`
}

// Repo holds admin queries.
type Repo struct {
	pool       *pgxpool.Pool
	chat       *chatlog.Repo
	transcript *transcript.Repo
	verdicts   *safety.Repo
	avail      Availability
	selfies    SelfieStore
}

// NewRepo builds the admin repo. selfies may be nil (no object storage).
func NewRepo(pool *pgxpool.Pool, chat *chatlog.Repo, tr *transcript.Repo, verdicts *safety.Repo, avail Availability, selfies SelfieStore) *Repo {
	return &Repo{pool: pool, chat: chat, transcript: tr, verdicts: verdicts, avail: avail, selfies: selfies}
}

// EnsureAdmin upserts a bootstrap admin (idempotent) from configured creds.
func (r *Repo) EnsureAdmin(ctx context.Context, username, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("admin: hash: %w", err)
	}
	_, err = r.pool.Exec(ctx,
		`INSERT INTO admins (username, password_hash) VALUES ($1,$2)
		 ON CONFLICT (lower(username)) DO UPDATE SET password_hash = EXCLUDED.password_hash`,
		username, string(hash))
	if err != nil {
		return fmt.Errorf("admin: ensure: %w", err)
	}
	return nil
}

// Authenticate verifies credentials (and TOTP, when enabled) and returns the
// admin id. It enforces a brute-force lockout and requires the second factor
// once an admin has enrolled in MFA.
func (r *Repo) Authenticate(ctx context.Context, username, password, otp string) (uuid.UUID, error) {
	var id uuid.UUID
	var hash string
	var totpEnabled bool
	var totpSecret *string
	var failed int
	var lockedUntil *time.Time
	err := r.pool.QueryRow(ctx,
		`SELECT id, password_hash, totp_enabled, totp_secret, failed_attempts, locked_until
		   FROM admins WHERE lower(username)=lower($1)`, username).
		Scan(&id, &hash, &totpEnabled, &totpSecret, &failed, &lockedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrInvalidCredentials
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("admin: auth lookup: %w", err)
	}
	if lockedUntil != nil && lockedUntil.After(time.Now()) {
		return uuid.Nil, ErrLocked
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		r.recordFailure(ctx, id, failed)
		return uuid.Nil, ErrInvalidCredentials
	}
	if totpEnabled {
		if otp == "" {
			return uuid.Nil, ErrMFARequired
		}
		if totpSecret == nil || !verifyTOTP(*totpSecret, otp) {
			r.recordFailure(ctx, id, failed)
			return uuid.Nil, ErrInvalidMFA
		}
	}
	// Success: clear the failure counter.
	_, _ = r.pool.Exec(ctx, `UPDATE admins SET failed_attempts=0, locked_until=NULL WHERE id=$1`, id)
	return id, nil
}

// recordFailure increments the failure counter and locks the account after the
// threshold (resetting the counter so the next window starts clean).
func (r *Repo) recordFailure(ctx context.Context, id uuid.UUID, current int) {
	if current+1 >= maxFailedAttempts {
		_, _ = r.pool.Exec(ctx,
			`UPDATE admins SET failed_attempts=0, locked_until=$2 WHERE id=$1`, id, time.Now().Add(lockoutDuration))
		return
	}
	_, _ = r.pool.Exec(ctx, `UPDATE admins SET failed_attempts=failed_attempts+1 WHERE id=$1`, id)
}

// AdminForGoogle resolves the admin row a Google operator login maps onto.
// Google sign-in is gated by the ADMIN_EMAILS allowlist, not the admins table,
// so every allow-listed operator shares one admin identity (full operator
// permissions) and every action is still attributed to a real admin row for the
// audit foreign key. It prefers the configured bootstrap username and falls back
// to the oldest admin row so a session can be issued even if the name differs.
func (r *Repo) AdminForGoogle(ctx context.Context, username string) (uuid.UUID, string, error) {
	var id uuid.UUID
	var uname string
	if username != "" {
		err := r.pool.QueryRow(ctx,
			`SELECT id, username FROM admins WHERE lower(username)=lower($1)`, username).Scan(&id, &uname)
		if err == nil {
			return id, uname, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, "", fmt.Errorf("admin: google admin lookup: %w", err)
		}
	}
	err := r.pool.QueryRow(ctx,
		`SELECT id, username FROM admins ORDER BY created_at ASC LIMIT 1`).Scan(&id, &uname)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", fmt.Errorf("admin: no admin row to attach google session: %w", err)
	}
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("admin: google admin fallback: %w", err)
	}
	return id, uname, nil
}

// MFAStatus reports whether the admin has TOTP enabled.
func (r *Repo) MFAStatus(ctx context.Context, adminID uuid.UUID) (bool, error) {
	var enabled bool
	if err := r.pool.QueryRow(ctx, `SELECT totp_enabled FROM admins WHERE id=$1`, adminID).Scan(&enabled); err != nil {
		return false, fmt.Errorf("admin: mfa status: %w", err)
	}
	return enabled, nil
}

// BeginMFAEnrollment generates a new TOTP secret, stores it (still disabled),
// and returns the secret + provisioning URI for the authenticator app.
func (r *Repo) BeginMFAEnrollment(ctx context.Context, adminID uuid.UUID, username string) (secret, uri string, err error) {
	secret, err = newTOTPSecret()
	if err != nil {
		return "", "", err
	}
	if _, err = r.pool.Exec(ctx,
		`UPDATE admins SET totp_secret=$2, totp_enabled=false WHERE id=$1`, adminID, secret); err != nil {
		return "", "", fmt.Errorf("admin: begin mfa: %w", err)
	}
	return secret, otpauthURI(secret, username), nil
}

// ConfirmMFA verifies a code against the pending secret and enables MFA.
func (r *Repo) ConfirmMFA(ctx context.Context, adminID uuid.UUID, code string) error {
	var secret *string
	if err := r.pool.QueryRow(ctx, `SELECT totp_secret FROM admins WHERE id=$1`, adminID).Scan(&secret); err != nil {
		return fmt.Errorf("admin: confirm mfa lookup: %w", err)
	}
	if secret == nil || !verifyTOTP(*secret, code) {
		return ErrInvalidMFA
	}
	if _, err := r.pool.Exec(ctx, `UPDATE admins SET totp_enabled=true WHERE id=$1`, adminID); err != nil {
		return fmt.Errorf("admin: confirm mfa: %w", err)
	}
	return nil
}

// DisableMFA turns off two-factor for an admin (requires being authed already).
func (r *Repo) DisableMFA(ctx context.Context, adminID uuid.UUID) error {
	if _, err := r.pool.Exec(ctx,
		`UPDATE admins SET totp_enabled=false, totp_secret=NULL WHERE id=$1`, adminID); err != nil {
		return fmt.Errorf("admin: disable mfa: %w", err)
	}
	return nil
}

// Online returns currently-available listeners (pseudonymous).
func (r *Repo) Online(ctx context.Context) ([]OnlineUser, error) {
	if r.avail == nil {
		return []OnlineUser{}, nil
	}
	ids, err := r.avail.AvailableIDs(ctx, time.Now().Unix())
	if err != nil {
		return nil, fmt.Errorf("admin: online ids: %w", err)
	}
	if len(ids) == 0 {
		return []OnlineUser{}, nil
	}
	list := make([]uuid.UUID, 0, len(ids))
	for s := range ids {
		if u, perr := uuid.Parse(s); perr == nil {
			list = append(list, u)
		}
	}
	rows, err := r.pool.Query(ctx,
		`SELECT account_id, alias, gender FROM profiles WHERE account_id = ANY($1)`, list)
	if err != nil {
		return nil, fmt.Errorf("admin: online: %w", err)
	}
	defer rows.Close()
	out := []OnlineUser{}
	for rows.Next() {
		var u OnlineUser
		var id uuid.UUID
		if err := rows.Scan(&id, &u.Alias, &u.Gender); err != nil {
			return nil, fmt.Errorf("admin: online scan: %w", err)
		}
		u.ID = id.String()
		out = append(out, u)
	}
	return out, rows.Err()
}

// Sessions lists sessions (optionally only active) newest first, with flag counts.
func (r *Repo) Sessions(ctx context.Context, activeOnly bool, limit int) ([]SessionRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx,
		`SELECT s.id, s.seeker_id, s.listener_id,
		        COALESCE(sp.alias,''), COALESCE(lp.alias,''),
		        s.mode, s.status, s.intent, s.started_at, s.ended_at, s.duration_sec,
		        (SELECT count(*) FROM moderation_flags f WHERE f.session_id = s.id)
		   FROM sessions s
		   LEFT JOIN profiles sp ON sp.account_id = s.seeker_id
		   LEFT JOIN profiles lp ON lp.account_id = s.listener_id
		  WHERE ($1 = false OR s.status = 'active')
		  ORDER BY s.started_at DESC
		  LIMIT $2`, activeOnly, limit)
	if err != nil {
		return nil, fmt.Errorf("admin: sessions: %w", err)
	}
	defer rows.Close()
	return scanSessionRows(rows)
}

func scanSessionRows(rows pgx.Rows) ([]SessionRow, error) {
	out := []SessionRow{}
	for rows.Next() {
		var s SessionRow
		var seeker, listener uuid.UUID
		var id uuid.UUID
		if err := rows.Scan(&id, &seeker, &listener, &s.SeekerAlias, &s.ListenerAlias,
			&s.Mode, &s.Status, &s.Intent, &s.StartedAt, &s.EndedAt, &s.DurationSec, &s.FlagCount); err != nil {
			return nil, fmt.Errorf("admin: scan session: %w", err)
		}
		s.ID = id.String()
		s.SeekerID = seeker.String()
		s.ListenerID = listener.String()
		out = append(out, s)
	}
	return out, rows.Err()
}

// SessionDetail returns a session with its full message log and flags.
func (r *Repo) SessionDetail(ctx context.Context, sessionID uuid.UUID) (SessionDetail, error) {
	var d SessionDetail
	var seeker, listener, id uuid.UUID
	err := r.pool.QueryRow(ctx,
		`SELECT s.id, s.seeker_id, s.listener_id,
		        COALESCE(sp.alias,''), COALESCE(lp.alias,''),
		        s.mode, s.status, s.intent, s.started_at, s.ended_at, s.duration_sec,
		        (SELECT count(*) FROM moderation_flags f WHERE f.session_id = s.id)
		   FROM sessions s
		   LEFT JOIN profiles sp ON sp.account_id = s.seeker_id
		   LEFT JOIN profiles lp ON lp.account_id = s.listener_id
		  WHERE s.id=$1`, sessionID).
		Scan(&id, &seeker, &listener, &d.Session.SeekerAlias, &d.Session.ListenerAlias,
			&d.Session.Mode, &d.Session.Status, &d.Session.Intent, &d.Session.StartedAt,
			&d.Session.EndedAt, &d.Session.DurationSec, &d.Session.FlagCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return SessionDetail{}, pgx.ErrNoRows
	}
	if err != nil {
		return SessionDetail{}, fmt.Errorf("admin: session detail: %w", err)
	}
	d.Session.ID = id.String()
	d.Session.SeekerID = seeker.String()
	d.Session.ListenerID = listener.String()

	msgs, err := r.chat.List(ctx, sessionID, 1000)
	if err != nil {
		return SessionDetail{}, err
	}
	d.Messages = msgs

	if r.transcript != nil {
		segs, terr := r.transcript.List(ctx, sessionID, 2000)
		if terr != nil {
			return SessionDetail{}, terr
		}
		d.Transcripts = segs
	}

	flags, err := r.flagsForSession(ctx, sessionID)
	if err != nil {
		return SessionDetail{}, err
	}
	d.Flags = flags

	if r.verdicts != nil {
		verdicts, verr := r.verdicts.List(ctx, sessionID, 500)
		if verr != nil {
			return SessionDetail{}, verr
		}
		d.Verdicts = verdicts
	}
	return d, nil
}

func (r *Repo) flagsForSession(ctx context.Context, sessionID uuid.UUID) ([]Flag, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT f.id, f.session_id, f.message_id, p.alias, f.source, f.category,
		        f.severity, f.rule, COALESCE(f.snippet,''), f.resolved, f.created_at
		   FROM moderation_flags f
		   LEFT JOIN accounts a ON a.id = f.account_id
		   LEFT JOIN profiles p ON p.account_id = f.account_id
		  WHERE f.session_id=$1
		  ORDER BY f.created_at DESC`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("admin: flags for session: %w", err)
	}
	defer rows.Close()
	return scanFlags(rows)
}

// Flags lists moderation flags (optionally only unresolved), newest first.
func (r *Repo) Flags(ctx context.Context, openOnly bool, limit int) ([]Flag, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx,
		`SELECT f.id, f.session_id, f.message_id, p.alias, f.source, f.category,
		        f.severity, f.rule, COALESCE(f.snippet,''), f.resolved, f.created_at
		   FROM moderation_flags f
		   LEFT JOIN profiles p ON p.account_id = f.account_id
		  WHERE ($1 = false OR f.resolved = false)
		  ORDER BY f.created_at DESC
		  LIMIT $2`, openOnly, limit)
	if err != nil {
		return nil, fmt.Errorf("admin: flags: %w", err)
	}
	defer rows.Close()
	return scanFlags(rows)
}

func scanFlags(rows pgx.Rows) ([]Flag, error) {
	out := []Flag{}
	for rows.Next() {
		var f Flag
		var id, sid uuid.UUID
		var mid *uuid.UUID
		if err := rows.Scan(&id, &sid, &mid, &f.SenderAlias, &f.Source, &f.Category,
			&f.Severity, &f.Rule, &f.Snippet, &f.Resolved, &f.CreatedAt); err != nil {
			return nil, fmt.Errorf("admin: scan flag: %w", err)
		}
		f.ID = id.String()
		f.SessionID = sid.String()
		if mid != nil {
			s := mid.String()
			f.MessageID = &s
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ResolveFlag marks a flag resolved.
func (r *Repo) ResolveFlag(ctx context.Context, flagID uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE moderation_flags SET resolved=true WHERE id=$1`, flagID)
	if err != nil {
		return fmt.Errorf("admin: resolve flag: %w", err)
	}
	return nil
}

// VerifyListener approves an account's identity (verified). Kept for the
// existing admin route; verification is now account-level.
func (r *Repo) VerifyListener(ctx context.Context, accountID uuid.UUID) error {
	return r.setVerification(ctx, accountID, "verified")
}

// RejectListener rejects an account's identity (hidden from discovery).
func (r *Repo) RejectListener(ctx context.Context, accountID uuid.UUID) error {
	return r.setVerification(ctx, accountID, "rejected")
}

// setVerification stamps an operator decision: it sets the account-level status
// (the discovery gate), closes the pending submission, and mirrors the decision
// onto the listener row when one exists.
func (r *Repo) setVerification(ctx context.Context, accountID uuid.UUID, decision string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("admin: verify begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	ct, err := tx.Exec(ctx,
		`UPDATE accounts SET verification_status=$2::verification_status, updated_at=now() WHERE id=$1`,
		accountID, decision)
	if err != nil {
		return fmt.Errorf("admin: verify account: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("admin: verify account: %w", pgx.ErrNoRows)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE verifications SET decision=$2::verification_status, decided_at=now()
		  WHERE account_id=$1 AND decision IS NULL`, accountID, decision); err != nil {
		return fmt.Errorf("admin: verify submission: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE listeners SET verification_status=$2::verification_status, updated_at=now() WHERE account_id=$1`,
		accountID, decision); err != nil {
		return fmt.Errorf("admin: verify listener row: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("admin: verify commit: %w", err)
	}
	return nil
}

// SuspendAccount sets an account's status to suspended.
func (r *Repo) SuspendAccount(ctx context.Context, accountID uuid.UUID) error {
	ct, err := r.pool.Exec(ctx, `UPDATE accounts SET status='suspended', updated_at=now() WHERE id=$1`, accountID)
	if err != nil {
		return fmt.Errorf("admin: suspend: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("admin: suspend: %w", pgx.ErrNoRows)
	}
	return nil
}

// UnsuspendAccount restores a suspended account to active.
func (r *Repo) UnsuspendAccount(ctx context.Context, accountID uuid.UUID) error {
	ct, err := r.pool.Exec(ctx, `UPDATE accounts SET status='active', updated_at=now() WHERE id=$1`, accountID)
	if err != nil {
		return fmt.Errorf("admin: unsuspend: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("admin: unsuspend: %w", pgx.ErrNoRows)
	}
	return nil
}

// VerificationRow is an account awaiting identity (selfie) review. It carries the
// FULL submitted info the operator needs to decide: alias, gender, phone, email,
// languages, topics, about, bio, social handle, plus the pre-signed selfie/video.
type VerificationRow struct {
	AccountID  string    `json:"account_id"`
	Alias      string    `json:"alias"`
	Gender     *string   `json:"gender,omitempty"`
	About      *string   `json:"about,omitempty"`
	Bio        *string   `json:"bio,omitempty"`
	Phone      *string   `json:"phone,omitempty"`
	Email      *string   `json:"email,omitempty"`
	Languages  []string  `json:"languages"`
	Topics     []string  `json:"topics"`
	IsListener bool      `json:"is_listener"`
	Status     string    `json:"status"`
	SelfieURL  string    `json:"selfie_url,omitempty"`
	DocType    string    `json:"doc_type,omitempty"`      // selfie | video_selfie
	Social     *string   `json:"social_handle,omitempty"` // listener genuineness signal
	CreatedAt  time.Time `json:"created_at"`
}

// PendingVerifications lists accounts whose identity selfie is pending review,
// attaching a short-lived pre-signed URL the operator browser can load.
func (r *Repo) PendingVerifications(ctx context.Context, limit int) ([]VerificationRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT ON (v.account_id)
		        v.account_id, COALESCE(p.alias,''), p.gender, p.about, l.bio,
		        a.phone_e164, a.email, COALESCE(p.languages, '{}'), COALESCE(p.topics, '{}'),
		        (l.account_id IS NOT NULL) AS is_listener, v.doc_ref, v.doc_type, v.social_handle, v.created_at
		   FROM verifications v
		   JOIN accounts a  ON a.id = v.account_id AND a.verification_status = 'pending'
		   LEFT JOIN profiles  p ON p.account_id = v.account_id
		   LEFT JOIN listeners l ON l.account_id = v.account_id
		  WHERE v.decision IS NULL
		  ORDER BY v.account_id, v.created_at DESC
		  LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("admin: pending verifications: %w", err)
	}
	defer rows.Close()
	type pending struct {
		row    VerificationRow
		docRef string
	}
	var pendings []pending
	for rows.Next() {
		var v VerificationRow
		var id uuid.UUID
		var docRef string
		if err := rows.Scan(&id, &v.Alias, &v.Gender, &v.About, &v.Bio,
			&v.Phone, &v.Email, &v.Languages, &v.Topics,
			&v.IsListener, &docRef, &v.DocType, &v.Social, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("admin: scan verification: %w", err)
		}
		if v.Languages == nil {
			v.Languages = []string{}
		}
		if v.Topics == nil {
			v.Topics = []string{}
		}
		v.AccountID = id.String()
		v.Status = "pending"
		pendings = append(pendings, pending{row: v, docRef: docRef})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]VerificationRow, 0, len(pendings))
	for _, p := range pendings {
		if r.selfies != nil && p.docRef != "" {
			if url, uerr := r.selfies.PresignGet(ctx, p.docRef, 5*time.Minute); uerr == nil {
				p.row.SelfieURL = url
			}
		}
		out = append(out, p.row)
	}
	return out, nil
}

// Stats are the dashboard summary counts.
type Stats struct {
	ActiveSessions       int `json:"active_sessions"`
	OpenFlags            int `json:"open_flags"`
	PendingVerifications int `json:"pending_verifications"`
	OnlineListeners      int `json:"online_listeners"`
}

// Stats returns dashboard counts.
func (r *Repo) Stats(ctx context.Context) (Stats, error) {
	var s Stats
	err := r.pool.QueryRow(ctx,
		`SELECT
		   (SELECT count(*) FROM sessions WHERE status='active'),
		   (SELECT count(*) FROM moderation_flags WHERE resolved=false),
		   (SELECT count(*) FROM accounts WHERE verification_status='pending')`).
		Scan(&s.ActiveSessions, &s.OpenFlags, &s.PendingVerifications)
	if err != nil {
		return Stats{}, fmt.Errorf("admin: stats: %w", err)
	}
	if r.avail != nil {
		if ids, aerr := r.avail.AvailableIDs(ctx, time.Now().Unix()); aerr == nil {
			s.OnlineListeners = len(ids)
		}
	}
	return s, nil
}

// AuditRow is one entry in the operator audit trail.
type AuditRow struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	IP        string    `json:"ip"`
	CreatedAt time.Time `json:"created_at"`
}

// AuditLog returns recent admin actions, newest first.
func (r *Repo) AuditLog(ctx context.Context, limit int) ([]AuditRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := r.pool.Query(ctx,
		`SELECT a.id, COALESCE(ad.username,'?'), a.action, COALESCE(a.target,''), COALESCE(a.ip,''), a.created_at
		   FROM admin_audit a
		   LEFT JOIN admins ad ON ad.id = a.admin_id
		  ORDER BY a.created_at DESC
		  LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("admin: audit log: %w", err)
	}
	defer rows.Close()
	out := []AuditRow{}
	for rows.Next() {
		var a AuditRow
		var id uuid.UUID
		if err := rows.Scan(&id, &a.Username, &a.Action, &a.Target, &a.IP, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("admin: scan audit: %w", err)
		}
		a.ID = id.String()
		out = append(out, a)
	}
	return out, rows.Err()
}

// Audit records an admin action with the request IP (no PII in target).
func (r *Repo) Audit(ctx context.Context, adminID uuid.UUID, action, target, ip string) {
	_, _ = r.pool.Exec(ctx,
		`INSERT INTO admin_audit (admin_id, action, target, ip) VALUES ($1,$2,$3,$4)`, adminID, action, target, ip)
}
