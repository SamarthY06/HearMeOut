package chatlog

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE accounts, profiles, messages, moderation_flags, safety_verdicts RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func makeAccount(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	h := uuid.New()
	if err := pool.QueryRow(ctx, `INSERT INTO accounts (phone_hash, role) VALUES ($1,'seeker') RETURNING id`, h[:]).Scan(&id); err != nil {
		t.Fatalf("account: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO profiles (account_id, alias) VALUES ($1,'Rahul')`, id); err != nil {
		t.Fatalf("profile: %v", err)
	}
	return id
}

func TestSink_PersistAndRecordVerdict(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool, nil)
	sink := NewSink(repo, safety.NewRepo(pool))
	scanner := safety.NewRuleScanner()
	ctx := context.Background()

	sender := makeAccount(t, pool)
	sessionID := uuid.New()

	// A benign message persists with an allow verdict, no flags.
	benign, _ := scanner.Scan(ctx, "thanks for listening", nil)
	if err := sink.Persist(ctx, sessionID, sender, "Rahul", "thanks for listening", "c1", time.Now(), benign); err != nil {
		t.Fatalf("Persist benign: %v", err)
	}
	// A scammy message persists and raises a flag + verdict.
	scamBody := "please send money to my paytm"
	scam, _ := scanner.Scan(ctx, scamBody, nil)
	if !scam.Flagged {
		t.Fatalf("expected scam body to be flagged by rule scanner")
	}
	if err := sink.Persist(ctx, sessionID, sender, "Rahul", scamBody, "c2", time.Now(), scam); err != nil {
		t.Fatalf("Persist scam: %v", err)
	}

	msgs, err := repo.List(ctx, sessionID, 100)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("List() = %d messages, want 2", len(msgs))
	}

	var flagCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM moderation_flags WHERE session_id=$1`, sessionID).Scan(&flagCount); err != nil {
		t.Fatalf("count flags: %v", err)
	}
	if flagCount == 0 {
		t.Error("expected at least one moderation flag for the scam message")
	}

	var verdictCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM safety_verdicts WHERE session_id=$1`, sessionID).Scan(&verdictCount); err != nil {
		t.Fatalf("count verdicts: %v", err)
	}
	if verdictCount == 0 {
		t.Error("expected a safety verdict recorded for the scam message")
	}
}
