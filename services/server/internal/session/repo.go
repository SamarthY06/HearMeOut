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
	EngagedAt   *time.Time `json:"engaged_at,omitempty"`
	// CallGrant is not persisted on the row; Get() sets it from the standing
	// call-grant flag so the seeker's UI can hydrate its Call button on load
	// (a nil pointer omits it from every other serialization).
	CallGrant *bool `json:"call_grant,omitempty"`
}

// Connection is a past conversation the account can reopen ("Your People"). It
// covers BOTH roles: threads where the account was the seeker (peer = the
// listener, AsListener false) and threads where the account was the listener
// (peer = the seeker, AsListener true). The ListenerID/ListenerAlias fields
// always hold the PEER (the other party), regardless of which side the account
// was on, so the mobile can treat them uniformly.
// SessionID is the id of the pair's most recent still-open (active) thread, so
// the client reopens THAT persistent thread instead of re-running the matcher;
// it is "" when no open thread exists (the client then falls back to a request).
type Connection struct {
	ListenerID    uuid.UUID `json:"listener_id"`
	ListenerAlias string    `json:"listener_alias"`
	LastSeen      time.Time `json:"last_seen"`
	SessionCount  int       `json:"session_count"`
	SessionID     string    `json:"session_id"`
	// AsListener is false for rows where the account was the seeker (peer is the
	// listener) and true for rows where the account was the listener (peer is the
	// seeker). Lets the client label the thread and pick the reopen path.
	AsListener bool `json:"as_listener"`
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
		`SELECT id, seeker_id, listener_id, mode, status, intent, started_at, ended_at, duration_sec, engaged_at
		   FROM sessions WHERE id=$1`, id).
		Scan(&s.ID, &s.SeekerID, &s.ListenerID, &s.Mode, &s.Status, &s.Intent, &s.StartedAt, &s.EndedAt, &s.DurationSec, &s.EngagedAt)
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
func (r *Repo) End(ctx context.Context, id uuid.UUID) (Session, bool, error) {
	var s Session
	err := r.pool.QueryRow(ctx,
		`UPDATE sessions
		    SET status='ended', ended_at=now(),
		        duration_sec=EXTRACT(EPOCH FROM (now()-started_at))::int
		  WHERE id=$1 AND status='active'
		  RETURNING id, seeker_id, listener_id, mode, status, intent, started_at, ended_at, duration_sec, engaged_at`, id).
		Scan(&s.ID, &s.SeekerID, &s.ListenerID, &s.Mode, &s.Status, &s.Intent, &s.StartedAt, &s.EndedAt, &s.DurationSec, &s.EngagedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		// Either not found or already ended by a concurrent caller; fall back to a
		// plain read. flipped=false tells the caller it did NOT perform the
		// transition, so it must skip one-shot side effects (reliability counters).
		got, gerr := r.Get(ctx, id)
		return got, false, gerr
	}
	if err != nil {
		return Session{}, false, fmt.Errorf("repo: end session: %w", err)
	}
	return s, true, nil
}

