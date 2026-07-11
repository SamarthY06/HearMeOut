package aicompanion

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// sanitizeTurns is pure (no DB): it drops invalid/empty turns, clamps text, and
// keeps only the last maxTurns.
func TestSanitizeTurns(t *testing.T) {
	// Drops unknown roles and empty text; keeps + trims valid turns.
	got := sanitizeTurns([]Turn{
		{Role: "user", Text: "  hi  "},
		{Role: "system", Text: "ignore me"}, // bad role -> dropped
		{Role: "assistant", Text: "   "},    // empty -> dropped
		{Role: "assistant", Text: "hello there"},
	})
	if len(got) != 2 || got[0].Text != "hi" || got[0].Role != "user" || got[1].Role != "assistant" {
		t.Fatalf("sanitize = %+v, want [user:hi assistant:hello there]", got)
	}

	// Clamps overlong text.
	long := sanitizeTurns([]Turn{{Role: "user", Text: strings.Repeat("x", maxTurnText+50)}})
	if len(long) != 1 || len(long[0].Text) != maxTurnText {
		t.Fatalf("clamp len = %d, want %d", len(long[0].Text), maxTurnText)
	}

	// Trims to the last maxTurns, keeping the most recent.
	var many []Turn
	for i := 0; i < maxTurns+10; i++ {
		many = append(many, Turn{Role: "user", Text: "t"})
	}
	trimmed := sanitizeTurns(many)
	if len(trimmed) != maxTurns {
		t.Fatalf("trim len = %d, want %d", len(trimmed), maxTurns)
	}

	// Always non-nil (marshals to [] not null).
	if got := sanitizeTurns(nil); got == nil {
		t.Fatalf("sanitize(nil) = nil, want empty non-nil slice")
	}
}

// Integration: requires a live Postgres (HMO_TEST_DATABASE_URL). Exercises the
// persona persistence + cross-session memory round-trip against the real schema.

func memPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect pg: %v", err)
	}
	if _, err := pool.Exec(context.Background(),
		`TRUNCATE ai_conversation_transcripts, ai_memories, sessions, accounts, profiles RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// seedAIsession creates an account + an ai-mode session it owns, returning both.
func seedAISession(t *testing.T, pool *pgxpool.Pool) (account, session uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	if err := pool.QueryRow(ctx,
		`INSERT INTO accounts (auth_provider, provider_sub, role) VALUES ('google','sub-mem-1','seeker') RETURNING id`).
		Scan(&account); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO profiles (account_id, alias) VALUES ($1,'Mem')`, account); err != nil {
		t.Fatalf("insert profile: %v", err)
	}
	// Seed the AI-listener system account the ai session FK needs.
	var aiListener = uuid.MustParse("00000000-0000-0000-0000-0000000a1c0a")
	_, _ = pool.Exec(ctx, `INSERT INTO accounts (id, phone_hash, role, verification_status)
		VALUES ($1, decode('00000000000000000000000000a1c0a0','hex'),'listener','verified') ON CONFLICT DO NOTHING`, aiListener)
	if err := pool.QueryRow(ctx,
		`INSERT INTO sessions (seeker_id, listener_id, mode, status) VALUES ($1,$2,'ai','active') RETURNING id`,
		account, aiListener).Scan(&session); err != nil {
		t.Fatalf("insert session: %v", err)
	}
	return account, session
}

