package transcript

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/queue"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
	"github.com/redis/go-redis/v9"
)

func testQueue(t *testing.T) *queue.Queue {
	t.Helper()
	addr := os.Getenv("HMO_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("integration test: set HMO_TEST_REDIS_ADDR")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	stream := "test:tmod:" + uuid.NewString()
	t.Cleanup(func() {
		_ = rdb.Del(context.Background(), stream, stream+":dead").Err()
		_ = rdb.Close()
	})
	return queue.New(rdb, stream, "tmods", &queue.Options{Block: 150 * time.Millisecond})
}

// With async moderation wired, Ingest persists the segment and returns
// immediately (verdict not yet resolved); the worker scans + flags afterwards.
func TestIngest_AsyncModeration(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repo := NewRepo(pool, nil)
	svc := NewService(repo, safety.NewRuleScanner(), safety.NewRepo(pool), nil, nil)
	q := testQueue(t)
	svc.SetAsyncModeration(q)
	go func() { _ = q.Run(ctx, "w1", svc.HandleModerationJob) }()

	seeker := mkAccount(t, pool, "Jai")
	listener := mkAccount(t, pool, "Meera")
	sessionID := mkSession(t, pool, seeker, listener)

	// Ingest a scam segment. Async path -> verdict comes back "allowed" (pending)
	// but the segment is persisted synchronously.
	seg, verdict, err := svc.Ingest(ctx, IngestInput{
		SessionID: sessionID, SpeakerID: &listener,
		Text: "send money to my upi to claim your guaranteed lottery prize", IsFinal: true,
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if verdict.Flagged {
		t.Errorf("async ingest should return a pending (unflagged) verdict, got %+v", verdict)
	}
	if seg.ID == uuid.Nil {
		t.Fatal("segment was not persisted synchronously")
	}

	// The worker flags it shortly after.
	var n int
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		_ = pool.QueryRow(ctx,
			`SELECT count(*) FROM moderation_flags WHERE session_id=$1 AND source='transcript'`,
			sessionID).Scan(&n)
		if n > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if n == 0 {
		t.Fatal("async worker never recorded a transcript flag")
	}
}
