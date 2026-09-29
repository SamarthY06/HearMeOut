package session

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// seedPool writes n online listeners straight into the matcher's Redis keys
// (one pipeline, so a 1000-listener pool is fast). gender(i) picks each
// listener's gender. Returns the ids in insertion order.
func seedPool(t *testing.T, rdb *redis.Client, n int, gender func(i int) string) []uuid.UUID {
	t.Helper()
	ctx := context.Background()
	now := time.Now().Unix()
	ids := make([]uuid.UUID, n)
	pipe := rdb.Pipeline()
	for i := range n {
		ids[i] = uuid.New()
		raw, err := json.Marshal(Prefs{Langs: []string{"en"}, Topics: []string{"stress"}, Gender: gender(i), Rating: 4, Sessions: i % 7, AvailAt: now - int64(i)})
		if err != nil {
			t.Fatal(err)
		}
		pipe.ZAdd(ctx, availableSetKey, redis.Z{Score: float64(now), Member: ids[i].String()})
		pipe.HSet(ctx, prefsHashKey, ids[i].String(), raw)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		t.Fatalf("seed pool: %v", err)
	}
	return ids
}

// countingMatcher returns a matcher whose onLoad hook sums HMGET batch sizes.
func countingMatcher(rdb *redis.Client) (*Matcher, *int) {
	m := NewMatcher(rdb)
	loaded := new(int)
	m.onLoad = func(n int) { *loaded += n }
	return m, loaded
}

func idSet(cands []Candidate) map[uuid.UUID]bool {
	s := make(map[uuid.UUID]bool, len(cands))
	for _, c := range cands {
		s[c.ID] = true
	}
	return s
}

func TestCandidatesFor_BoundsLargePool(t *testing.T) {
	_, rdb := testDeps(t)
	ctx := context.Background()
	ids := seedPool(t, rdb, 1000, func(i int) string {
		if i%2 == 0 {
			return "female"
		}
		return "male"
	})
	m, loaded := countingMatcher(rdb)
	blocked := ids[0] // female, forced in via include so it is definitely loaded
	seeker := ids[2]  // an online listener seeking: must never be offered to themselves
	req := MatchRequest{
		Langs:      []string{"en"},
		Topics:     []string{"stress"},
		GenderPref: "female",
		Exclude:    seeker,
		Blocked:    map[uuid.UUID]bool{blocked: true},
	}
	maxWave := MaxWaveSize(nil)
	bound := candidateSampleSize(maxWave)
	if bound != 400 {
		t.Fatalf("default sample bound = %d, want 400 (20 x largest wave 20)", bound)
	}

	cands, err := m.CandidatesFor(ctx, req, []uuid.UUID{blocked}, maxWave, time.Now().Unix())
	if err != nil {
		t.Fatalf("CandidatesFor: %v", err)
	}
	// ~50% of a 400 sample pass the gender filter (far above the 100 floor), so
	// no top-up runs: the load is the sample plus the one forced id.
	if *loaded > bound+1 {
		t.Errorf("loaded %d prefs, want <= %d (bounded)", *loaded, bound+1)
	}
	if len(cands) > bound+1 {
		t.Errorf("candidates = %d, want <= %d", len(cands), bound+1)
	}
	if idSet(cands)[seeker] {
		t.Error("the seeker must be excluded from their own candidates")
	}

	eligible := make([]Candidate, 0, len(cands))
	for _, c := range cands {
		if passesHardFilters(req, c) {
			eligible = append(eligible, c)
		}
	}
	order := SelectOrder(req, eligible, nil, time.Now().Unix(), 0, 7)
	if len(order) < candidateMinEligibleWaves*maxWave {
		t.Fatalf("eligible order = %d, want >= %d", len(order), candidateMinEligibleWaves*maxWave)
	}
	byID := map[uuid.UUID]Candidate{}
	for _, c := range cands {
		byID[c.ID] = c
	}
	for _, id := range order {
		if id == blocked {
			t.Error("a blocked listener must never be ordered")
		}
		if byID[id].Prefs.Gender != "female" {
			t.Errorf("gender filter violated: %s is %q", id, byID[id].Prefs.Gender)
		}
	}
}

