package session

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Audit #9: a wave publishes exactly one offer to each reserved listener (now
// concurrently) and bumps each listener's offered_count exactly once (now one
// batched statement).
func TestDispatchWave_OneOfferAndOneCountPerListener(t *testing.T) {
	pool, rdb := testDeps(t)
	pub := &capturePub{}
	svc := NewService(NewRepo(pool), NewMatcher(rdb), nil, pub)
	ctx := context.Background()

	seeker := makeAccount(t, pool, "seeker", "Wave Seeker")
	var listeners []uuid.UUID
	for i := 0; i < 5; i++ {
		l := makeAccount(t, pool, "listener", fmt.Sprintf("Wave Listener %d", i))
		if err := svc.SetAvailability(ctx, l, true); err != nil {
			t.Fatalf("availability: %v", err)
		}
		listeners = append(listeners, l)
	}
	if _, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil); err != nil {
		t.Fatalf("request: %v", err)
	}

	pub.mu.Lock()
	offers := map[string]int{}
	for i, ch := range pub.channels {
		var ev map[string]any
		_ = json.Unmarshal(pub.datas[i], &ev)
		if ev["type"] == "session.offered" {
			offers[ch]++
		}
	}
	pub.mu.Unlock()
	if len(offers) != 5 {
		t.Fatalf("offered channels = %d, want 5 (one per listener): %v", len(offers), offers)
	}
	for ch, n := range offers {
		if n != 1 {
			t.Fatalf("channel %s got %d offers, want exactly 1", ch, n)
		}
	}
	for _, l := range listeners {
		var c int
		_ = pool.QueryRow(ctx, `SELECT offered_count FROM listeners WHERE account_id=$1`, l).Scan(&c)
		if c != 1 {
			t.Fatalf("listener %s offered_count = %d, want 1", l, c)
		}
	}
}

// Audit #11: the sweeper's batched read stays aligned with the requested ids,
// maps missing records to nil, and works across the batch boundary.
func TestReqStore_GetManyAligned(t *testing.T) {
	_, rdb := testDeps(t)
	st := newReqStore(rdb)
	ctx := context.Background()

	const total = 1203 // crosses two 500-key MGET batches
	ids := make([]string, total)
	for i := range ids {
		ids[i] = fmt.Sprintf("req-%04d", i)
		if i%3 == 0 {
			continue // every third one is missing
		}
		if err := st.save(ctx, &matchReq{ID: ids[i], Status: "searching", Deadline: time.Now().Add(time.Minute).Unix()}); err != nil {
			t.Fatalf("save: %v", err)
		}
	}
	got, err := st.getMany(ctx, ids)
	if err != nil {
		t.Fatalf("getMany: %v", err)
	}
	if len(got) != total {
		t.Fatalf("len = %d, want %d", len(got), total)
	}
	for i, r := range got {
		if i%3 == 0 {
			if r != nil {
				t.Fatalf("idx %d: want nil for a missing record", i)
			}
			continue
		}
		if r == nil || r.ID != ids[i] {
			t.Fatalf("idx %d: got %+v, want id %s", i, r, ids[i])
		}
	}
}
