package aicompanion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Personas the companion can take. Kept tiny + validated so a client can't set
// an arbitrary value.
const (
	PersonaAva   = "ava"
	PersonaArjun = "arjun"
)

// ValidPersona reports whether p is a known persona.
func ValidPersona(p string) bool { return p == PersonaAva || p == PersonaArjun }

// Languages the companion can be pinned to. "hi" makes it speak Hindi; "en"
// leaves it free to match the user (English or Hinglish).
const (
	LangEnglish = "en"
	LangHindi   = "hi"
)

// ValidLanguage reports whether l is a known UI language.
func ValidLanguage(l string) bool { return l == LangEnglish || l == LangHindi }

// maxMemories is how many recent conversation summaries to feed the next
// session's prompt. Enough to feel continuous, bounded so the prompt stays cheap.
const maxMemories = 6

// maxTurns caps the transcript we persist + replay per conversation: the last N
// turns are enough to resume seamlessly while keeping the row + replay cheap.
const maxTurns = 40

// maxTurnText clamps a single turn so one runaway line can't bloat the row.
const maxTurnText = 4000

// Turn is one line of a conversation transcript. Role is "user" or "assistant".
type Turn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// validRole reports whether r is a transcript role we store.
func validRole(r string) bool { return r == "user" || r == "assistant" }

// MemoryRepo persists the companion's per-user memory + persona choice. Memory is
// server-only and never exposed to other users.
type MemoryRepo struct{ pool *pgxpool.Pool }

// NewMemoryRepo builds a MemoryRepo.
func NewMemoryRepo(pool *pgxpool.Pool) *MemoryRepo { return &MemoryRepo{pool: pool} }

// SetPersona persists the user's chosen companion (ava | arjun). A no-op for an
// empty/invalid value so a missing choice keeps the prior one.
func (r *MemoryRepo) SetPersona(ctx context.Context, accountID uuid.UUID, persona string) error {
	if !ValidPersona(persona) {
		return nil
	}
	_, err := r.pool.Exec(ctx, `UPDATE accounts SET ai_persona = $2 WHERE id = $1`, accountID, persona)
	if err != nil {
		return fmt.Errorf("aicompanion: set persona: %w", err)
	}
	return nil
}

// SetLanguage persists the user's chosen UI language for the companion (en | hi).
// A no-op for an empty/invalid value so a missing choice keeps the prior one.
func (r *MemoryRepo) SetLanguage(ctx context.Context, accountID uuid.UUID, language string) error {
	if !ValidLanguage(language) {
		return nil
	}
	_, err := r.pool.Exec(ctx, `UPDATE accounts SET ai_language = $2 WHERE id = $1`, accountID, language)
	if err != nil {
		return fmt.Errorf("aicompanion: set language: %w", err)
	}
	return nil
}

// SessionContext is what the agent needs to open a session: the persona to
// embody and what it remembers about this person.
type SessionContext struct {
	// IsAI is always true here: this endpoint only resolves mode='ai' sessions, so
	// a 200 with is_ai=true is the agent's positive signal that the room really is
	// an AI-companion session (a human call room returns 404). The agent bails on
	// anything else, so it can never hijack a human call.
	IsAI       bool      `json:"is_ai"`
	AccountID  uuid.UUID `json:"account_id"`
	Persona    string    `json:"persona"`
	Language   string    `json:"language"`   // "hi" pins the bot to Hindi; "" / "en" = match the user
	Memory     string    `json:"memory"`     // recent summaries, most-recent-first, newline-separated
	Transcript []Turn    `json:"transcript"` // saved recent turns of THIS conversation, oldest-first (for resume replay); [] if fresh
}

// Context resolves an ai session (room) to its owner, chosen persona, and recent
// memory. Used by the agent on session start.
func (r *MemoryRepo) Context(ctx context.Context, sessionID uuid.UUID) (SessionContext, error) {
	var out SessionContext
	var persona *string
	var language *string
	var convID uuid.UUID
	err := r.pool.QueryRow(ctx,
		`SELECT s.seeker_id, s.conversation_id, a.ai_persona, a.ai_language
		   FROM sessions s JOIN accounts a ON a.id = s.seeker_id
		  WHERE s.id = $1 AND s.mode = 'ai'`, sessionID).Scan(&out.AccountID, &convID, &persona, &language)
	if errors.Is(err, pgx.ErrNoRows) {
		return SessionContext{}, ErrNotActive
	}
	if err != nil {
		return SessionContext{}, fmt.Errorf("aicompanion: context: %w", err)
	}
	out.IsAI = true // reached only for a mode='ai' session (see SessionContext.IsAI)
	out.Persona = PersonaAva // default
	if persona != nil && ValidPersona(*persona) {
		out.Persona = *persona
	}
	if language != nil && ValidLanguage(*language) {
		out.Language = *language
	}
	summaries, err := r.recentSummaries(ctx, out.AccountID)
	if err != nil {
		return SessionContext{}, err
	}
	out.Memory = strings.Join(summaries, "\n")
	turns, err := r.transcriptTurns(ctx, convID)
	if err != nil {
		return SessionContext{}, err
	}
	out.Transcript = turns
	return out, nil
}

