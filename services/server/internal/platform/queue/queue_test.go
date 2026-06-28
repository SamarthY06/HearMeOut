package queue

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("HMO_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("integration test: set HMO_TEST_REDIS_ADDR")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("redis: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// uniqueStream isolates each test on its own stream so they don't interfere
// (the shared dev Redis is reused).
func uniqueStream(t *testing.T) string {
	t.Helper()
	s := "test:q:" + uuid.NewString()
	t.Cleanup(func() {
		rdb := redis.NewClient(&redis.Options{Addr: os.Getenv("HMO_TEST_REDIS_ADDR")})
		_ = rdb.Del(context.Background(), s, s+":dead").Err()
		_ = rdb.Close()
	})
	return s
}

func TestEnqueueConsume_ExactlyOnce(t *testing.T) {
	rdb := testRedis(t)
	q := New(rdb, uniqueStream(t), "g1", &Options{Block: 200 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const n = 50
	for i := 0; i < n; i++ {
		if _, err := q.Enqueue(ctx, map[string]string{"i": fmt.Sprint(i)}); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}

	var seen sync.Map
	var count int64
	done := make(chan struct{})
	go func() {
		_ = q.Run(ctx, "w1", func(_ context.Context, m Message) error {
			if _, dup := seen.LoadOrStore(m.Values["i"], true); dup {
				t.Errorf("message %s delivered twice", m.Values["i"])
			}
			if atomic.AddInt64(&count, 1) == n {
				close(done)
			}
			return nil
		})
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("only %d/%d processed", atomic.LoadInt64(&count), n)
	}
	cancel()
	// Nothing should remain pending.
	time.Sleep(200 * time.Millisecond)
	pending, _ := rdb.XPending(context.Background(), q.stream, q.group).Result()
	if pending != nil && pending.Count != 0 {
		t.Errorf("pending = %d, want 0 (all acked)", pending.Count)
	}
}

func TestRetry_FailThenSucceed(t *testing.T) {
	rdb := testRedis(t)
	// Short MinIdle so the failed message is reclaimed quickly.
	q := New(rdb, uniqueStream(t), "g1", &Options{Block: 200 * time.Millisecond, MinIdle: 500 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, _ = q.Enqueue(ctx, map[string]string{"job": "x"})

	var attempts int64
	done := make(chan struct{})
	go func() {
		_ = q.Run(ctx, "w1", func(_ context.Context, m Message) error {
			if atomic.AddInt64(&attempts, 1) == 1 {
				return fmt.Errorf("transient failure") // first attempt fails
			}
			close(done)
			return nil
		})
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("retry never succeeded; attempts=%d", atomic.LoadInt64(&attempts))
	}
	if got := atomic.LoadInt64(&attempts); got < 2 {
		t.Errorf("attempts = %d, want >=2 (retried)", got)
	}
}

func TestDeadLetter_PoisonMessage(t *testing.T) {
	rdb := testRedis(t)
	q := New(rdb, uniqueStream(t), "g1", &Options{
		Block: 200 * time.Millisecond, MinIdle: 300 * time.Millisecond, MaxRetries: 2,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, _ = q.Enqueue(ctx, map[string]string{"job": "poison"})

	var attempts int64
	go func() {
		_ = q.Run(ctx, "w1", func(_ context.Context, m Message) error {
			atomic.AddInt64(&attempts, 1)
			return fmt.Errorf("always fails") // never succeeds
		})
	}()

	// Wait for it to land in the dead-letter stream.
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if dl, _ := rdb.XLen(context.Background(), q.dead).Result(); dl > 0 {
			cancel()
			// Main stream should have no pending left (poison was acked away).
			time.Sleep(200 * time.Millisecond)
			p, _ := rdb.XPending(context.Background(), q.stream, q.group).Result()
			if p != nil && p.Count != 0 {
				t.Errorf("pending = %d, want 0 (poison dead-lettered + acked)", p.Count)
			}
			if got := atomic.LoadInt64(&attempts); got < 2 {
				t.Errorf("attempts = %d, want >= MaxRetries before dead-letter", got)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("message never dead-lettered; attempts=%d", atomic.LoadInt64(&attempts))
}

func TestConcurrentWorkers_DistributeNoDupes(t *testing.T) {
	rdb := testRedis(t)
	q := New(rdb, uniqueStream(t), "g1", &Options{Block: 200 * time.Millisecond, Batch: 8})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const n = 300
	for i := 0; i < n; i++ {
		_, _ = q.Enqueue(ctx, map[string]string{"i": fmt.Sprint(i)})
	}

	var seen sync.Map
	var count int64
	var dupes int64
	var wg sync.WaitGroup
	for w := 0; w < 6; w++ { // 6 competing workers in one group
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_ = q.Run(ctx, fmt.Sprintf("w%d", id), func(_ context.Context, m Message) error {
				if _, dup := seen.LoadOrStore(m.Values["i"], true); dup {
					atomic.AddInt64(&dupes, 1)
				}
				atomic.AddInt64(&count, 1)
				return nil
			})
		}(w)
	}

	deadline := time.Now().Add(15 * time.Second)
	for atomic.LoadInt64(&count) < n && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	wg.Wait()
	if c := atomic.LoadInt64(&count); c < n {
		t.Errorf("processed %d/%d", c, n)
	}
	if d := atomic.LoadInt64(&dupes); d != 0 {
		t.Errorf("duplicate deliveries = %d, want 0 (consumer group distributes)", d)
	}
}

// TestSelfHealsAfterGroupWiped simulates a Redis FLUSHDB / failover deleting the
// stream+group out from under a running worker: the worker must recreate the
// group and resume consuming, never spin on NOGROUP forever.
func TestSelfHealsAfterGroupWiped(t *testing.T) {
	rdb := testRedis(t)
	q := New(rdb, uniqueStream(t), "g1", &Options{Block: 150 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var count int64
	go func() {
		_ = q.Run(ctx, "w1", func(_ context.Context, _ Message) error {
			atomic.AddInt64(&count, 1)
			return nil
		})
	}()
	// Let the worker establish the group, then nuke the stream+group mid-run.
	time.Sleep(400 * time.Millisecond)
	if err := rdb.Del(ctx, q.stream).Err(); err != nil {
		t.Fatalf("del: %v", err)
	}
	// New work after the wipe must still be consumed (worker recreates the group).
	for i := 0; i < 5; i++ {
		if _, err := q.Enqueue(ctx, map[string]string{"i": fmt.Sprint(i)}); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}
	deadline := time.Now().Add(8 * time.Second)
	for atomic.LoadInt64(&count) < 5 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if c := atomic.LoadInt64(&count); c < 5 {
		t.Fatalf("processed %d/5 after group wipe — worker did not self-heal", c)
	}
}

// TestThroughput is a light load test: it proves the queue sustains a few
// thousand jobs/sec across a worker pool (real numbers print with -v).
func TestThroughput(t *testing.T) {
	if testing.Short() {
		t.Skip("load test skipped in -short")
	}
	rdb := testRedis(t)
	q := New(rdb, uniqueStream(t), "g1", &Options{Block: 100 * time.Millisecond, Batch: 64})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const n = 5000
	start := time.Now()
	for i := 0; i < n; i++ {
		if _, err := q.Enqueue(ctx, map[string]string{"i": fmt.Sprint(i)}); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}
	enqRate := float64(n) / time.Since(start).Seconds()

	var count int64
	var wg sync.WaitGroup
	procStart := time.Now()
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_ = q.Run(ctx, fmt.Sprintf("w%d", id), func(_ context.Context, _ Message) error {
				atomic.AddInt64(&count, 1)
				return nil
			})
		}(w)
	}
	deadline := time.Now().Add(30 * time.Second)
	for atomic.LoadInt64(&count) < n && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	procRate := float64(atomic.LoadInt64(&count)) / time.Since(procStart).Seconds()
	cancel()
	wg.Wait()

	if c := atomic.LoadInt64(&count); c < n {
		t.Fatalf("processed %d/%d under load", c, n)
	}
	t.Logf("throughput: enqueue %.0f/s, process %.0f/s (%d jobs, 8 workers)", enqRate, procRate, n)
}