// Abort deletes a session that was created but never handed to either party
// (an Accept that failed to fund or record its call). Nothing references the row
// yet, so removing it leaves no phantom thread in either participant's history.
func (r *Repo) Abort(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE id=$1 AND status='active'`, id)
	return err
}

// GhostCandidates returns active sessions the listener never engaged in and that
// started before cutoff — i.e. accept-then-ghost sessions ripe for auto-cleanup.
// A CHAT the listener has actually opened (listener_seen_at set) is NOT a ghost:
// they showed up and may still be composing their first reply, so we leave it be
// (chat is free, nothing is stranded). CALL sessions are unaffected by presence:
// a listener who accepts a call must truly connect (engaged_at) within the window
// or the seeker's held fee is released here, exactly as before.
func (r *Repo) GhostCandidates(ctx context.Context, cutoff time.Time) ([]Session, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, seeker_id, listener_id, mode, status, intent, started_at, ended_at, duration_sec, engaged_at
		   FROM sessions
		  WHERE status='active' AND engaged_at IS NULL AND started_at < $1
		    AND NOT (mode='chat' AND listener_seen_at IS NOT NULL)
		  LIMIT 100`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("repo: ghost candidates: %w", err)
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.SeekerID, &s.ListenerID, &s.Mode, &s.Status, &s.Intent,
			&s.StartedAt, &s.EndedAt, &s.DurationSec, &s.EngagedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// MarkEngaged stamps engaged_at the first time the LISTENER participates (the
// listener_id guard means a seeker's own activity never counts). Idempotent.
// Returns true if this call was the one that flipped it.
func (r *Repo) MarkEngaged(ctx context.Context, sessionID, listenerID uuid.UUID) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE sessions SET engaged_at = now()
		  WHERE id=$1 AND listener_id=$2 AND engaged_at IS NULL`, sessionID, listenerID)
	if err != nil {
		return false, fmt.Errorf("repo: mark engaged: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// MarkListenerSeen stamps listener_seen_at the first time the LISTENER opens the
// session (their client fetches it after accepting). This is presence only, NOT
// engagement: it never affects settlement (see engaged_at). The ghost sweeper
// reads it to avoid tearing down a chat while a present listener is still typing
// their first reply. Idempotent; the listener_id guard means a seeker GET never
// counts as the listener being present.
func (r *Repo) MarkListenerSeen(ctx context.Context, sessionID, listenerID uuid.UUID) {
	_, _ = r.pool.Exec(ctx,
		`UPDATE sessions SET listener_seen_at = now()
		  WHERE id=$1 AND listener_id=$2 AND listener_seen_at IS NULL`, sessionID, listenerID)
}

// IncrementGhostCount records that a listener accepted but failed to engage.
func (r *Repo) IncrementGhostCount(ctx context.Context, listenerID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE listeners SET ghost_count = ghost_count + 1, updated_at = now()
		  WHERE account_id = $1`, listenerID)
	if err != nil {
		return fmt.Errorf("repo: increment ghost count: %w", err)
	}
	return nil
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

// SetOnline writes a listener's durable presence flag (the sticky-presence source
// of truth). Going online stamps online_since only on the false->true transition
// (COALESCE keeps the original stamp across intra-session pool churn); going
// offline clears it. A no-op for accounts without a listeners row.
func (r *Repo) SetOnline(ctx context.Context, listenerID uuid.UUID, online bool) error {
	var err error
	if online {
		_, err = r.pool.Exec(ctx,
			`UPDATE listeners
			    SET is_online = true, online_since = COALESCE(online_since, now()), updated_at = now()
			  WHERE account_id = $1`, listenerID)
	} else {
		_, err = r.pool.Exec(ctx,
			`UPDATE listeners
			    SET is_online = false, online_since = NULL, updated_at = now()
			  WHERE account_id = $1`, listenerID)
	}
	if err != nil {
		return fmt.Errorf("repo: set online: %w", err)
	}
	return nil
}

// OnlineStatus reports a listener's durable online flag and when they went online
// (nil when offline or no listeners row).
func (r *Repo) OnlineStatus(ctx context.Context, listenerID uuid.UUID) (bool, *time.Time, error) {
	var online bool
	var since *time.Time
	err := r.pool.QueryRow(ctx,
		`SELECT is_online, online_since FROM listeners WHERE account_id = $1`, listenerID).
		Scan(&online, &since)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, fmt.Errorf("repo: online status: %w", err)
	}
	return online, since, nil
}

