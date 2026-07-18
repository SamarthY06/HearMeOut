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

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// ErrNoListeners is returned when no listener is currently available.
var ErrNoListeners = errors.New("session: no listeners available")

const (
	// availableSetKey is a ZSET of listener id -> last-heartbeat unix seconds.
	// Membership means online (sticky presence): a listener is present until they
	// manually toggle off. The score is a last-seen stamp for display only, not a
	// candidacy gate — a missed heartbeat no longer evicts anyone.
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
	Langs      []string `json:"l"`
	Topics     []string `json:"t"`
	Gender     string   `json:"g,omitempty"`  // female|male|nonbinary|undisclosed
	Rating     float64  `json:"r,omitempty"`  // aggregate 0..5
	Sessions   int      `json:"n,omitempty"`  // total completed sessions
	Offered    int      `json:"o,omitempty"`  // lifetime offers received (accept-rate denominator)
	Accepted   int      `json:"ac,omitempty"` // lifetime offers accepted (accept-rate numerator)
	GhostCount int      `json:"gh,omitempty"` // accepted-then-ghosted count (penalty)
	AvailAt    int64    `json:"a,omitempty"`  // unix seconds they went available (fairness)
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

// Scoring weights. Topic fit dominates; fairness and quality keep load spread
// and steer distress toward proven listeners. The base blend (wTopic..wFair)
// sums to 1.0; the wave matcher adds performance signals (acceptance rate) and a
// ghost penalty on top.
const (
	wTopic = 0.40
	wLang  = 0.15
	wQual  = 0.20
	wExp   = 0.10
	wFair  = 0.15

	wAccept = 0.20 // acceptance-rate weight (reliability, wave matcher only)
	wGhost  = 0.25 // ghost-rate penalty (wave matcher only)

	qualityPrior   = 0.7   // unrated listeners get a neutral 3.5/5 prior
	fairnessCapSec = 600.0 // 10 min idle = max fairness boost
	expCapSessions = 50.0  // diminishing returns past ~50 sessions
	affinityBonus  = 0.30  // additive boost for a would-reconnect listener

	// Bayesian prior for acceptance rate: a new listener with no history is
	// treated as ~0.6 (3 accepts out of 5 offers) so low counts aren't punished
	// or over-trusted.
	acceptPriorPos = 3.0
	acceptPriorN   = 5.0

	// defaultTemperature is the softmax T for the wave matcher's weighted-random
	// sampling. Lower = greedier toward top performers.
	defaultTemperature = 0.15
	// expClamp bounds S/T so exp() can never overflow to +Inf on a pathological
	// score/temperature combination.
	expClamp = 30.0
)

// Matcher manages the pool of available (online) listeners in Redis, indexed by
// their languages/topics/gender so seekers can be ranked by preference.
type Matcher struct {
	rdb redis.UniversalClient
}

// NewMatcher builds a Matcher.
func NewMatcher(rdb redis.UniversalClient) *Matcher {
	return &Matcher{rdb: rdb}
}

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

// Heartbeat refreshes a listener's last-seen stamp to `now`, but only if they
// are already in the pool (XX) and only forward in time (GT) — so a stray
// heartbeat never resurrects someone who toggled off or is mid-session.
// Presence is sticky: the stamp is for display only and never gates candidacy.
// Returns whether they are still present (false => the client should re-go-online).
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
	// confirm membership explicitly.
	return m.isMember(ctx, listenerID)
}

