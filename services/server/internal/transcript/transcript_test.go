package transcript

import (
	"context"
	"os"
	"testing"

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
	if _, err := pool.Exec(ctx,
		`TRUNCATE accounts, profiles, sessions, transcript_segments, moderation_flags RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func mkAccount(t *testing.T, pool *pgxpool.Pool, alias string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	h := uuid.New()
	if err := pool.QueryRow(ctx, `INSERT INTO accounts (phone_hash, role) VALUES ($1,'seeker') RETURNING id`, h[:]).Scan(&id); err != nil {
		t.Fatalf("account: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO profiles (account_id, alias) VALUES ($1,$2)`, id, alias); err != nil {
		t.Fatalf("profile: %v", err)
	}
	return id
}

func mkSession(t *testing.T, pool *pgxpool.Pool, seeker, listener uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO sessions (seeker_id, listener_id, mode, status) VALUES ($1,$2,'call','active') RETURNING id`,
		seeker, listener).Scan(&id); err != nil {
		t.Fatalf("session: %v", err)
	}
	return id
}

func TestIngest_PersistsAndModerates(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	repo := NewRepo(pool, nil)
	svc := NewService(repo, safety.NewRuleScanner(), safety.NewRepo(pool), nil, nil)

	seeker := mkAccount(t, pool, "Jai")
	listener := mkAccount(t, pool, "Meera")
	sessionID := mkSession(t, pool, seeker, listener)

	// Benign seeker segment: persisted, role resolved, not flagged.
	start := 0
	seg, verdict, err := svc.Ingest(ctx, IngestInput{
		SessionID: sessionID, SpeakerID: &seeker,
		Text: "i have been feeling really low lately", Lang: "en", StartMs: &start, IsFinal: true,
	})
	if err != nil {
		t.Fatalf("Ingest benign: %v", err)
	}
	if seg.SpeakerRole != RoleSeeker || seg.SpeakerAlias != "Jai" {
		t.Errorf("speaker = %s/%s, want seeker/Jai", seg.SpeakerRole, seg.SpeakerAlias)
	}
	if verdict.Flagged {
		t.Errorf("benign verdict flagged = true, want false")
	}

	// Scam listener segment: persisted + flagged.
	_, scamVerdict, err := svc.Ingest(ctx, IngestInput{
		SessionID: sessionID, SpeakerID: &listener,
		Text: "send money to my upi to claim your guaranteed lottery prize", IsFinal: true,
	})
	if err != nil {
		t.Fatalf("Ingest scam: %v", err)
	}
	if !scamVerdict.Flagged {
		t.Error("expected scam segment to be flagged")
	}

	// List returns both, in order.
	segs, err := repo.List(ctx, sessionID, 100)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(segs) != 2 {
		t.Fatalf("List = %d, want 2", len(segs))
	}

	// Flags persisted with source='transcript' and linked to a segment.
	var n int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM moderation_flags WHERE session_id=$1 AND source='transcript' AND transcript_segment_id IS NOT NULL`,
		sessionID).Scan(&n); err != nil {
		t.Fatalf("count flags: %v", err)
	}
	if n == 0 {
		t.Error("expected transcript-sourced flags linked to a segment")
	}
}

func TestIngest_UnknownSession(t *testing.T) {
	pool := testPool(t)
	svc := NewService(NewRepo(pool, nil), safety.NewRuleScanner(), safety.NewRepo(pool), nil, nil)
	_, _, err := svc.Ingest(context.Background(), IngestInput{SessionID: uuid.New(), Text: "hello"})
	if err != ErrSessionNotFound {
		t.Errorf("Ingest unknown session = %v, want ErrSessionNotFound", err)
	}
}

func TestIngest_EmptyText(t *testing.T) {
	pool := testPool(t)
	svc := NewService(NewRepo(pool, nil), safety.NewRuleScanner(), safety.NewRepo(pool), nil, nil)
	_, _, err := svc.Ingest(context.Background(), IngestInput{SessionID: uuid.New(), Text: "   "})
	if err != ErrEmptyText {
		t.Errorf("Ingest empty = %v, want ErrEmptyText", err)
	}
}