func TestCandidatesFor_NarrowFilterTopsUpToFullPool(t *testing.T) {
	_, rdb := testDeps(t)
	ctx := context.Background()
	// Only 3 of 1000 listeners are female: a 400 sample would usually miss some,
	// so the top-up must find every one of them.
	female := map[int]bool{17: true, 503: true, 998: true}
	ids := seedPool(t, rdb, 1000, func(i int) string {
		if female[i] {
			return "female"
		}
		return "male"
	})
	m, loaded := countingMatcher(rdb)

	cands, err := m.CandidatesFor(ctx, MatchRequest{GenderPref: "female"}, nil, 0, time.Now().Unix())
	if err != nil {
		t.Fatalf("CandidatesFor: %v", err)
	}
	got := idSet(cands)
	for i := range female {
		if !got[ids[i]] {
			t.Errorf("eligible female listener %d missing after top-up", i)
		}
	}
	if *loaded != 1000 {
		t.Errorf("loaded %d, want the whole pool (1000) when the floor is unreachable", *loaded)
	}

	// No listener matches at all: the whole pool is loaded, so the caller can
	// still tell filtered_empty (relaxing gender would help) from no_listeners.
	*loaded = 0
	cands, err = m.CandidatesFor(ctx, MatchRequest{GenderPref: "nonbinary"}, nil, 0, time.Now().Unix())
	if err != nil {
		t.Fatalf("CandidatesFor: %v", err)
	}
	if len(cands) != 1000 || *loaded != 1000 {
		t.Errorf("zero-match filter: candidates=%d loaded=%d, want 1000/1000", len(cands), *loaded)
	}
}

