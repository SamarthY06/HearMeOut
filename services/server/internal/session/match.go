// Package session implements listener presence, seeker<->listener matching,
// and the session lifecycle.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"sort"
	"strconv"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// ErrNoListeners is returned when no listener is currently available.
var ErrNoListeners = errors.New("session: no listeners available")

// defaultPresenceTTL bounds how long a listener stays "available" without a
// heartbeat. A missed heartbeat (app killed/backgrounded/offline) drops them
// from the pool within this window so seekers never match a dead listener.
const defaultPresenceTTL int64 = 45

const (
	// availableSetKey is a ZSET of listener id -> last-heartbeat unix seconds.
	// "Available" = a member whose score is within presenceTTL of now.
	availableSetKey = "listeners:available"
	prefsHashKey    = "listeners:prefs"
	// offerHoldPrefix reserves a listener while an offer is outstanding so two
	// concurrent requests never offer the same listener at once. Key:
	// offer_hold:<listenerID> -> requestID, with a short TTL that auto-releases
	// if the listener's app dies before answering.
	offerHoldPrefix = "offer_hold:"
)

// Prefs is a listener's matchable attributes, denormalised into Redis alongside
// availability so ranking never has to touch Postgres on the hot path.
type Prefs struct {
	Langs    []string `json:"l"`
	Topics   []string `json:"t"`
	Gender   string   `json:"g,omitempty"` // female|male|nonbinary|undisclosed
	Rating   float64  `json:"r,omitempty"` // aggregate 0..5
	Sessions int      `json:"n,omitempty"` // total completed sessions
	AvailAt  int64    `json:"a,omitempty"` // unix seconds they went available (fairness)
}

// MatchRequest captures what a seeker is looking for this session.
type MatchRequest struct {
	Langs      []string           // seeker's languages
	Topics     []string           // topics they want to talk about
	GenderPref string             // "" / "any" = no preference; else a hard filter
	Exclude    uuid.UUID          // never match the seeker to themselves
	Affinity   map[uuid.UUID]bool // listeners this seeker would reconnect with (boost)
	Blocked    map[uuid.UUID]bool // listeners hidden from this seeker (hard exclude)
}

// Candidate is an available listener with their denormalised prefs.
type Candidate struct {
	ID    uuid.UUID
	Prefs Prefs
}

// Scoring weights (sum to 1.0). Topic fit dominates; fairness and quality keep
// load spread and steer distress toward proven listeners. Acceptance-likelihood
// and per-seeker affinity are added in a later phase once feedback data exists.
const (
	wTopic = 0.40
	wLang  = 0.15
	wQual  = 0.20
	wExp   = 0.10
	wFair  = 0.15

	qualityPrior   = 0.7   // unrated listeners get a neutral 3.5/5 prior
	fairnessCapSec = 600.0 // 10 min idle = max fairness boost
	expCapSessions = 50.0  // diminishing returns past ~50 sessions
	affinityBonus  = 0.30  // additive boost for a would-reconnect listener
)

// Matcher manages the pool of available listeners in Redis, indexed by their
// languages/topics/gender so seekers can be ranked by preference. Presence is a
// heartbeat-scored ZSET: a listener is only matchable while their last heartbeat
// is within presenceTTL.
type Matcher struct {
	rdb         redis.UniversalClient
	presenceTTL int64 // seconds
}

// NewMatcher builds a Matcher with the default presence TTL.
func NewMatcher(rdb redis.UniversalClient) *Matcher {
	return &Matcher{rdb: rdb, presenceTTL: defaultPresenceTTL}
}

// SetPresenceTTL overrides how long a listener stays available without a
// heartbeat (0 keeps the default).
func (m *Matcher) SetPresenceTTL(sec int64) {
	if sec > 0 {
		m.presenceTTL = sec
	}
}

// cutoff is the oldest heartbeat score still considered "present".
func (m *Matcher) cutoff(now int64) int64 { return now - m.presenceTTL }

