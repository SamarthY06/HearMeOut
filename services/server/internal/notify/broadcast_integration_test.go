package notify

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hearmeout/hearmeout/services/server/internal/push"
)

// Integration (real Postgres): the slot-claim dedup + broadcast fan-out.

func bcPool(t *testing.T) *pgxpool.Pool {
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
		`TRUNCATE notification_broadcasts, device_tokens, accounts, profiles RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func seedDevice(t *testing.T, pool *pgxpool.Pool, platform, token string) {
	t.Helper()
	ctx := context.Background()
	var acc uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO accounts (auth_provider, provider_sub, role) VALUES ('google', $1, 'seeker') RETURNING id`,
		uuid.NewString()).Scan(&acc); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO device_tokens (account_id, platform, fcm_token) VALUES ($1, $2, $3)`,
		acc, platform, token); err != nil {
		t.Fatalf("insert device: %v", err)
	}
}

func TestBroadcast_FiresOnceAndFansOut(t *testing.T) {
	pool := bcPool(t)
	seedDevice(t, pool, "android", "tok-1")
	seedDevice(t, pool, "android", "tok-2")

	mock := push.NewMockSender(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	bc := NewBroadcaster(NewStore(pool), mock, nil)
	day := time.Date(2026, 7, 9, 0, 0, 0, 0, time.UTC)

	// First fire delivers to both devices.
	sent, err := bc.Fire(context.Background(), day, 0)
	if err != nil {
		t.Fatalf("Fire: %v", err)
	}
	if sent != 2 {
		t.Errorf("sent = %d, want 2", sent)
	}
	if mock.NotifCount() != 2 {
		t.Errorf("mock notifs = %d, want 2", mock.NotifCount())
	}

	// Re-firing the same slot is a no-op (dedup), so no extra notifications.
	sent, err = bc.Fire(context.Background(), day, 0)
	if err != nil {
		t.Fatalf("Fire dup: %v", err)
	}
	if sent != 0 {
		t.Errorf("duplicate fire sent = %d, want 0", sent)
	}
	if mock.NotifCount() != 2 {
		t.Errorf("mock notifs after dup = %d, want 2 (unchanged)", mock.NotifCount())
	}

	// A different slot fires again.
	if _, err := bc.Fire(context.Background(), day, 1); err != nil {
		t.Fatalf("Fire slot 1: %v", err)
	}
	if mock.NotifCount() != 4 {
		t.Errorf("mock notifs after slot 1 = %d, want 4", mock.NotifCount())
	}
}
