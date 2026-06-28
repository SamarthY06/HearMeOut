package calls

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type fakeMetrics struct {
	setups   []float64
	jitters  []float64
	losses   []float64
	iceOK    int
	iceFail  int
	nonRelay int
}

func (f *fakeMetrics) ObserveCallSetup(ms float64) { f.setups = append(f.setups, ms) }
func (f *fakeMetrics) ObserveJitter(ms float64)    { f.jitters = append(f.jitters, ms) }
func (f *fakeMetrics) ObserveLoss(pct float64)     { f.losses = append(f.losses, pct) }
func (f *fakeMetrics) IncICE(ok bool) {
	if ok {
		f.iceOK++
	} else {
		f.iceFail++
	}
}
func (f *fakeMetrics) IncNonRelay() { f.nonRelay++ }

type fakeEngager struct{ calls [][2]uuid.UUID }

func (f *fakeEngager) MarkEngaged(_ context.Context, sessionID, accountID uuid.UUID) {
	f.calls = append(f.calls, [2]uuid.UUID{sessionID, accountID})
}

// A connected call must mark the LISTENER engaged (not whoever reported it), so
// the listener_id-guarded MarkEngaged actually flips engagement.
func TestTelemetry_MarksEngagementOnConnect(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	eng := &fakeEngager{}
	tel := NewTelemetry(lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil), rdb, &fakeMetrics{}, nil)
	tel.SetEngagement(eng)
	ctx := context.Background()
	sid := uuid.New()

	// The seeker reports a connected call -> engagement is marked for the LISTENER.
	if err := tel.Record(ctx, sid, seeker, CallStats{IceState: "connected"}); err != nil {
		t.Fatalf("record: %v", err)
	}
	if len(eng.calls) != 1 || eng.calls[0] != [2]uuid.UUID{sid, listener} {
		t.Fatalf("engage calls = %v, want one call (sid, listener)", eng.calls)
	}

	// A still-connecting report must NOT mark engagement.
	eng.calls = nil
	if err := tel.Record(ctx, sid, seeker, CallStats{IceState: "checking"}); err != nil {
		t.Fatalf("record: %v", err)
	}
	if len(eng.calls) != 0 {
		t.Errorf("non-connected state should not engage, got %v", eng.calls)
	}
}

func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("HMO_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("integration test: set HMO_TEST_REDIS_ADDR")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	if err := rdb.FlushDB(context.Background()).Err(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func TestTelemetry_RecordStoresAndMeters(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	m := &fakeMetrics{}
	tel := NewTelemetry(lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil), rdb, m, nil)
	ctx := context.Background()
	sid := uuid.New()

	stats := CallStats{
		SetupMs:                   1840,
		IceState:                  "connected",
		SelectedCandidatePairType: "relay/relay",
		JitterMs:                  18,
		PacketsLostPct:            0.4,
		RttMs:                     62,
	}
	if err := tel.Record(ctx, sid, seeker, stats); err != nil {
		t.Fatalf("Record: %v", err)
	}

	// stored in Redis
	raw, err := rdb.Get(ctx, statsKey(sid)).Result()
	if err != nil {
		t.Fatalf("redis get: %v", err)
	}
	var got CallStats
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.SetupMs != 1840 || got.IceState != "connected" {
		t.Errorf("stored stats mismatch: %+v", got)
	}
	// metrics fed
	if len(m.setups) != 1 || m.setups[0] != 1840 {
		t.Errorf("setup metric = %v, want [1840]", m.setups)
	}
	if m.iceOK != 1 || m.iceFail != 0 {
		t.Errorf("ice ok/fail = %d/%d, want 1/0", m.iceOK, m.iceFail)
	}
	if m.nonRelay != 0 {
		t.Errorf("nonRelay = %d, want 0 for relay/relay", m.nonRelay)
	}
}

func TestTelemetry_NonRelayFlagged(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	m := &fakeMetrics{}
	tel := NewTelemetry(lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil), rdb, m, nil)
	err := tel.Record(context.Background(), uuid.New(), listener, CallStats{
		IceState: "failed", SelectedCandidatePairType: "host/srflx",
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if m.iceFail != 1 {
		t.Errorf("iceFail = %d, want 1", m.iceFail)
	}
	if m.nonRelay != 1 {
		t.Errorf("nonRelay = %d, want 1 for host/srflx", m.nonRelay)
	}
}

func TestTelemetry_NonMemberRejected(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	tel := NewTelemetry(lookupOf(SessionInfo{Seeker: seeker, Listener: listener, Mode: "call", Status: "active"}, nil), rdb, &fakeMetrics{}, nil)
	if err := tel.Record(context.Background(), uuid.New(), uuid.New(), CallStats{}); err != ErrNotMember {
		t.Errorf("err = %v, want ErrNotMember", err)
	}
}