// transcriptTurns loads a conversation's saved recent turns (oldest-first).
// Always returns a non-nil slice so the JSON is [] (never null) for a fresh
// conversation with no saved transcript.
func (r *MemoryRepo) transcriptTurns(ctx context.Context, conversationID uuid.UUID) ([]Turn, error) {
	turns := []Turn{}
	var raw []byte
	err := r.pool.QueryRow(ctx,
		`SELECT turns FROM ai_conversation_transcripts WHERE conversation_id = $1`, conversationID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return turns, nil
	}
	if err != nil {
		return nil, fmt.Errorf("aicompanion: transcript turns: %w", err)
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &turns); err != nil {
			return nil, fmt.Errorf("aicompanion: decode transcript: %w", err)
		}
	}
	return turns, nil
}

// SaveTranscript upserts the current recent-turns snapshot for the conversation
// that owns the given ai session (room = sessionID). The snapshot replaces the
// stored turns and is trimmed to the last maxTurns; invalid/empty turns are
// dropped so the store stays clean. Called by the agent periodically and on
// shutdown so the live transcript survives a pause.
func (r *MemoryRepo) SaveTranscript(ctx context.Context, sessionID uuid.UUID, turns []Turn) error {
	var convID uuid.UUID
	err := r.pool.QueryRow(ctx,
		`SELECT conversation_id FROM sessions WHERE id = $1 AND mode = 'ai'`, sessionID).Scan(&convID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotActive
	}
	if err != nil {
		return fmt.Errorf("aicompanion: save transcript lookup: %w", err)
	}
	clean := sanitizeTurns(turns)
	raw, err := json.Marshal(clean)
	if err != nil {
		return fmt.Errorf("aicompanion: encode transcript: %w", err)
	}
	_, err = r.pool.Exec(ctx,
		`INSERT INTO ai_conversation_transcripts (conversation_id, turns, updated_at)
		 VALUES ($1, $2::jsonb, now())
		 ON CONFLICT (conversation_id)
		 DO UPDATE SET turns = EXCLUDED.turns, updated_at = now()`,
		convID, raw)
	if err != nil {
		return fmt.Errorf("aicompanion: save transcript: %w", err)
	}
	return nil
}

// sanitizeTurns drops turns with an unknown role or empty text, clamps each
// turn's text, and keeps only the last maxTurns. Always returns a non-nil slice
// so it marshals to [] rather than null.
func sanitizeTurns(in []Turn) []Turn {
	out := make([]Turn, 0, len(in))
	for _, t := range in {
		if !validRole(t.Role) {
			continue
		}
		text := strings.TrimSpace(t.Text)
		if text == "" {
			continue
		}
		if len(text) > maxTurnText {
			text = text[:maxTurnText]
		}
		out = append(out, Turn{Role: t.Role, Text: text})
	}
	if len(out) > maxTurns {
		out = out[len(out)-maxTurns:]
	}
	return out
}

func (r *MemoryRepo) recentSummaries(ctx context.Context, accountID uuid.UUID) ([]string, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT summary FROM ai_memories WHERE account_id = $1 ORDER BY created_at DESC LIMIT $2`,
		accountID, maxMemories)
	if err != nil {
		return nil, fmt.Errorf("aicompanion: recent summaries: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// AddMemory stores a conversation summary for the account that owns the given ai
// session. Empty summaries are ignored.
func (r *MemoryRepo) AddMemory(ctx context.Context, sessionID uuid.UUID, summary string) error {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return nil
	}
	if len(summary) > 4000 {
		summary = summary[:4000]
	}
	ct, err := r.pool.Exec(ctx,
		`INSERT INTO ai_memories (account_id, session_id, summary)
		 SELECT seeker_id, id, $2 FROM sessions WHERE id = $1 AND mode = 'ai'`,
		sessionID, summary)
	if err != nil {
		return fmt.Errorf("aicompanion: add memory: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotActive
	}
	return nil
}
