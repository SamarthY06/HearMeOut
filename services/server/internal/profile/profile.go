// Package profile manages the anonymous user identity (pseudonym alias, gender,
// languages, topics, city) and listener capability (bio + verification). It
// never stores real names or contact info.
package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound indicates a missing profile.
var ErrNotFound = errors.New("profile: not found")

// validGenders is the allowed set for the gender_type enum.
var validGenders = map[string]bool{
	"female": true, "male": true, "nonbinary": true, "undisclosed": true,
}

// Prompt is one conversation-starter answer on a profile.
type Prompt struct {
	Q string `json:"q"`
	A string `json:"a"`
}

// Profile is the anonymous, editable identity plus listener capability flags.
type Profile struct {
	Alias            string   `json:"alias"`
	Gender           *string  `json:"gender,omitempty"`
	Languages        []string `json:"languages"`
	Topics           []string `json:"topics"`
	City             *string  `json:"city,omitempty"`
	About            *string  `json:"about,omitempty"`
	Prompts          []Prompt `json:"prompts"`
	Bio              *string  `json:"bio,omitempty"`
	Onboarded        bool     `json:"onboarded"`
	IsListener       bool     `json:"is_listener"`
	ListenerVerified bool     `json:"listener_verified"`
}

// Repo persists profiles and listener capability.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a profile Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Get loads a profile (identity + listener capability) by account id.
func (r *Repo) Get(ctx context.Context, id uuid.UUID) (Profile, error) {
	var p Profile
	var prompts []byte
	err := r.pool.QueryRow(ctx,
		`SELECT pr.alias, pr.gender, pr.languages, pr.topics, pr.city, pr.about, pr.prompts, pr.onboarded,
		        l.bio,
		        (l.account_id IS NOT NULL) AS is_listener,
		        COALESCE(l.verification_status = 'verified', false) AS listener_verified
		   FROM profiles pr
		   LEFT JOIN listeners l ON l.account_id = pr.account_id
		  WHERE pr.account_id=$1`, id).
		Scan(&p.Alias, &p.Gender, &p.Languages, &p.Topics, &p.City, &p.About, &prompts, &p.Onboarded,
			&p.Bio, &p.IsListener, &p.ListenerVerified)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, fmt.Errorf("profile: get: %w", err)
	}
	if p.Languages == nil {
		p.Languages = []string{}
	}
	if p.Topics == nil {
		p.Topics = []string{}
	}
	p.Prompts = decodePrompts(prompts)
	return p, nil
}

// decodePrompts parses the JSONB prompts column, defaulting to an empty slice.
func decodePrompts(b []byte) []Prompt {
	out := []Prompt{}
	if len(b) > 0 {
		_ = json.Unmarshal(b, &out)
	}
	if out == nil {
		out = []Prompt{}
	}
	return out
}

// Preferences returns a user's languages and topics for matching. Missing
// profiles yield empty slices (treated as "no preference").
func (r *Repo) Preferences(ctx context.Context, id uuid.UUID) (langs, topics []string, err error) {
	err = r.pool.QueryRow(ctx,
		`SELECT languages, topics FROM profiles WHERE account_id=$1`, id).Scan(&langs, &topics)
	if errors.Is(err, pgx.ErrNoRows) {
		return []string{}, []string{}, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("profile: preferences: %w", err)
	}
	return langs, topics, nil
}