// SetAvailable adds a listener to the pool with their match attributes. A zero
// AvailAt is stamped with the current time so fairness can favour whoever has
// waited longest.
func (m *Matcher) SetAvailable(ctx context.Context, listenerID uuid.UUID, p Prefs, now int64) error {
	if p.AvailAt == 0 {
		p.AvailAt = now
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	pipe := m.rdb.TxPipeline()
	pipe.ZAdd(ctx, availableSetKey, redis.Z{Score: float64(now), Member: listenerID.String()})
	pipe.HSet(ctx, prefsHashKey, listenerID.String(), raw)
	_, err = pipe.Exec(ctx)
	return err
}

// SetUnavailable removes a listener from the pool.
func (m *Matcher) SetUnavailable(ctx context.Context, listenerID uuid.UUID) error {
	pipe := m.rdb.TxPipeline()
	pipe.ZRem(ctx, availableSetKey, listenerID.String())
	pipe.HDel(ctx, prefsHashKey, listenerID.String())
	_, err := pipe.Exec(ctx)
	return err
}

// Heartbeat refreshes a listener's presence to `now`, but only if they are
// already in the pool (XX) and only forward in time (GT) — so a stray heartbeat
// never resurrects someone who toggled off or is mid-session. Returns whether
// they are still present (false => the client should re-go-online).
func (m *Matcher) Heartbeat(ctx context.Context, listenerID uuid.UUID, now int64) (bool, error) {
	added, err := m.rdb.ZAddArgs(ctx, availableSetKey, redis.ZAddArgs{
		XX:      true,
		GT:      true,
		Ch:      true,
		Members: []redis.Z{{Score: float64(now), Member: listenerID.String()}},
	}).Result()
	if err != nil {
		return false, err
	}
	if added > 0 {
		return true, nil // score updated -> present
	}
	// Ch counts changed elements; 0 can mean "present but same second" too, so
	// confirm membership + freshness explicitly.
	score, err := m.rdb.ZScore(ctx, availableSetKey, listenerID.String()).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return int64(score) > m.cutoff(now), nil
}

// PruneStale drops listeners whose last heartbeat is older than the cutoff
// (their app died/backgrounded). Folded into the periodic sweeper.
func (m *Matcher) PruneStale(ctx context.Context, now int64) error {
	cutoff := m.cutoff(now)
	stale, err := m.rdb.ZRangeByScore(ctx, availableSetKey, &redis.ZRangeBy{
		Min: "0", Max: strconv.FormatInt(cutoff, 10),
	}).Result()
	if err != nil || len(stale) == 0 {
		return err
	}
	pipe := m.rdb.TxPipeline()
	args := make([]interface{}, len(stale))
	for i, id := range stale {
		args[i] = id
	}
	pipe.ZRem(ctx, availableSetKey, args...)
	pipe.HDel(ctx, prefsHashKey, stale...)
	_, err = pipe.Exec(ctx)
	return err
}

// IsAvailable reports whether a listener is present (heartbeat within TTL).
func (m *Matcher) IsAvailable(ctx context.Context, listenerID uuid.UUID, now int64) (bool, error) {
	score, err := m.rdb.ZScore(ctx, availableSetKey, listenerID.String()).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return int64(score) > m.cutoff(now), nil
}

// AvailableIDs returns currently-present listener ids (heartbeat within TTL), for
// the discovery directory to show only listeners reachable right now.
func (m *Matcher) AvailableIDs(ctx context.Context, now int64) (map[string]bool, error) {
	ids, err := m.presentIDs(ctx, now)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// presentIDs is the hot-path read: listener ids with a heartbeat newer than the
// cutoff, in one ZRANGEBYSCORE (dead listeners never enter ranking).
func (m *Matcher) presentIDs(ctx context.Context, now int64) ([]string, error) {
	return m.rdb.ZRangeByScore(ctx, availableSetKey, &redis.ZRangeBy{
		Min: "(" + strconv.FormatInt(m.cutoff(now), 10),
		Max: "+inf",
	}).Result()
}

// Candidates loads present listeners (with prefs), excluding one account.
func (m *Matcher) Candidates(ctx context.Context, exclude uuid.UUID, now int64) ([]Candidate, error) {
	all, err := m.presentIDs(ctx, now)
	if err != nil {
		return nil, err
	}
	excludeStr := exclude.String()
	ids := make([]string, 0, len(all))
	for _, id := range all {
		if id != excludeStr {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	raws, err := m.rdb.HMGet(ctx, prefsHashKey, ids...).Result()
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(ids))
	for i, id := range ids {
		uid, err := uuid.Parse(id)
		if err != nil {
			continue
		}
		var p Prefs
		if s, ok := raws[i].(string); ok {
			_ = json.Unmarshal([]byte(s), &p)
		}
		out = append(out, Candidate{ID: uid, Prefs: p})
	}
	return out, nil
}

// Rank applies hard filters then scores the survivors, returning candidate ids
// best-first. It is a pure function (no I/O): hard filters drop ineligible
// listeners (self, gender preference, mutually-exclusive languages); the soft
// score blends topic/language fit, quality, experience and fairness. `seed`
// drives a reproducible tie-break shuffle so equal scores break deterministically.
func Rank(req MatchRequest, cands []Candidate, now, seed int64) []uuid.UUID {
	wantLang := toSet(req.Langs)
	wantTopic := toSet(req.Topics)
	genderPref := req.GenderPref == "" || req.GenderPref == "any"

	type scored struct {
		id    uuid.UUID
		score float64
	}
	out := make([]scored, 0, len(cands))
	for _, c := range cands {
		if c.ID == req.Exclude {
			continue
		}
		// Hard filter: never match someone the seeker has blocked (or who blocked them).
		if req.Blocked != nil && req.Blocked[c.ID] {
			continue
		}
		// Hard filter: gender preference is honoured exactly when set.
		if !genderPref && c.Prefs.Gender != req.GenderPref {
			continue
		}
		// Hard filter: if both sides declare languages and share none, they
		// literally cannot talk — drop. (If either side is unknown, stay permissive.)
		if len(req.Langs) > 0 && len(c.Prefs.Langs) > 0 && intersectCount(wantLang, c.Prefs.Langs) == 0 {
			continue
		}

		topicAff := 0.0
		if len(req.Topics) > 0 {
			topicAff = float64(intersectCount(wantTopic, c.Prefs.Topics)) / float64(len(req.Topics))
		}
		langAff := 0.0
		if len(req.Langs) > 0 {
			langAff = float64(intersectCount(wantLang, c.Prefs.Langs)) / float64(len(req.Langs))
		}
		quality := qualityPrior
		if c.Prefs.Sessions > 0 {
			quality = clamp01(c.Prefs.Rating / 5.0)
		}
		exp := 0.0
		if c.Prefs.Sessions > 0 {
			exp = math.Min(1, math.Log1p(float64(c.Prefs.Sessions))/math.Log1p(expCapSessions))
		}
		fair := 0.0
		if c.Prefs.AvailAt > 0 && now > c.Prefs.AvailAt {
			fair = math.Min(1, float64(now-c.Prefs.AvailAt)/fairnessCapSec)
		}

		s := wTopic*topicAff + wLang*langAff + wQual*quality + wExp*exp + wFair*fair
		// Affinity bonus (relationship continuity, "Your People"): strongly prefer
		// a listener this seeker said they'd reconnect with. Additive on top of the
		// normalized base so a trusted match floats up. This is the moat — past
		// good outcomes compound into better future matches.
		if req.Affinity != nil && req.Affinity[c.ID] {
			s += affinityBonus
		}
		out = append(out, scored{id: c.ID, score: s})
	}

	// Shuffle first (seeded, reproducible) so equal scores break randomly, then
	// stable-sort by score descending.
	r := rand.New(rand.NewSource(seed))
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })

	ids := make([]uuid.UUID, len(out))
	for i, s := range out {
		ids[i] = s.id
	}
	return ids
}

// claimScript atomically removes a listener from the pool (set + prefs) iff
// present, returning 1/0. Prevents two seekers grabbing the same listener.
var claimScript = redis.NewScript(`
if redis.call('ZREM', KEYS[1], ARGV[1]) == 1 then
  redis.call('HDEL', KEYS[2], ARGV[1])
  return 1
end
return 0
`)

func (m *Matcher) claim(ctx context.Context, listenerID string) (bool, error) {
	res, err := claimScript.Run(ctx, m.rdb, []string{availableSetKey, prefsHashKey}, listenerID).Int()
	if err != nil {
		return false, err
	}
	return res == 1, nil
}

// Claim atomically takes a specific listener out of the pool (used on accept and
// for direct reconnect). Returns ErrNoListeners if they're no longer available.
func (m *Matcher) Claim(ctx context.Context, listenerID uuid.UUID) error {
	ok, err := m.claim(ctx, listenerID.String())
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoListeners
	}
	return nil
}