// isMember reports whether a listener is in the pool (online).
func (m *Matcher) isMember(ctx context.Context, listenerID uuid.UUID) (bool, error) {
	_, err := m.rdb.ZScore(ctx, availableSetKey, listenerID.String()).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// IsAvailable reports whether a listener is present (online). The now argument is
// retained for call-site compatibility; sticky presence no longer time-gates.
func (m *Matcher) IsAvailable(ctx context.Context, listenerID uuid.UUID, _ int64) (bool, error) {
	return m.isMember(ctx, listenerID)
}

// AvailableIDs returns currently-online listener ids, for the discovery
// directory to show only listeners who are online right now.
func (m *Matcher) AvailableIDs(ctx context.Context, _ int64) (map[string]bool, error) {
	ids, err := m.presentIDs(ctx)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// presentIDs is the hot-path read: every online listener id (all members of the
// pool). Presence is sticky, so there is no freshness cutoff.
func (m *Matcher) presentIDs(ctx context.Context) ([]string, error) {
	return m.rdb.ZRange(ctx, availableSetKey, 0, -1).Result()
}

// Candidates loads online listeners (with prefs), excluding one account.
func (m *Matcher) Candidates(ctx context.Context, exclude uuid.UUID, _ int64) ([]Candidate, error) {
	all, err := m.presentIDs(ctx)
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

// Get returns one listener's denormalised prefs (found=false when they aren't in
// the pool). Used to hard-filter the preferred/reconnect path.
func (m *Matcher) Get(ctx context.Context, listenerID uuid.UUID) (Prefs, bool, error) {
	raw, err := m.rdb.HGet(ctx, prefsHashKey, listenerID.String()).Result()
	if errors.Is(err, redis.Nil) {
		return Prefs{}, false, nil
	}
	if err != nil {
		return Prefs{}, false, err
	}
	var p Prefs
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return Prefs{}, false, nil
	}
	return p, true, nil
}

// Loads returns a listener id -> in-flight load map (1 if an offer is currently
// held for them, else absent/0). A listener already ringing for another seeker
// gets a lower sampling weight so ringing is spread across the pool. Active
// sessions need no accounting here: a listener in a session is claimed out of the
// pool entirely, so they are never a candidate.
func (m *Matcher) Loads(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	out := make(map[uuid.UUID]int, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = offerHoldPrefix + id.String()
	}
	vals, err := m.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		if i < len(vals) && vals[i] != nil {
			out[id] = 1
		}
	}
	return out, nil
}

// passesHardFilters is the shared eligibility predicate applied on BOTH the
// auto-match and the preferred/reconnect paths: never self, never a blocked
// listener, honour a concrete gender preference exactly (which excludes unknown
// "" gender), and drop a listener with whom the seeker shares no language.
func passesHardFilters(req MatchRequest, c Candidate) bool {
	if c.ID == req.Exclude {
		return false
	}
	// Never match someone the seeker has blocked (or who blocked them).
	if req.Blocked != nil && req.Blocked[c.ID] {
		return false
	}
	// Gender preference is honoured exactly when set to a concrete value. A
	// concrete filter excludes listeners with unknown ("") gender.
	if concreteGender(req.GenderPref) && c.Prefs.Gender != req.GenderPref {
		return false
	}
	// If both sides declare languages and share none, they literally cannot talk.
	// (If either side is unknown, stay permissive.)
	if len(req.Langs) > 0 && len(c.Prefs.Langs) > 0 && intersectCount(toSet(req.Langs), c.Prefs.Langs) == 0 {
		return false
	}
	return true
}

// concreteGender reports whether a gender preference is a real hard filter (a
// specific gender) rather than "no preference".
func concreteGender(pref string) bool { return pref != "" && pref != "any" }

// scoreBase is the normalized preference-fit score (topic/language fit, quality,
// experience, fairness) plus the relationship-continuity affinity bonus. Shared
// by Rank and the wave matcher.
func scoreBase(req MatchRequest, c Candidate, now int64) float64 {
	wantLang := toSet(req.Langs)
	wantTopic := toSet(req.Topics)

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
	// Affinity bonus (relationship continuity, "Your People"): strongly prefer a
	// listener this seeker said they'd reconnect with. This is the moat — past
	// good outcomes compound into better future matches.
	if req.Affinity != nil && req.Affinity[c.ID] {
		s += affinityBonus
	}
	return s
}

// bayesAcceptRate is a listener's acceptance rate with a Bayesian prior so a low
// offer count neither punishes nor over-trusts a new listener.
func bayesAcceptRate(accepted, offered int) float64 {
	return (float64(accepted) + acceptPriorPos) / (float64(offered) + acceptPriorN)
}

// ghostRate is the share of engagements a listener ghosted (accepted then failed
// to show), with light damping so a single early ghost isn't a death sentence.
func ghostRate(ghosts, sessions int) float64 {
	total := float64(ghosts + sessions)
	if total <= 0 {
		return 0
	}
	return float64(ghosts) / (total + 1)
}

// wavePerformance is the reliability signal added on top of scoreBase in the wave
// matcher: reward a proven acceptance rate (responsiveness), penalise ghosting.
func wavePerformance(c Candidate) float64 {
	return wAccept*bayesAcceptRate(c.Prefs.Accepted, c.Prefs.Offered) - wGhost*ghostRate(c.Prefs.GhostCount, c.Prefs.Sessions)
}

// Rank applies hard filters then scores the survivors, returning candidate ids
// best-first. It is a pure function (no I/O) used for direct/deterministic
// ordering and in unit tests; the live dispatch uses SelectOrder. `seed` drives a
// reproducible tie-break shuffle so equal scores break deterministically.
func Rank(req MatchRequest, cands []Candidate, now, seed int64) []uuid.UUID {
	type scored struct {
		id    uuid.UUID
		score float64
	}
	out := make([]scored, 0, len(cands))
	for _, c := range cands {
		if !passesHardFilters(req, c) {
			continue
		}
		out = append(out, scored{id: c.ID, score: scoreBase(req, c, now)})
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

// SelectOrder ranks eligible candidates for the hybrid wave matcher. It scores
// each survivor (preference fit + reliability + fairness), then produces an
// ordering by WEIGHTED-RANDOM sampling WITHOUT replacement with weight
// w_i = exp(S_i / T) / (1 + load_i). This skews strongly toward top performers
// (softmax) while load-balancing so one listener is not rung every wave. The
// returned slice is the fan-out order; the caller slices it into escalating
// waves. `seed` makes the sampling reproducible for a given request.
func SelectOrder(req MatchRequest, cands []Candidate, load map[uuid.UUID]int, now int64, temperature float64, seed int64) []uuid.UUID {
	if temperature <= 0 {
		temperature = defaultTemperature
	}
	type keyed struct {
		id  uuid.UUID
		key float64
	}
	r := rand.New(rand.NewSource(seed))
	out := make([]keyed, 0, len(cands))
	for _, c := range cands {
		if !passesHardFilters(req, c) {
			continue
		}
		s := scoreBase(req, c, now) + wavePerformance(c)
		e := s / temperature
		if e > expClamp {
			e = expClamp
		}
		w := math.Exp(e) / (1 + float64(load[c.ID]))
		if w <= 0 || math.IsNaN(w) {
			w = 1e-9
		}
		// Efraimidis-Spirakis weighted sampling without replacement: draw a key
		// u^(1/w) per item and take them in descending key order.
		u := r.Float64()
		if u <= 0 {
			u = 1e-12
		}
		out = append(out, keyed{id: c.ID, key: math.Pow(u, 1/w)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].key > out[j].key })
	ids := make([]uuid.UUID, len(out))
	for i, k := range out {
		ids[i] = k.id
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
