package admin

import (
	"testing"
	"time"
)

func TestRateLimiterSweepEvictsStaleKeepsFresh(t *testing.T) {
	now := time.Now()
	l := &rateLimiter{hits: map[string][]time.Time{
		"stale":    {now.Add(-3 * time.Minute), now.Add(-2 * time.Minute)},
		"mixed":    {now.Add(-2 * time.Minute), now.Add(-10 * time.Second)},
		"fresh":    {now.Add(-time.Second)},
		"boundary": {now.Add(-time.Minute)}, // exactly at cutoff is outside the window, as in allow
	}, max: 3, window: time.Minute}
	defer l.stop()

	l.sweep(now)

	if _, ok := l.hits["stale"]; ok {
		t.Error("stale key was not evicted")
	}
	if _, ok := l.hits["boundary"]; ok {
		t.Error("key at the window cutoff was not evicted")
	}
	if got := len(l.hits["mixed"]); got != 2 {
		t.Errorf("mixed key has %d timestamps, want 2 (sweep must not rewrite live keys)", got)
	}
	if got := len(l.hits["fresh"]); got != 1 {
		t.Errorf("fresh key has %d timestamps, want 1", got)
	}
}

func TestRateLimiterJanitorRunsAndStops(t *testing.T) {
	l := &rateLimiter{hits: map[string][]time.Time{}, max: 3, window: 20 * time.Millisecond}
	defer l.stop()
	if !l.allow("1.2.3.4") { // starts the janitor lazily
		t.Fatal("first attempt should be allowed")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		l.mu.Lock()
		n := len(l.hits)
		l.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("janitor never evicted the stale key (%d keys left)", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	l.stop()
	l.stop() // idempotent
}