// ListenerMatchInfo returns the attributes used to rank a listener in the
// matching pool: their languages, topics, gender, aggregate rating, lifetime
// session count, and the reliability counters (offers received/accepted and
// ghost count) that feed the wave matcher's acceptance-rate and ghost-penalty
// terms. Missing rows yield zero values (treated as a new, unrated listener with
// no preferences).
func (r *Repo) ListenerMatchInfo(ctx context.Context, id uuid.UUID) (langs, topics []string, gender string, rating float64, sessions, offered, accepted, ghost int, err error) {
	var g *string
	err = r.pool.QueryRow(ctx,
		`SELECT p.languages, p.topics, p.gender::text,
		        COALESCE(l.rating, 0)::float8, COALESCE(l.total_sessions, 0),
		        COALESCE(l.offered_count, 0), COALESCE(l.accepted_count, 0),
		        COALESCE(l.ghost_count, 0)
		   FROM profiles p
		   LEFT JOIN listeners l ON l.account_id = p.account_id
		  WHERE p.account_id = $1`, id).
		Scan(&langs, &topics, &g, &rating, &sessions, &offered, &accepted, &ghost)
	if errors.Is(err, pgx.ErrNoRows) {
		return []string{}, []string{}, "", 0, 0, 0, 0, 0, nil
	}
	if err != nil {
		return nil, nil, "", 0, 0, 0, 0, 0, fmt.Errorf("profile: listener match info: %w", err)
	}
	if g != nil {
		gender = *g
	}
	if langs == nil {
		langs = []string{}
	}
	if topics == nil {
		topics = []string{}
	}
	return langs, topics, gender, rating, sessions, offered, accepted, ghost, nil
}

// Update applies an identity edit. alias/gender/about are optional (nil = keep);
// languages/topics/city/prompts are replaced; markOnboarded only flips to true.
func (r *Repo) Update(ctx context.Context, id uuid.UUID, alias, gender *string, langs, topics []string, city, about *string, prompts []Prompt, markOnboarded bool) (Profile, error) {
	if langs == nil {
		langs = []string{}
	}
	if topics == nil {
		topics = []string{}
	}
	if prompts == nil {
		prompts = []Prompt{}
	}
	promptsJSON, err := json.Marshal(prompts)
	if err != nil {
		return Profile{}, fmt.Errorf("profile: encode prompts: %w", err)
	}
	ct, err := r.pool.Exec(ctx,
		`UPDATE profiles
		    SET alias     = COALESCE($2, alias),
		        gender    = COALESCE($3::gender_type, gender),
		        languages = $4,
		        topics    = $5,
		        city      = $6,
		        about     = COALESCE($7, about),
		        prompts   = $8::jsonb,
		        onboarded = onboarded OR $9
		  WHERE account_id=$1`,
		id, alias, gender, langs, topics, city, about, promptsJSON, markOnboarded)
	if err != nil {
		return Profile{}, fmt.Errorf("profile: update: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return Profile{}, ErrNotFound
	}
	return r.Get(ctx, id)
}

// BecomeListener creates/updates the caller's listener row (capability opt-in).
// First opt-in sets verification: 'verified' in dev (autoVerify), else 'pending'.
// Re-opting-in updates the bio but never downgrades an existing verification.
func (r *Repo) BecomeListener(ctx context.Context, id uuid.UUID, bio string, autoVerify bool) error {
	status := "pending"
	if autoVerify {
		status = "verified"
	}
	_, err := r.pool.Exec(ctx,
		`INSERT INTO listeners (account_id, bio, verification_status)
		 VALUES ($1, $2, $3::verification_status)
		 ON CONFLICT (account_id) DO UPDATE SET bio = EXCLUDED.bio,
		   verification_status = CASE WHEN $3::verification_status = 'verified'
		     THEN 'verified' ELSE listeners.verification_status END,
		   updated_at = now()`,
		id, bio, status)
	if err != nil {
		return fmt.Errorf("profile: become listener: %w", err)
	}
	// When auto-verifying (QA), also clear the account-level gate so a tester can
	// go online from the "Apply to listen" step alone, even if the separate video
	// upload flakes. Both gates (accounts + listeners) then read 'verified'.
	if autoVerify {
		if _, err := r.pool.Exec(ctx,
			`UPDATE accounts SET verification_status='verified', updated_at=now() WHERE id=$1`, id); err != nil {
			return fmt.Errorf("profile: become listener: verify account: %w", err)
		}
	}
	return nil
}

// IsVerifiedListener reports whether an account may go available as a listener.
func (r *Repo) IsVerifiedListener(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	err := r.pool.QueryRow(ctx,
		`SELECT verification_status='verified' FROM listeners WHERE account_id=$1`, id).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("profile: is verified listener: %w", err)
	}
	return ok, nil
}