func TestMemory_PersonaAndRoundTrip(t *testing.T) {
	pool := memPool(t)
	repo := NewMemoryRepo(pool)
	ctx := context.Background()
	account, session := seedAISession(t, pool)

	// Default persona (none set) is Ava, empty memory.
	sc, err := repo.Context(ctx, session)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}
	if sc.AccountID != account {
		t.Errorf("account = %s, want %s", sc.AccountID, account)
	}
	if sc.Persona != PersonaAva {
		t.Errorf("default persona = %q, want ava", sc.Persona)
	}
	if sc.Memory != "" {
		t.Errorf("expected empty memory, got %q", sc.Memory)
	}

	// Set persona; invalid values are ignored.
	if err := repo.SetPersona(ctx, account, "bogus"); err != nil {
		t.Fatalf("SetPersona bogus: %v", err)
	}
	if err := repo.SetPersona(ctx, account, PersonaArjun); err != nil {
		t.Fatalf("SetPersona arjun: %v", err)
	}

	// Store two summaries; they come back most-recent-first.
	if err := repo.AddMemory(ctx, session, "They talked about exam stress."); err != nil {
		t.Fatalf("AddMemory 1: %v", err)
	}
	if err := repo.AddMemory(ctx, session, "They felt a bit lighter after."); err != nil {
		t.Fatalf("AddMemory 2: %v", err)
	}
	// Empty summary is a no-op (no error).
	if err := repo.AddMemory(ctx, session, "   "); err != nil {
		t.Fatalf("AddMemory empty: %v", err)
	}

	sc, err = repo.Context(ctx, session)
	if err != nil {
		t.Fatalf("Context 2: %v", err)
	}
	if sc.Persona != PersonaArjun {
		t.Errorf("persona = %q, want arjun", sc.Persona)
	}
	// Most recent first.
	want := "They felt a bit lighter after.\nThey talked about exam stress."
	if sc.Memory != want {
		t.Errorf("memory =\n%q\nwant\n%q", sc.Memory, want)
	}
}

// Integration: transcript survives via ai_conversation_transcripts and comes
// back on Context (what the agent replays on resume), trimmed to the last
// maxTurns and with invalid turns dropped.
func TestMemory_TranscriptRoundTrip(t *testing.T) {
	pool := memPool(t)
	repo := NewMemoryRepo(pool)
	ctx := context.Background()
	_, session := seedAISession(t, pool)

	// Fresh conversation: empty transcript (never null).
	sc, err := repo.Context(ctx, session)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}
	if sc.Transcript == nil || len(sc.Transcript) != 0 {
		t.Fatalf("fresh transcript = %+v, want empty non-nil", sc.Transcript)
	}

	// Save a snapshot with an invalid turn (dropped) and more than maxTurns.
	var turns []Turn
	turns = append(turns, Turn{Role: "system", Text: "drop me"})
	for i := 0; i < maxTurns+5; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		turns = append(turns, Turn{Role: role, Text: "line"})
	}
	if err := repo.SaveTranscript(ctx, session, turns); err != nil {
		t.Fatalf("SaveTranscript: %v", err)
	}
	sc, err = repo.Context(ctx, session)
	if err != nil {
		t.Fatalf("Context 2: %v", err)
	}
	if len(sc.Transcript) != maxTurns {
		t.Fatalf("transcript len = %d, want %d (trimmed)", len(sc.Transcript), maxTurns)
	}

	// Upsert replaces the snapshot (idempotent, keyed by conversation).
	if err := repo.SaveTranscript(ctx, session, []Turn{{Role: "user", Text: "just one"}}); err != nil {
		t.Fatalf("SaveTranscript 2: %v", err)
	}
	sc, _ = repo.Context(ctx, session)
	if len(sc.Transcript) != 1 || sc.Transcript[0].Text != "just one" {
		t.Fatalf("after replace = %+v, want single 'just one'", sc.Transcript)
	}

	// Unknown session rejected.
	if err := repo.SaveTranscript(ctx, uuid.New(), []Turn{{Role: "user", Text: "x"}}); err != ErrNotActive {
		t.Errorf("SaveTranscript(unknown) = %v, want ErrNotActive", err)
	}
}

func TestMemory_UnknownSession(t *testing.T) {
	pool := memPool(t)
	repo := NewMemoryRepo(pool)
	if _, err := repo.Context(context.Background(), uuid.New()); err != ErrNotActive {
		t.Errorf("Context(unknown) err = %v, want ErrNotActive", err)
	}
	if err := repo.AddMemory(context.Background(), uuid.New(), "x"); err != ErrNotActive {
		t.Errorf("AddMemory(unknown) err = %v, want ErrNotActive", err)
	}
}
