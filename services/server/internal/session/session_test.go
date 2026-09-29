package session

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// Integration tests; skipped unless HMO_TEST_DATABASE_URL and
// HMO_TEST_REDIS_ADDR are set.

func testDeps(t *testing.T) (*pgxpool.Pool, *redis.Client) {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	raddr := os.Getenv("HMO_TEST_REDIS_ADDR")
	if dsn == "" || raddr == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL and HMO_TEST_REDIS_ADDR")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE accounts, profiles, sessions RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: raddr})
	if err := rdb.FlushDB(ctx).Err(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	t.Cleanup(func() { pool.Close(); _ = rdb.Close() })
	return pool, rdb
}

// makeAccount inserts an account + profile and returns its id and alias.
func makeAccount(t *testing.T, pool *pgxpool.Pool, role, alias string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	// unique phone_hash per account
	hash := uuid.New()
	err := pool.QueryRow(ctx,
		`INSERT INTO accounts (phone_hash, role) VALUES ($1,$2) RETURNING id`,
		hash[:], role).Scan(&id)
	if err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO profiles (account_id, alias) VALUES ($1,$2)`, id, alias); err != nil {
		t.Fatalf("insert profile: %v", err)
	}
	// Listener-capable accounts get a verified listeners row so capability
	// checks (availability) pass in handler tests.
	if role == "listener" {
		if _, err := pool.Exec(ctx,
			`INSERT INTO listeners (account_id, bio, verification_status) VALUES ($1,'','verified')`, id); err != nil {
			t.Fatalf("insert listener: %v", err)
		}
	}
	return id
}

func TestRank_AffinityBoost(t *testing.T) {
	// Two equally-matched listeners (identical base score). The relationship-
	// continuity bonus deterministically lifts the one the seeker would reconnect
	// with above the seeded tie-break shuffle.
	a := uuid.New()
	b := uuid.New()
	cands := []Candidate{
		{ID: a, Prefs: Prefs{Langs: []string{"en"}, Topics: []string{"anxiety"}, Rating: 4, Sessions: 5}},
		{ID: b, Prefs: Prefs{Langs: []string{"en"}, Topics: []string{"anxiety"}, Rating: 4, Sessions: 5}},
	}
	req := MatchRequest{Langs: []string{"en"}, Topics: []string{"anxiety"}, Affinity: map[uuid.UUID]bool{b: true}}
	// Across several seeds, b (affinity) must always rank first despite equal base.
	for seed := int64(1); seed <= 5; seed++ {
		if got := Rank(req, cands, 100, seed); got[0] != b {
			t.Errorf("seed %d: want b first (reconnect boost), got %v", seed, got)
		}
	}
}

func TestMatcher_StickyPresence(t *testing.T) {
	_, rdb := testDeps(t)
	m := NewMatcher(rdb)
	ctx := context.Background()
	lid := uuid.New()
	now := int64(1_000_000)

	if err := m.SetAvailable(ctx, lid, Prefs{Langs: []string{"hi"}}, now); err != nil {
		t.Fatalf("SetAvailable: %v", err)
	}
	if ok, _ := m.IsAvailable(ctx, lid, now); !ok {
		t.Fatal("fresh listener should be available")
	}
	if cands, _ := m.Candidates(ctx, uuid.Nil, now); len(cands) != 1 {
		t.Fatalf("candidates = %d, want 1", len(cands))
	}

	// Long after any heartbeat, with no toggle-off: sticky presence keeps them
	// online everywhere (no TTL eviction).
	late := now + 10_000
	if ok, _ := m.IsAvailable(ctx, lid, late); !ok {
		t.Error("sticky listener should STILL be available without a heartbeat")
	}
	if cands, _ := m.Candidates(ctx, uuid.Nil, late); len(cands) != 1 {
		t.Errorf("sticky candidates = %d, want 1 (no TTL eviction)", len(cands))
	}

	// A heartbeat still reports present (updates the last-seen stamp for display).
	present, err := m.Heartbeat(ctx, lid, late)
	if err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if !present {
		t.Error("heartbeat should report still-present")
	}

	// Only an explicit toggle-off removes them.
	if err := m.SetUnavailable(ctx, lid); err != nil {
		t.Fatalf("SetUnavailable: %v", err)
	}
	if ok, _ := m.IsAvailable(ctx, lid, late); ok {
		t.Error("listener should be unavailable after toggle-off")
	}
}

func TestMatcher_HeartbeatOnlyRefreshesExisting(t *testing.T) {
	_, rdb := testDeps(t)
	m := NewMatcher(rdb)
	ctx := context.Background()
	lid := uuid.New()

	// Heartbeat for a non-member must NOT add them (XX), never resurrects.
	present, err := m.Heartbeat(ctx, lid, 1000)
	if err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if present {
		t.Error("heartbeat for a non-member must report not-present")
	}
	if ok, _ := m.IsAvailable(ctx, lid, 1000); ok {
		t.Error("non-member must not be added by a heartbeat")
	}
}

func TestMatcher_ClaimSemantics(t *testing.T) {
	_, rdb := testDeps(t)
	m := NewMatcher(rdb)
	ctx := context.Background()
	lid := uuid.New()

	if cands, _ := m.Candidates(ctx, uuid.Nil, time.Now().Unix()); len(cands) != 0 {
		t.Errorf("empty pool candidates = %d, want 0", len(cands))
	}
	if err := m.SetAvailable(ctx, lid, Prefs{Langs: []string{"hi"}, Topics: []string{"stress"}}, time.Now().Unix()); err != nil {
		t.Fatalf("SetAvailable: %v", err)
	}
	ok, _ := m.IsAvailable(ctx, lid, time.Now().Unix())
	if !ok {
		t.Fatal("expected listener available")
	}
	if err := m.Claim(ctx, lid); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	// claimed -> no longer available
	if err := m.Claim(ctx, lid); err != ErrNoListeners {
		t.Errorf("second claim = %v, want ErrNoListeners", err)
	}
}

func TestMatcher_RankPrefersBetterScore(t *testing.T) {
	_, rdb := testDeps(t)
	m := NewMatcher(rdb)
	ctx := context.Background()

	weak := uuid.New()   // shares language only
	strong := uuid.New() // shares language + topic
	if err := m.SetAvailable(ctx, weak, Prefs{Langs: []string{"hi"}, Topics: []string{"work"}}, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if err := m.SetAvailable(ctx, strong, Prefs{Langs: []string{"hi"}, Topics: []string{"anxiety"}}, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}

	cands, err := m.Candidates(ctx, uuid.Nil, time.Now().Unix())
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	ranked := Rank(MatchRequest{Langs: []string{"hi"}, Topics: []string{"anxiety"}}, cands, 1, 42)
	if len(ranked) == 0 || ranked[0] != strong {
		t.Errorf("top ranked = %v, want the higher-scoring listener %s", ranked, strong)
	}
}

// requestAndAccept runs the full offer/accept handshake and returns the live
// session result (the listener's view).
func requestAndAccept(t *testing.T, svc *Service, ctx context.Context, seeker, listener uuid.UUID, mode string, preferred *uuid.UUID) Result {
	t.Helper()
	rr, err := svc.Request(ctx, seeker, mode, "", nil, nil, preferred)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	return res
}

func TestSession_RequestEndReconnect(t *testing.T) {
	pool, rdb := testDeps(t)
	svc := NewService(NewRepo(pool), NewMatcher(rdb), nil, nil)
	// Pin the concurrent-chat cap to 1 so a single accepted chat fills the pool:
	// this test exercises the full-listener-not-matched and freed-on-end path
	// (the multi-chat cap behaviour has its own test in concurrency_test.go).
	svc.SetMaxConcurrentChats(1)
	ctx := context.Background()

	seeker := makeAccount(t, pool, "seeker", "Calm River 10")
	listener := makeAccount(t, pool, "listener", "Gentle Cloud 20")

	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}

	res := requestAndAccept(t, svc, ctx, seeker, listener, "chat", nil)
	if res.Session.ListenerID != listener {
		t.Errorf("matched listener = %s, want %s", res.Session.ListenerID, listener)
	}
	// The accepting listener's view of the counterpart is the seeker.
	if res.ListenerAlias != "Calm River 10" {
		t.Errorf("counterpart alias = %q, want Calm River 10", res.ListenerAlias)
	}
	if res.Session.Status != "active" {
		t.Errorf("status = %q, want active", res.Session.Status)
	}

	// listener now at the chat cap (1) -> a second seeker finds nobody
	seeker2 := makeAccount(t, pool, "seeker", "Quiet Maple 30")
	if _, err := svc.Request(ctx, seeker2, "chat", "", nil, nil, nil); err != ErrNoListeners {
		t.Errorf("second request = %v, want ErrNoListeners", err)
	}

	// end session -> listener returns to pool, duration computed
	ended, err := svc.End(ctx, seeker, res.Session.ID)
	if err != nil {
		t.Fatalf("End: %v", err)
	}
	if ended.Status != "ended" || ended.EndedAt == nil || ended.DurationSec == nil {
		t.Errorf("unexpected ended session: %+v", ended)
	}
	if ok, _ := svc.matcher.IsAvailable(ctx, listener, time.Now().Unix()); !ok {
		t.Error("listener should be available again after end")
	}

	// reconnect: seeker prefers the same listener
	res2 := requestAndAccept(t, svc, ctx, seeker, listener, "chat", &listener)
	if res2.Session.ListenerID != listener {
		t.Errorf("reconnect matched %s, want %s", res2.Session.ListenerID, listener)
	}

	// connections lists the listener for the seeker
	conns, err := svc.Connections(ctx, seeker, 20)
	if err != nil {
		t.Fatalf("Connections: %v", err)
	}
	if len(conns) != 1 || conns[0].ListenerID != listener {
		t.Errorf("connections = %+v, want one entry for %s", conns, listener)
	}
	if conns[0].SessionCount != 2 {
		t.Errorf("session count = %d, want 2", conns[0].SessionCount)
	}
}

// TestConnections_ExcludesAIListener verifies the AI companion (seeded system
// listener) never surfaces in the human "past listeners" connections list, even
// when the seeker has had AI sessions. Only the real human listener appears.
func TestConnections_ExcludesAIListener(t *testing.T) {
	pool, _ := testDeps(t)
	ctx := context.Background()
	repo := NewRepo(pool)

	seeker := makeAccount(t, pool, "seeker", "Seeker")
	human := makeAccount(t, pool, "listener", "RealHuman")

	// One human session.
	if _, err := pool.Exec(ctx,
		`INSERT INTO sessions (seeker_id, listener_id, mode, status) VALUES ($1,$2,'chat','ended')`,
		seeker, human); err != nil {
		t.Fatalf("insert human session: %v", err)
	}
	// Two AI-companion sessions (via the same path production uses).
	if _, _, err := repo.CreateAISession(ctx, seeker, uuid.Nil); err != nil {
		t.Fatalf("create ai session: %v", err)
	}
	if _, _, err := repo.CreateAISession(ctx, seeker, uuid.Nil); err != nil {
		t.Fatalf("create ai session 2: %v", err)
	}

	conns, err := repo.Connections(ctx, seeker, 20)
	if err != nil {
		t.Fatalf("Connections: %v", err)
	}
	if len(conns) != 1 {
		t.Fatalf("connections = %+v, want exactly 1 (human only, AI excluded)", conns)
	}
	if conns[0].ListenerID != human {
		t.Errorf("connection listener = %s, want human %s", conns[0].ListenerID, human)
	}
	if conns[0].ListenerID == aiListenerID {
		t.Error("AI listener leaked into human connections list")
	}
}

// TestConnections_BothRoles proves the unified endpoint returns conversations
// from BOTH sides: the seeker sees the listener (as_listener false) and the
// listener sees the seeker (as_listener true), each with a live session_id while
// the thread is active. AI threads and never_match pairs are excluded on both
// sides.
func TestConnections_BothRoles(t *testing.T) {
	pool, _ := testDeps(t)
	ctx := context.Background()
	repo := NewRepo(pool)

	seeker := makeAccount(t, pool, "seeker", "Calm Seeker")
	listener := makeAccount(t, pool, "listener", "Kind Listener")

	// One ACTIVE human chat thread between them.
	var activeID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO sessions (seeker_id, listener_id, mode, status)
		 VALUES ($1,$2,'chat','active') RETURNING id`,
		seeker, listener).Scan(&activeID); err != nil {
		t.Fatalf("insert active session: %v", err)
	}

	// An AI thread for the seeker (must not surface as a human connection).
	if _, _, err := repo.CreateAISession(ctx, seeker, uuid.Nil); err != nil {
		t.Fatalf("create ai session: %v", err)
	}

	// A blocked (never_match) pair the listener also talked to must be excluded
	// from BOTH accounts' views. Store canonically (a_id < b_id).
	blockedSeeker := makeAccount(t, pool, "seeker", "Blocked Seeker")
	if _, err := pool.Exec(ctx,
		`INSERT INTO sessions (seeker_id, listener_id, mode, status)
		 VALUES ($1,$2,'chat','ended')`,
		blockedSeeker, listener); err != nil {
		t.Fatalf("insert blocked session: %v", err)
	}
	a, b := blockedSeeker, listener
	if b.String() < a.String() {
		a, b = b, a
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO never_match (a_id, b_id, reason) VALUES ($1,$2,'test')`, a, b); err != nil {
		t.Fatalf("insert never_match: %v", err)
	}

	// Seeker's view: the listener appears, as_listener=false, live session_id.
	seekerConns, err := repo.Connections(ctx, seeker, 20)
	if err != nil {
		t.Fatalf("seeker Connections: %v", err)
	}
	if len(seekerConns) != 1 {
		t.Fatalf("seeker connections = %+v, want exactly 1 (listener; AI excluded)", seekerConns)
	}
	sc := seekerConns[0]
	if sc.ListenerID != listener {
		t.Errorf("seeker peer = %s, want listener %s", sc.ListenerID, listener)
	}
	if sc.AsListener {
		t.Error("seeker-side row should have as_listener=false")
	}
	if sc.SessionID != activeID.String() {
		t.Errorf("seeker session_id = %q, want active thread %s", sc.SessionID, activeID)
	}

	// Listener's view: the seeker appears, as_listener=true, live session_id. The
	// blocked seeker (never_match) is excluded.
	listenerConns, err := repo.Connections(ctx, listener, 20)
	if err != nil {
		t.Fatalf("listener Connections: %v", err)
	}
	if len(listenerConns) != 1 {
		t.Fatalf("listener connections = %+v, want exactly 1 (seeker; blocked excluded)", listenerConns)
	}
	lc := listenerConns[0]
	if lc.ListenerID != seeker {
		t.Errorf("listener peer = %s, want seeker %s", lc.ListenerID, seeker)
	}
	if lc.ListenerAlias != "Calm Seeker" {
		t.Errorf("listener peer alias = %q, want Calm Seeker", lc.ListenerAlias)
	}
	if !lc.AsListener {
		t.Error("listener-side row should have as_listener=true")
	}
	if lc.SessionID != activeID.String() {
		t.Errorf("listener session_id = %q, want active thread %s", lc.SessionID, activeID)
	}
	for _, c := range listenerConns {
		if c.ListenerID == blockedSeeker {
			t.Error("never_match blocked seeker leaked into listener connections")
		}
	}
}

// capturePub records publishes. Guarded by a mutex because a wave's offers are
// published concurrently.
type capturePub struct {
	mu       sync.Mutex
	channels []string
	datas    [][]byte
}

func (c *capturePub) Publish(_ context.Context, channel string, data json.RawMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.channels = append(c.channels, channel)
	c.datas = append(c.datas, data)
	return nil
}

func TestSession_NotifiesListenerOnMatch(t *testing.T) {
	pool, rdb := testDeps(t)
	pub := &capturePub{}
	svc := NewService(NewRepo(pool), NewMatcher(rdb), nil, pub)
	ctx := context.Background()

	seeker := makeAccount(t, pool, "seeker", "Calm River 10")
	listener := makeAccount(t, pool, "listener", "Gentle Cloud 20")
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}
	// SetAvailability now broadcasts a "presence" event on presence:listeners
	// (sticky-presence going online). This test only asserts the offer/match
	// publishes, so drop anything captured before the request.
	pub.channels = nil
	pub.datas = nil

	// Request -> the listener gets an offer on their user channel.
	rr, err := svc.Request(ctx, seeker, "call", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if len(pub.channels) != 1 || pub.channels[0] != "user:"+listener.String() {
		t.Fatalf("offer channels = %v, want [user:%s]", pub.channels, listener)
	}
	var offer map[string]any
	if err := json.Unmarshal(pub.datas[0], &offer); err != nil {
		t.Fatalf("unmarshal offer: %v", err)
	}
	if offer["type"] != "session.offered" || offer["mode"] != "call" {
		t.Errorf("offer = %v, want session.offered/call", offer)
	}
	if offer["requestId"] != rr.RequestID {
		t.Errorf("offer requestId = %v, want %s", offer["requestId"], rr.RequestID)
	}
	if offer["seekerAlias"] != "Calm River 10" {
		t.Errorf("seekerAlias = %v, want Calm River 10", offer["seekerAlias"])
	}

	// Accept -> the seeker gets session.matched on their user channel.
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if len(pub.channels) != 2 || pub.channels[1] != "user:"+seeker.String() {
		t.Fatalf("matched channels = %v, want second publish to user:%s", pub.channels, seeker)
	}
	var matched map[string]any
	if err := json.Unmarshal(pub.datas[1], &matched); err != nil {
		t.Fatalf("unmarshal matched: %v", err)
	}
	if matched["type"] != "session.matched" || matched["mode"] != "call" {
		t.Errorf("event = %v, want session.matched/call", matched)
	}
	if matched["sessionId"] != res.Session.ID.String() {
		t.Errorf("event sessionId = %v, want %s", matched["sessionId"], res.Session.ID)
	}
	if matched["listenerAlias"] != "Gentle Cloud 20" {
		t.Errorf("listenerAlias = %v, want Gentle Cloud 20", matched["listenerAlias"])
	}
}

func TestSession_GetResume(t *testing.T) {
	pool, rdb := testDeps(t)
	svc := NewService(NewRepo(pool), NewMatcher(rdb), nil, nil)
	ctx := context.Background()

	seeker := makeAccount(t, pool, "seeker", "Calm River 10")
	listener := makeAccount(t, pool, "listener", "Gentle Cloud 20")
	_ = svc.SetAvailability(ctx, listener, true)
	res := requestAndAccept(t, svc, ctx, seeker, listener, "chat", nil)

	// seeker sees the listener's alias
	got, err := svc.Get(ctx, seeker, res.Session.ID)
	if err != nil {
		t.Fatalf("Get(seeker): %v", err)
	}
	if got.ListenerAlias != "Gentle Cloud 20" {
		t.Errorf("seeker view alias = %q, want Gentle Cloud 20", got.ListenerAlias)
	}
	// listener sees the seeker's alias (counterpart)
	gotL, err := svc.Get(ctx, listener, res.Session.ID)
	if err != nil {
		t.Fatalf("Get(listener): %v", err)
	}
	if gotL.ListenerAlias != "Calm River 10" {
		t.Errorf("listener view counterpart alias = %q, want Calm River 10", gotL.ListenerAlias)
	}
	// a stranger is forbidden
	stranger := makeAccount(t, pool, "seeker", "Nosy Otter 99")
	if _, err := svc.Get(ctx, stranger, res.Session.ID); err != ErrForbidden {
		t.Errorf("stranger Get = %v, want ErrForbidden", err)
	}
}

func TestSession_EndForbidden(t *testing.T) {
	pool, rdb := testDeps(t)
	svc := NewService(NewRepo(pool), NewMatcher(rdb), nil, nil)
	ctx := context.Background()

	seeker := makeAccount(t, pool, "seeker", "A B 11")
	listener := makeAccount(t, pool, "listener", "C D 22")
	stranger := makeAccount(t, pool, "seeker", "E F 33")
	_ = svc.SetAvailability(ctx, listener, true)

	res := requestAndAccept(t, svc, ctx, seeker, listener, "chat", nil)
	if _, err := svc.End(ctx, stranger, res.Session.ID); err != ErrForbidden {
		t.Errorf("stranger End = %v, want ErrForbidden", err)
	}
}

func TestSession_InvalidMode(t *testing.T) {
	pool, rdb := testDeps(t)
	svc := NewService(NewRepo(pool), NewMatcher(rdb), nil, nil)
	if _, err := svc.Request(context.Background(), uuid.New(), "video", "", nil, nil, nil); err != ErrInvalidMode {
		t.Errorf("invalid mode = %v, want ErrInvalidMode", err)
	}
}