// Handler exposes profile endpoints.
type Handler struct {
	repo       *Repo
	authMW     func(http.Handler) http.Handler
	autoVerify bool
}

// NewHandler builds the profile handler. autoVerifyListeners auto-verifies new
// listeners (dev convenience); set false in production.
func NewHandler(repo *Repo, authMW func(http.Handler) http.Handler, autoVerifyListeners bool) *Handler {
	return &Handler{repo: repo, authMW: authMW, autoVerify: autoVerifyListeners}
}

// RegisterRoutes mounts authenticated profile routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/me/profile", h.authMW(http.HandlerFunc(h.get)))
	mux.Handle("PATCH /v1/me/profile", h.authMW(http.HandlerFunc(h.update)))
	mux.Handle("POST /v1/me/listener", h.authMW(http.HandlerFunc(h.becomeListener)))
}

type updateBody struct {
	Alias     *string  `json:"alias"`
	Gender    *string  `json:"gender"`
	Languages []string `json:"languages"`
	Topics    []string `json:"topics"`
	City      *string  `json:"city"`
	About     *string  `json:"about"`
	Prompts   []Prompt `json:"prompts"`
	Onboarded bool     `json:"onboarded"`
}

type listenerBody struct {
	Bio string `json:"bio"`
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	prof, err := h.repo.Get(r.Context(), p.AccountID)
	if err != nil {
		status(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prof)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body updateBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody("bad_request", "invalid JSON"))
		return
	}
	if body.Gender != nil && !validGenders[*body.Gender] {
		writeJSON(w, http.StatusBadRequest, errBody("invalid_input", "invalid gender"))
		return
	}
	if body.Alias != nil {
		if a := trimName(*body.Alias); a == "" {
			writeJSON(w, http.StatusBadRequest, errBody("invalid_input", "name cannot be empty"))
			return
		} else {
			body.Alias = &a
		}
	}
	if body.About != nil {
		about := trimAbout(*body.About)
		body.About = &about
	}
	prof, err := h.repo.Update(r.Context(), p.AccountID, body.Alias, body.Gender, body.Languages, body.Topics, body.City, body.About, sanitizePrompts(body.Prompts), body.Onboarded)
	if err != nil {
		status(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prof)
}

func (h *Handler) becomeListener(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body listenerBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody("bad_request", "invalid JSON"))
		return
	}
	if err := h.repo.BecomeListener(r.Context(), p.AccountID, body.Bio, h.autoVerify); err != nil {
		status(w, err)
		return
	}
	prof, err := h.repo.Get(r.Context(), p.AccountID)
	if err != nil {
		status(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prof)
}

func trimName(s string) string {
	const max = 40
	out := []rune(s)
	// trim leading/trailing spaces
	start, end := 0, len(out)
	for start < end && out[start] == ' ' {
		start++
	}
	for end > start && out[end-1] == ' ' {
		end--
	}
	out = out[start:end]
	if len(out) > max {
		out = out[:max]
	}
	return string(out)
}

// trimAbout trims and caps the free-text about-me.
func trimAbout(s string) string {
	const max = 600
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}

// sanitizePrompts trims prompt text, drops empty answers, and caps the count.
func sanitizePrompts(in []Prompt) []Prompt {
	const maxPrompts = 5
	const maxLen = 280
	out := make([]Prompt, 0, len(in))
	for _, p := range in {
		q := strings.TrimSpace(p.Q)
		a := strings.TrimSpace(p.A)
		if q == "" || a == "" {
			continue
		}
		if len([]rune(a)) > maxLen {
			a = string([]rune(a)[:maxLen])
		}
		if len([]rune(q)) > maxLen {
			q = string([]rune(q)[:maxLen])
		}
		out = append(out, Prompt{Q: q, A: a})
		if len(out) >= maxPrompts {
			break
		}
	}
	return out
}

func status(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errBody("not_found", "profile not found"))
		return
	}
	writeJSON(w, http.StatusInternalServerError, errBody("internal", "something went wrong"))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func errBody(code, msg string) map[string]any {
	return map[string]any{"error": map[string]string{"code": code, "message": msg}}
}
