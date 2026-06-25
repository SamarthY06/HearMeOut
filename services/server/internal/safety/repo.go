package safety

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Sources of a verdict.
const (
	SourceChat       = "chat"
	SourceTranscript = "transcript"
)

// VerdictRecord is a stored safety decision (operator-readable timeline).
type VerdictRecord struct {
	ID         uuid.UUID  `json:"id"`
	SessionID  uuid.UUID  `json:"session_id"`
	MessageID  *uuid.UUID `json:"message_id,omitempty"`
	Source     string     `json:"source"`
	Categories []string   `json:"categories"`
	Severity   int        `json:"severity"`
	Action     string     `json:"action"`
	Model      string     `json:"model"`
	Rationale  string     `json:"rationale"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Repo persists and reads safety verdicts.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a safety Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Save records a verdict. Best-effort callers may ignore the error.
func (r *Repo) Save(ctx context.Context, sessionID uuid.UUID, messageID *uuid.UUID, source string, v Verdict) error {
	if !v.Flagged && v.Action == ActionAllow {
		return nil // nothing noteworthy to record
	}
	cats := v.Categories
	if cats == nil {
		cats = []string{}
	}
	_, err := r.pool.Exec(ctx,
		`INSERT INTO safety_verdicts (session_id, message_id, source, categories, severity, action, model, rationale)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		sessionID, messageID, source, cats, v.Severity, v.Action, v.Model, v.Rationale)
	if err != nil {
		return fmt.Errorf("safety: save verdict: %w", err)
	}
	return nil
}

// List returns a session's verdict timeline, most recent first.
func (r *Repo) List(ctx context.Context, sessionID uuid.UUID, limit int) ([]VerdictRecord, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, session_id, message_id, source, categories, severity, action, model, COALESCE(rationale,''), created_at
		   FROM safety_verdicts WHERE session_id=$1 ORDER BY created_at DESC LIMIT $2`, sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("safety: list verdicts: %w", err)
	}
	defer rows.Close()
	out := []VerdictRecord{}
	for rows.Next() {
		var v VerdictRecord
		if err := rows.Scan(&v.ID, &v.SessionID, &v.MessageID, &v.Source, &v.Categories, &v.Severity, &v.Action, &v.Model, &v.Rationale, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("safety: scan verdict: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