// OnlineListenerIDs returns every listener whose durable flag is online, used to
// rebuild the Redis pool on startup after a flush/restart.
func (r *Repo) OnlineListenerIDs(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx, `SELECT account_id FROM listeners WHERE is_online = true`)
	if err != nil {
		return nil, fmt.Errorf("repo: online listeners: %w", err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ActiveChatCount returns how many active CHAT threads a listener currently
// holds. It backs the derived pool-membership rule: a listener stays matchable
// until they reach the concurrent-chat cap. Call sessions are excluded (a
// listener is on at most one call, tracked separately by the listener_call lock).
func (r *Repo) ActiveChatCount(ctx context.Context, listenerID uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM sessions
		  WHERE listener_id = $1 AND mode = 'chat' AND status = 'active'`, listenerID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("repo: active chat count: %w", err)
	}
	return n, nil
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

// aiListenerID is the seeded system account that stands in as the listener for
// AI-companion sessions (migration 0018).
var aiListenerID = uuid.MustParse("00000000-0000-0000-0000-0000000a1c0a")

// CreateAISession opens an ai-mode session for a seeker (the listener is the
// system AI account). No escrow/matcher — billing is metered separately.
//
// conversationID is the stable conversation identity that outlives a single
// room: pass uuid.Nil to mint a fresh conversation (a brand-new chat), or an
// existing conversation_id to RESUME it (the new room joins that conversation so
// its memory + saved transcript carry over). Returns the new session id and the
// conversation_id actually used.
func (r *Repo) CreateAISession(ctx context.Context, seekerID, conversationID uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	// The AI listener is seeded by migration 0018, but that row can be removed
	// out of band (test truncation, an accounts cascade) leaving nothing to
	// re-create it — which would fail the listener_id FK below with an opaque
	// 500. Self-heal the system account so an AI session never breaks on it.
	if err := r.ensureAIAccount(ctx); err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("repo: create ai session: %w", err)
	}
	var id, conv uuid.UUID
	var err error
	if conversationID == uuid.Nil {
		// Fresh conversation: let the column DEFAULT mint the id and read it back.
		err = r.pool.QueryRow(ctx,
			`INSERT INTO sessions (seeker_id, listener_id, mode, status)
			 VALUES ($1,$2,'ai','active') RETURNING id, conversation_id`,
			seekerID, aiListenerID).Scan(&id, &conv)
	} else {
		// Resume: the new room joins the given conversation.
		err = r.pool.QueryRow(ctx,
			`INSERT INTO sessions (seeker_id, listener_id, mode, status, conversation_id)
			 VALUES ($1,$2,'ai','active',$3) RETURNING id, conversation_id`,
			seekerID, aiListenerID, conversationID).Scan(&id, &conv)
	}
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("repo: create ai session: %w", err)
	}
	return id, conv, nil
}

// ConversationOwner returns the seeker that owns an AI conversation, so a resume
// can reject someone else's conversation_id. Returns uuid.Nil (no error) when no
// AI session carries that conversation_id, so the caller treats an unknown id the
// same as "not yours" without leaking existence.
func (r *Repo) ConversationOwner(ctx context.Context, conversationID uuid.UUID) (uuid.UUID, error) {
	var seeker uuid.UUID
	err := r.pool.QueryRow(ctx,
		`SELECT seeker_id FROM sessions
		  WHERE conversation_id=$1 AND mode='ai'
		  ORDER BY started_at DESC LIMIT 1`, conversationID).Scan(&seeker)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("session: conversation owner: %w", err)
	}
	return seeker, nil
}

// PauseAISession marks an active AI session ended with a resumable reason
// (the wallet hit zero mid-call). The stored conversation_id is returned so the
// client can top up and resume the same conversation. Idempotent: if the session
// is already ended it just returns the conversation_id.
func (r *Repo) PauseAISession(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, error) {
	var conv uuid.UUID
	err := r.pool.QueryRow(ctx,
		`UPDATE sessions
		    SET status='ended', ended_at=now(),
		        duration_sec=EXTRACT(EPOCH FROM (now()-started_at))::int,
		        ended_reason='paused_zero_balance'
		  WHERE id=$1 AND status='active' AND mode='ai'
		  RETURNING conversation_id`, sessionID).Scan(&conv)
	if errors.Is(err, pgx.ErrNoRows) {
		// Already ended (or not an AI session): fall back to reading the id.
		err = r.pool.QueryRow(ctx,
			`SELECT conversation_id FROM sessions WHERE id=$1 AND mode='ai'`, sessionID).Scan(&conv)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, ErrSessionNotFound
		}
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("repo: pause ai session: %w", err)
	}
	return conv, nil
}

// ensureAIAccount idempotently upserts the system AI listener account+profile
// (matches migration 0018). Safe to call on every AI session start.
func (r *Repo) ensureAIAccount(ctx context.Context) error {
	if _, err := r.pool.Exec(ctx,
		`INSERT INTO accounts (id, phone_hash, role, verification_status)
		 VALUES ($1, decode('00000000000000000000000000a1c0a0','hex'), 'listener', 'verified')
		 ON CONFLICT (id) DO NOTHING`, aiListenerID); err != nil {
		return err
	}
	if _, err := r.pool.Exec(ctx,
		`INSERT INTO profiles (account_id, alias, onboarded)
		 VALUES ($1, 'AI Companion', true)
		 ON CONFLICT (account_id) DO NOTHING`, aiListenerID); err != nil {
		return err
	}
	return nil
}

// EndAISession marks an AI session ended (simple lifecycle — no settlement,
// which the metered Charge already handled).
func (r *Repo) EndAISession(ctx context.Context, sessionID uuid.UUID) error {
	_, _, err := r.End(ctx, sessionID)
	return err
}

// AISessionOwner returns the seeker who owns an AI-mode session, so callers can
// enforce that only the owner may stop it. ErrSessionNotFound if there's no such
// AI session.
func (r *Repo) AISessionOwner(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, error) {
	var seeker uuid.UUID
	err := r.pool.QueryRow(ctx,
		`SELECT seeker_id FROM sessions WHERE id=$1 AND mode='ai'`, sessionID).Scan(&seeker)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrSessionNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("session: ai owner: %w", err)
	}
	return seeker, nil
}

// ActiveSessionIDs returns the ids of an account's live (status='active')
// human threads, on either side. Used to fan a participant's presence
// transitions (online/offline/busy) onto each thread's session channel. AI
// sessions are excluded (no human peer to inform).
func (r *Repo) ActiveSessionIDs(ctx context.Context, accountID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id FROM sessions
		  WHERE status='active' AND mode <> 'ai' AND (seeker_id=$1 OR listener_id=$1)`, accountID)
	if err != nil {
		return nil, fmt.Errorf("repo: active session ids: %w", err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Participants returns a session's seeker and listener ids.
func (r *Repo) Participants(ctx context.Context, sessionID uuid.UUID) (seeker, listener uuid.UUID, err error) {
	s, err := r.Get(ctx, sessionID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return s.SeekerID, s.ListenerID, nil
}

// RecordOutcome captures the per-session outcome signals (the moat data).
// Upserts one row per session; idempotent.
func (r *Repo) RecordOutcome(ctx context.Context, sessionID, seekerID, listenerID uuid.UUID, engaged bool, durationSec *int, mode string) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO outcomes (session_id, seeker_id, listener_id, engaged, duration_sec, mode)
		 VALUES ($1,$2,$3,$4,$5,$6)
		 ON CONFLICT (session_id) DO UPDATE
		   SET engaged=EXCLUDED.engaged, duration_sec=EXCLUDED.duration_sec`,
		sessionID, seekerID, listenerID, engaged, durationSec, mode)
	if err != nil {
		return fmt.Errorf("repo: record outcome: %w", err)
	}
	return nil
}

// MergeFeedbackOutcome folds a seeker's feedback (helped / would-reconnect /
// resolved) into the session's outcome row.
func (r *Repo) MergeFeedbackOutcome(ctx context.Context, sessionID uuid.UUID, helped, wouldReconnect, resolved bool) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE outcomes SET helped=$2, would_reconnect=$3, resolved=$4 WHERE session_id=$1`,
		sessionID, helped, wouldReconnect, resolved)
	return err
}

// IncrementOffered / IncrementAccepted track a listener's acceptance rate
// (reliability) — a no-op for accounts without a listeners row.
func (r *Repo) IncrementOffered(ctx context.Context, listenerID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE listeners SET offered_count = offered_count + 1, updated_at = now() WHERE account_id = $1`, listenerID)
	return err
}

// IncrementOfferedMany bumps offered_count for a whole offer wave in one
// statement (replaces one UPDATE per listener on the seek hot path).
func (r *Repo) IncrementOfferedMany(ctx context.Context, listenerIDs []uuid.UUID) error {
	if len(listenerIDs) == 0 {
		return nil
	}
	ids := make([]string, len(listenerIDs))
	for i, id := range listenerIDs {
		ids[i] = id.String()
	}
	_, err := r.pool.Exec(ctx,
		`UPDATE listeners SET offered_count = offered_count + 1, updated_at = now() WHERE account_id = ANY($1::uuid[])`, ids)
	return err
}

func (r *Repo) IncrementAccepted(ctx context.Context, listenerID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE listeners SET accepted_count = accepted_count + 1, updated_at = now() WHERE account_id = $1`, listenerID)
	return err
}

// AffinityListeners returns the set of listener ids a seeker would reconnect with
// (from past outcomes) — used to boost relationship continuity in ranking. It is
// capped to the affinityLimit most recently reconnect-rated distinct listeners so
// a long history can't bloat every seek; idx_outcomes_affinity_recent (0034)
// serves the lookup.
func (r *Repo) AffinityListeners(ctx context.Context, seekerID uuid.UUID) (map[uuid.UUID]bool, error) {
	const affinityLimit = 50
	rows, err := r.pool.Query(ctx,
		`SELECT listener_id FROM outcomes
		 WHERE seeker_id=$1 AND would_reconnect=true
		 GROUP BY listener_id
		 ORDER BY max(created_at) DESC, listener_id
		 LIMIT $2`, seekerID, affinityLimit)
	if err != nil {
		return nil, fmt.Errorf("repo: affinity: %w", err)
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

// Connections returns the account's reopenable conversations across BOTH roles,
// most recent first - the data behind the "Your People" reconnect map. It unions
// the threads where the account was the SEEKER (peer = the listener, as_listener
// false) with the threads where the account was the LISTENER (peer = the seeker,
// as_listener true), so a listener can reopen the seekers they've talked to just
// as a seeker reopens their listeners. The AI system account and never_match
// pairs are excluded on both sides; the peer's account id + alias populate the
// listener_id/listener_alias fields regardless of side.
func (r *Repo) Connections(ctx context.Context, accountID uuid.UUID, limit int) ([]Connection, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT peer_id, peer_alias, last_seen, session_count, open_session_id, as_listener
		   FROM (
		     -- As SEEKER: the peer is the listener.
		     SELECT s.listener_id AS peer_id, COALESCE(p.alias,'') AS peer_alias,
		            MAX(s.started_at) AS last_seen, COUNT(*) AS session_count,
		            (SELECT a.id FROM sessions a
		              WHERE a.seeker_id = $1 AND a.listener_id = s.listener_id
		                AND a.status = 'active' AND a.mode <> 'ai'
		              ORDER BY a.started_at DESC
		              LIMIT 1) AS open_session_id,
		            false AS as_listener
		       FROM sessions s
		       LEFT JOIN profiles p ON p.account_id = s.listener_id
		      WHERE s.seeker_id = $1 AND s.listener_id <> $3
		        AND NOT EXISTS (
		          SELECT 1 FROM never_match nm
		           WHERE nm.a_id = LEAST(s.seeker_id, s.listener_id)
		             AND nm.b_id = GREATEST(s.seeker_id, s.listener_id))
		      GROUP BY s.listener_id, p.alias

		     UNION ALL

		     -- As LISTENER: the peer is the seeker (never AI threads).
		     SELECT s.seeker_id AS peer_id, COALESCE(p.alias,'') AS peer_alias,
		            MAX(s.started_at) AS last_seen, COUNT(*) AS session_count,
		            (SELECT a.id FROM sessions a
		              WHERE a.listener_id = $1 AND a.seeker_id = s.seeker_id
		                AND a.status = 'active' AND a.mode <> 'ai'
		              ORDER BY a.started_at DESC
		              LIMIT 1) AS open_session_id,
		            true AS as_listener
		       FROM sessions s
		       LEFT JOIN profiles p ON p.account_id = s.seeker_id
		      WHERE s.listener_id = $1 AND s.mode <> 'ai' AND s.seeker_id <> $3
		        AND NOT EXISTS (
		          SELECT 1 FROM never_match nm
		           WHERE nm.a_id = LEAST(s.seeker_id, s.listener_id)
		             AND nm.b_id = GREATEST(s.seeker_id, s.listener_id))
		      GROUP BY s.seeker_id, p.alias
		   ) u
		  ORDER BY last_seen DESC
		  LIMIT $2`, accountID, limit, aiListenerID)
	if err != nil {
		return nil, fmt.Errorf("repo: connections: %w", err)
	}
	defer rows.Close()

	var out []Connection
	for rows.Next() {
		var c Connection
		var openID *uuid.UUID
		if err := rows.Scan(&c.ListenerID, &c.ListenerAlias, &c.LastSeen, &c.SessionCount, &openID, &c.AsListener); err != nil {
			return nil, fmt.Errorf("repo: scan connection: %w", err)
		}
		if openID != nil {
			c.SessionID = openID.String()
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
