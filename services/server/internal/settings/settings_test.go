package settings

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testRepo(t *testing.T) *Repo {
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
	if _, err := pool.Exec(ctx, `TRUNCATE app_settings`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return NewRepo(pool)
}

func TestTranscriptionEnabled_DefaultFalseWhenAbsent(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()

	if _, ok, err := repo.Get(ctx, KeyTranscriptionEnabled); err != nil || ok {
		t.Fatalf("Get absent key = (ok=%v, err=%v), want (false, nil)", ok, err)
	}
	enabled, err := repo.TranscriptionEnabled(ctx)
	if err != nil {
		t.Fatalf("TranscriptionEnabled: %v", err)
	}
	if enabled {
		t.Fatal("absent key => transcription must default to OFF")
	}
}

func TestSetGetTranscription_RoundTrip(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()

	if err := repo.Set(ctx, KeyTranscriptionEnabled, "true"); err != nil {
		t.Fatalf("Set true: %v", err)
	}
	enabled, err := repo.TranscriptionEnabled(ctx)
	if err != nil || !enabled {
		t.Fatalf("after Set true => (enabled=%v, err=%v), want (true, nil)", enabled, err)
	}
	value, ok, err := repo.Get(ctx, KeyTranscriptionEnabled)
	if err != nil || !ok || value != "true" {
		t.Fatalf("Get = (%q, ok=%v, err=%v), want (\"true\", true, nil)", value, ok, err)
	}

	// Upsert back to false.
	if err := repo.Set(ctx, KeyTranscriptionEnabled, "false"); err != nil {
		t.Fatalf("Set false: %v", err)
	}
	enabled, err = repo.TranscriptionEnabled(ctx)
	if err != nil || enabled {
		t.Fatalf("after Set false => (enabled=%v, err=%v), want (false, nil)", enabled, err)
	}
}
