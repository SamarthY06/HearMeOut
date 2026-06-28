// Package discovery powers the "Browse listeners" directory: it lists
// identity-verified listeners (pseudonym, gender, languages, topics, about,
// prompts, bio, rating), filtered by gender/language/topic, excluding the
// caller, and (by default) limited to those currently available to connect.
package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound indicates no matching verified listener.
var ErrNotFound = errors.New("discovery: listener not found")

// Prompt is a conversation-starter answer shown on a profile.
type Prompt struct {
	Q string `json:"q"`
	A string `json:"a"`
}

// Card is a public listener profile shown in the browse directory. It carries
// no PII - only the anonymous pseudonym and self-declared attributes.
type Card struct {
	ID            string   `json:"id"`
	Alias         string   `json:"alias"`
	Gender        *string  `json:"gender,omitempty"`
	Languages     []string `json:"languages"`
	Topics        []string `json:"topics"`
	About         *string  `json:"about,omitempty"`
	Prompts       []Prompt `json:"prompts"`
	Bio           *string  `json:"bio,omitempty"`
	Rating        float64  `json:"rating"`
	TotalSessions int      `json:"total_sessions"`
	Verified      bool     `json:"verified"`
	Available     bool     `json:"available"`
}

// Filters narrows the directory. Empty fields are ignored.
type Filters struct {
	Gender   string
	Language string
	Topic    string
}

// Availability reports which listeners can be reached right now (Redis pool).
type Availability interface {
	AvailableIDs(ctx context.Context, now int64) (map[string]bool, error)
}

// Repo queries verified listeners from Postgres.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a discovery Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

const cardCols = `l.account_id, p.alias, p.gender, p.languages, p.topics, p.about, p.prompts, l.bio, l.rating, l.total_sessions`

// List returns verified listeners matching the filters, excluding `exclude`.
func (r *Repo) List(ctx context.Context, exclude uuid.UUID, f Filters, limit int) ([]Card, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx,
		`SELECT `+cardCols+`
		   FROM listeners l
		   JOIN profiles p ON p.account_id = l.account_id
		   JOIN accounts a ON a.id = l.account_id
		  WHERE a.verification_status = 'verified'
		    AND a.status = 'active'
		    AND l.account_id <> $1
		    AND ($2 = '' OR p.gender::text = $2)
		    AND ($3 = '' OR $3 = ANY(p.languages))
		    AND ($4 = '' OR $4 = ANY(p.topics))
		  ORDER BY l.rating DESC, l.total_sessions DESC
		  LIMIT $5`,
		exclude, f.Gender, f.Language, f.Topic, limit)
	if err != nil {
		return nil, fmt.Errorf("discovery: list: %w", err)
	}
	defer rows.Close()

	var out []Card
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Get returns a single verified listener's profile card.
func (r *Repo) Get(ctx context.Context, id uuid.UUID) (Card, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+cardCols+`
		   FROM listeners l
		   JOIN profiles p ON p.account_id = l.account_id
		   JOIN accounts a ON a.id = l.account_id
		  WHERE l.account_id = $1
		    AND a.verification_status = 'verified'
		    AND a.status = 'active'`, id)
	if err != nil {
		return Card{}, fmt.Errorf("discovery: get: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if rows.Err() != nil {
			return Card{}, fmt.Errorf("discovery: get: %w", rows.Err())
		}
		return Card{}, ErrNotFound
	}
	return scanCard(rows)
}

func scanCard(rows pgx.Rows) (Card, error) {
	var c Card
	var prompts []byte
	if err := rows.Scan(&c.ID, &c.Alias, &c.Gender, &c.Languages, &c.Topics, &c.About, &prompts, &c.Bio, &c.Rating, &c.TotalSessions); err != nil {
		return Card{}, fmt.Errorf("discovery: scan: %w", err)
	}
	if c.Languages == nil {
		c.Languages = []string{}
	}
	if c.Topics == nil {
		c.Topics = []string{}
	}
	c.Prompts = decodePrompts(prompts)
	c.Verified = true
	return c, nil
}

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

// Handler exposes the discovery endpoints.
type Handler struct {
	repo          *Repo
	avail         Availability
	authMW        func(http.Handler) http.Handler
	gate          func(http.Handler) http.Handler
	onlyAvailable bool
}

// NewHandler builds the discovery handler. gate (e.g. verification.RequireVerified)
// runs after auth and may be nil. When onlyAvailable is true, only listeners
// currently in the available pool are returned.
func NewHandler(repo *Repo, avail Availability, authMW, gate func(http.Handler) http.Handler, onlyAvailable bool) *Handler {
	if gate == nil {
		gate = passthrough
	}
	return &Handler{repo: repo, avail: avail, authMW: authMW, gate: gate, onlyAvailable: onlyAvailable}
}

func passthrough(next http.Handler) http.Handler { return next }

// RegisterRoutes mounts the authenticated, verification-gated discovery routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/listeners", h.authMW(h.gate(http.HandlerFunc(h.list))))
	mux.Handle("GET /v1/listeners/{id}", h.authMW(h.gate(http.HandlerFunc(h.detail))))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	q := r.URL.Query()
	f := Filters{
		Gender:   q.Get("gender"),
		Language: q.Get("language"),
		Topic:    q.Get("topic"),
	}
	cards, err := h.repo.List(r.Context(), p.AccountID, f, 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load listeners")
		return
	}
	avail := h.availability(r.Context())
	filtered := make([]Card, 0, len(cards))
	for _, c := range cards {
		c.Available = avail[c.ID]
		if h.onlyAvailable && !c.Available {
			continue
		}
		filtered = append(filtered, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"listeners": filtered})
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid listener id")
		return
	}
	card, err := h.repo.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not_found", "listener not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load listener")
		return
	}
	avail := h.availability(r.Context())
	card.Available = avail[card.ID]
	writeJSON(w, http.StatusOK, card)
}

func (h *Handler) availability(ctx context.Context) map[string]bool {
	avail := map[string]bool{}
	if h.avail != nil {
		if a, aerr := h.avail.AvailableIDs(ctx, time.Now().Unix()); aerr == nil {
			avail = a
		}
	}
	return avail
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, errCode, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]string{"code": errCode, "message": msg}})
}