func TestCandidatesFor_SmallPoolIsFullLoad(t *testing.T) {
	_, rdb := testDeps(t)
	ctx := context.Background()
	ids := seedPool(t, rdb, candidateFullLoadMax, func(int) string { return "male" })
	m, loaded := countingMatcher(rdb)

	full, err := m.Candidates(ctx, ids[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	*loaded = 0
	bounded, err := m.CandidatesFor(ctx, MatchRequest{Exclude: ids[0], GenderPref: "female"}, nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(full, bounded) {
		t.Error("a small pool must load exactly what Candidates loads, in the same order")
	}
	if *loaded != candidateFullLoadMax-1 {
		t.Errorf("loaded %d, want %d (everyone but the excluded seeker)", *loaded, candidateFullLoadMax-1)
	}
}

func TestCandidatesFor_PreferredAndAffinityAlwaysIncluded(t *testing.T) {
	_, rdb := testDeps(t)
	ctx := context.Background()
	ids := seedPool(t, rdb, 1000, func(int) string { return "female" })
	m := NewMatcher(rdb)
	preferred := ids[123]
	affinity := ids[777]
	offlineAffinity := uuid.New() // not in the pool: must not be conjured up

	req := MatchRequest{Affinity: map[uuid.UUID]bool{affinity: true, offlineAffinity: true}}
	// Each run draws a fresh 400-of-1000 sample, so across 30 runs both ids fall
	// outside the sample many times (each run misses a given id with p = 0.6).
	for run := range 30 {
		cands, err := m.CandidatesFor(ctx, req, []uuid.UUID{preferred}, 0, time.Now().Unix())
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		got := idSet(cands)
		if !got[preferred] {
			t.Fatalf("run %d: preferred listener not considered", run)
		}
		if !got[affinity] {
			t.Fatalf("run %d: online affinity listener not considered", run)
		}
		if got[offlineAffinity] {
			t.Fatalf("run %d: offline affinity listener must not be a candidate", run)
		}
		if len(cands) > candidateSampleSize(MaxWaveSize(nil))+2 {
			t.Fatalf("run %d: candidates = %d, over the bound", run, len(cands))
		}
	}
}

func TestPrefsCache_ParsesIdenticallyAndIsolatesCopies(t *testing.T) {
	m := NewMatcher(nil)
	p := Prefs{Langs: []string{"en", "hi"}, Topics: []string{"stress"}, Gender: "female", Rating: 4.5, Sessions: 3, Offered: 9, Accepted: 7, GhostCount: 1, AvailAt: 42}
	rawB, _ := json.Marshal(p)
	raw := string(rawB)

	var want Prefs
	if err := json.Unmarshal(rawB, &want); err != nil {
		t.Fatal(err)
	}
	first, ok := m.parsePrefs(raw) // miss
	if !ok || !reflect.DeepEqual(first, want) {
		t.Fatalf("miss parse = %+v, want %+v", first, want)
	}
	first.Langs[0] = "mutated"      // must not leak into the cache
	second, ok := m.parsePrefs(raw) // hit
	if !ok || !reflect.DeepEqual(second, want) {
		t.Fatalf("hit parse = %+v, want %+v", second, want)
	}
	if m.cache.size() != 1 {
		t.Errorf("cache size = %d, want 1", m.cache.size())
	}

	// Malformed JSON: not ok and never cached.
	if _, ok := m.parsePrefs("{bad"); ok {
		t.Error("malformed prefs must report !ok")
	}
	if m.cache.size() != 1 {
		t.Errorf("malformed JSON was cached (size %d)", m.cache.size())
	}

	// LRU eviction keeps the cache bounded.
	c := newPrefsCache(3)
	for i := range 10 {
		c.put(fmt.Sprintf(`{"n":%d}`, i), Prefs{Sessions: i})
	}
	if c.size() != 3 {
		t.Errorf("bounded cache size = %d, want 3", c.size())
	}
	if _, ok := c.get(`{"n":0}`); ok {
		t.Error("oldest entry should have been evicted")
	}
	if got, ok := c.get(`{"n":9}`); !ok || got.Sessions != 9 {
		t.Error("newest entry should be cached")
	}
}

func TestPrefsCache_ConcurrentUse(t *testing.T) {
	m := NewMatcher(nil)
	m.cache = newPrefsCache(16) // smaller than the key space so eviction races too
	const keys = 64
	raws := make([]string, keys)
	wants := make([]Prefs, keys)
	for i := range keys {
		p := Prefs{Langs: []string{"en", fmt.Sprint(i)}, Topics: []string{"t"}, Sessions: i, AvailAt: int64(i)}
		b, _ := json.Marshal(p)
		raws[i] = string(b)
		_ = json.Unmarshal(b, &wants[i])
	}
	var wg sync.WaitGroup
	errs := make(chan string, 32)
	for g := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 2000 {
				k := (g*7 + i) % keys
				got, ok := m.parsePrefs(raws[k])
				if !ok || !reflect.DeepEqual(got, wants[k]) {
					errs <- fmt.Sprintf("key %d: got %+v", k, got)
					return
				}
				got.Langs[0] = "scribble" // callers own their copy
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	if m.cache.size() > 16 {
		t.Errorf("cache grew past its cap: %d", m.cache.size())
	}
}

func TestAffinityListeners_CapsAndOrdersByRecency(t *testing.T) {
	pool, _ := testDeps(t)
	ctx := context.Background()
	repo := NewRepo(pool)
	seeker := makeAccount(t, pool, "seeker", "Quiet Lake 1")

	base := time.Now().Add(-100 * time.Hour)
	insert := func(listener uuid.UUID, reconnect bool, at time.Time) {
		t.Helper()
		if _, err := pool.Exec(ctx,
			`INSERT INTO outcomes (session_id, seeker_id, listener_id, would_reconnect, created_at) VALUES ($1,$2,$3,$4,$5)`,
			uuid.New(), seeker, listener, reconnect, at); err != nil {
			t.Fatalf("insert outcome: %v", err)
		}
	}
	// 60 reconnect-rated listeners; listener i last rated at base + i hours, so
	// the 50 most recent are indices 10..59.
	listeners := make([]uuid.UUID, 60)
	for i := range listeners {
		listeners[i] = makeAccount(t, pool, "listener", fmt.Sprintf("Soft Wind %d", i))
		insert(listeners[i], true, base.Add(time.Duration(i)*time.Hour))
	}
	// Listener 0 also has a much older duplicate (DISTINCT: counted once, by its
	// latest), and listener 5 a brand-new rating that pulls it into the top 50.
	insert(listeners[0], true, base.Add(-50*time.Hour))
	insert(listeners[5], true, base.Add(200*time.Hour))
	// Newest rows that were NOT would-reconnect must be ignored.
	for i := range 3 {
		other := makeAccount(t, pool, "listener", fmt.Sprintf("Loud Storm %d", i))
		insert(other, false, base.Add(300*time.Hour))
	}

	got, err := repo.AffinityListeners(ctx, seeker)
	if err != nil {
		t.Fatalf("AffinityListeners: %v", err)
	}
	if len(got) != 50 {
		t.Fatalf("affinity size = %d, want 50", len(got))
	}
	// Expected: listener 5 (newest) + 11..59 (the next 49 most recent).
	want := map[uuid.UUID]bool{listeners[5]: true}
	for i := 11; i < 60; i++ {
		want[listeners[i]] = true
	}
	if !reflect.DeepEqual(got, want) {
		var missing []int
		for i, id := range listeners {
			if want[id] && !got[id] {
				missing = append(missing, i)
			}
		}
		sort.Ints(missing)
		t.Errorf("affinity set is not the 50 most recent; missing indices %v", missing)
	}

	var n int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_indexes WHERE tablename='outcomes' AND indexname='idx_outcomes_affinity_recent'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Error("migration 0034 index idx_outcomes_affinity_recent is missing")
	}
}