// reserveScript sets the offer hold iff it isn't already held, returning 1/0.
var reserveScript = redis.NewScript(`
if redis.call('SETNX', KEYS[1], ARGV[1]) == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
  return 1
end
return 0
`)

// Reserve places a short-lived offer hold on a listener for a request. Returns
// false if another request already holds them (so the caller skips to the next
// candidate). The hold auto-expires after ttlSec.
func (m *Matcher) Reserve(ctx context.Context, listenerID uuid.UUID, requestID string, ttlSec int) (bool, error) {
	res, err := reserveScript.Run(ctx, m.rdb, []string{offerHoldPrefix + listenerID.String()}, requestID, ttlSec).Int()
	if err != nil {
		return false, err
	}
	return res == 1, nil
}

// releaseScript deletes the hold only if it still belongs to this request.
var releaseScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0
`)

// Release drops a listener's offer hold if it belongs to requestID.
func (m *Matcher) Release(ctx context.Context, listenerID uuid.UUID, requestID string) error {
	return releaseScript.Run(ctx, m.rdb, []string{offerHoldPrefix + listenerID.String()}, requestID).Err()
}

// PendingOffer returns the request id currently offered to a listener (the
// offer hold doubles as a reverse index), so a listener that missed the realtime
// push can still discover its incoming offer by polling.
func (m *Matcher) PendingOffer(ctx context.Context, listenerID uuid.UUID) (string, bool, error) {
	v, err := m.rdb.Get(ctx, offerHoldPrefix+listenerID.String()).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func toSet(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func intersectCount(want map[string]bool, have []string) int {
	n := 0
	for _, h := range have {
		if want[h] {
			n++
		}
	}
	return n
}

func clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}
