package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Request lifecycle errors.
var (
	ErrRequestNotFound = errors.New("session: match request not found")
	ErrOfferGone       = errors.New("session: offer no longer valid")
)

const (
	// offerTTLSec is the auto-expiry safety net on an offer hold (Redis). The wave
	// window is much shorter and normally releases holds explicitly; this only
	// frees a listener if a request goroutine dies mid-wave.
	offerTTLSec = 30
	// requestTTLSec bounds how long a request keeps ringing waves of candidates
	// before it fails overall.
	requestTTLSec = 120
	// reqKeyTTL keeps the request record around a little past its deadline so a
	// late accept/cancel sees a clean "offer gone" rather than a missing key.
	reqKeyTTL = 10 * time.Minute

	reqKeyPrefix  = "match_req:"
	reqWonPrefix  = "match_req_won:"
	activeReqsKey = "match_reqs:active"

	// defaultWaveWindowSec is how long a wave of simultaneous offers stays open
	// before escalating to the next (larger) wave.
	defaultWaveWindowSec = 3
)

// defaultWaveSizes is the escalating fan-out: ring the top 5, then 10, then 20;
// the last size repeats until the ranked pool is exhausted.
var defaultWaveSizes = []int{5, 10, 20}

// matchReq is the in-flight state of a seeker's search, persisted in Redis so
// the dispatch loop survives across HTTP calls and the background sweeper.
type matchReq struct {
	ID            string   `json:"id"`
	SeekerID      string   `json:"seeker_id"`
	SeekerAlias   string   `json:"seeker_alias"`
	Mode          string   `json:"mode"`
	Intent        string   `json:"intent,omitempty"`
	GenderPref    string   `json:"gender_pref,omitempty"`
	Topics        []string `json:"topics,omitempty"`
	Langs         []string `json:"langs,omitempty"`
	Candidates    []string `json:"candidates"`
	Idx           int      `json:"idx"`                   // cursor into Candidates: start of the next wave
	WaveIdx       int      `json:"wave_idx"`              // how many waves have been dispatched (picks the size)
	Outstanding   []string `json:"outstanding,omitempty"` // listener ids currently offered in the live wave
	Status        string   `json:"status"`                // searching|offered|matched|failed|cancelled
	FailReason    string   `json:"fail_reason,omitempty"` // no_listeners|filtered_empty|timeout (set on failure)
	SessionID     string   `json:"session_id,omitempty"`
	ListenerAlias string   `json:"listener_alias,omitempty"` // set on accept, for the seeker's view
	CreatedAt     int64    `json:"created_at"`
	OfferAt       int64    `json:"offer_at,omitempty"`
	OfferDeadline int64    `json:"offer_deadline,omitempty"` // when the current wave window closes
	Deadline      int64    `json:"deadline"`
}

// hasOutstanding reports whether a listener id is in the request's live wave.
func (r *matchReq) hasOutstanding(id string) bool {
	for _, o := range r.Outstanding {
		if o == id {
			return true
		}
	}
	return false
}

// dropOutstanding removes a listener id from the live wave, returning the count
// still outstanding afterwards.
func (r *matchReq) dropOutstanding(id string) int {
	out := r.Outstanding[:0]
	for _, o := range r.Outstanding {
		if o != id {
			out = append(out, o)
		}
	}
	r.Outstanding = out
	return len(r.Outstanding)
}

// reqStore persists match requests and the active-request index in Redis.
type reqStore struct {
	rdb redis.UniversalClient
}

func newReqStore(rdb redis.UniversalClient) *reqStore { return &reqStore{rdb: rdb} }

func (s *reqStore) save(ctx context.Context, r *matchReq) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.rdb.Set(ctx, reqKeyPrefix+r.ID, raw, reqKeyTTL).Err()
}

// getMany reads many requests with batched MGETs, aligned with ids: a missing or
// undecodable record maps to nil. A transport error aborts the whole read so the
// caller can retry, instead of mistaking a Redis blip for "request gone".
func (s *reqStore) getMany(ctx context.Context, ids []string) ([]*matchReq, error) {
	out := make([]*matchReq, len(ids))
	const batch = 500
	for start := 0; start < len(ids); start += batch {
		end := min(start+batch, len(ids))
		keys := make([]string, 0, end-start)
		for _, id := range ids[start:end] {
			keys = append(keys, reqKeyPrefix+id)
		}
		vals, err := s.rdb.MGet(ctx, keys...).Result()
		if err != nil {
			return nil, fmt.Errorf("reqstore: mget: %w", err)
		}
		for i, v := range vals {
			raw, ok := v.(string)
			if !ok {
				continue // missing key
			}
			var r matchReq
			if err := json.Unmarshal([]byte(raw), &r); err != nil {
				continue
			}
			out[start+i] = &r
		}
	}
	return out, nil
}

func (s *reqStore) get(ctx context.Context, id string) (*matchReq, error) {
	raw, err := s.rdb.Get(ctx, reqKeyPrefix+id).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrRequestNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reqstore: get: %w", err)
	}
	var r matchReq
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("reqstore: decode: %w", err)
	}
	return &r, nil
}

// claimForMatch atomically elects the SINGLE winning listener for a request in
// the simultaneous-offer wave model: the whole wave is offered at once, so two
// listeners can both pass the "offered" precondition and each claim themselves
// out of the pool (distinct keys, both succeed) — this SETNX is the tiebreak
// that lets exactly one of them convert the request into a session. Returns true
// only for the first caller; every later Accept on the same request loses.
// Keyed off the request id with the request TTL so it self-cleans.
func (s *reqStore) claimForMatch(ctx context.Context, id string) (bool, error) {
	return s.rdb.SetNX(ctx, reqWonPrefix+id, "1", reqKeyTTL).Result()
}

// releaseMatchClaim drops the single-winner claim so a request whose winning
// Accept failed after claiming can still be matched, cancelled or failed by
// someone else instead of wedging until its deadline.
func (s *reqStore) releaseMatchClaim(ctx context.Context, id string) {
	_ = s.rdb.Del(ctx, reqWonPrefix+id).Err()
}

func (s *reqStore) markActive(ctx context.Context, id string) {
	_ = s.rdb.SAdd(ctx, activeReqsKey, id).Err()
}

func (s *reqStore) unmarkActive(ctx context.Context, id string) {
	_ = s.rdb.SRem(ctx, activeReqsKey, id).Err()
}

func (s *reqStore) activeIDs(ctx context.Context) ([]string, error) {
	return s.rdb.SMembers(ctx, activeReqsKey).Result()
}

// activeCall records the escrow ref + start time of the call currently in
// progress on a persistent session thread. A thread can host many sequential
// calls over its life (seeker and listener text between calls and "jump on a
// call" again), and each call is a separate paid unit with its OWN escrow, so we
// track which escrow the in-progress call settles on end here rather than keying
// it to the (reused) session id.
type activeCall struct {
	RefType   string `json:"rt"`
	RefID     string `json:"ri"`
	StartUnix int64  `json:"s"`
}

const activeCallPrefix = "active_call:"

// setActiveCall records the in-progress call (its escrow ref) for EndCall. The
// error matters: without this record EndCall cannot find the hold, so callers
// that just placed a hold must undo it when this fails.
func (s *reqStore) setActiveCall(ctx context.Context, sessionID string, ac activeCall) error {
	raw, err := json.Marshal(ac)
	if err != nil {
		return err
	}
	// TTL well past any real call so a crashed EndCall can't strand the key.
	return s.rdb.Set(ctx, activeCallPrefix+sessionID, raw, 6*time.Hour).Err()
}

func (s *reqStore) getActiveCall(ctx context.Context, sessionID string) (activeCall, bool) {
	raw, err := s.rdb.Get(ctx, activeCallPrefix+sessionID).Bytes()
	if err != nil {
		return activeCall{}, false
	}
	var ac activeCall
	if err := json.Unmarshal(raw, &ac); err != nil {
		return activeCall{}, false
	}
	return ac, true
}

// takeActiveCall atomically reads AND removes the in-progress call record
// (GETDEL), so when two callers tear the same call down at once exactly one
// receives it and resolves the fee; the other gets ok=false.
func (s *reqStore) takeActiveCall(ctx context.Context, sessionID string) (activeCall, bool) {
	raw, err := s.rdb.GetDel(ctx, activeCallPrefix+sessionID).Bytes()
	if err != nil {
		return activeCall{}, false
	}
	var ac activeCall
	if err := json.Unmarshal(raw, &ac); err != nil {
		return activeCall{}, false
	}
	return ac, true
}

func (s *reqStore) clearActiveCall(ctx context.Context, sessionID string) {
	_ = s.rdb.Del(ctx, activeCallPrefix+sessionID).Err()
}

// callGrantPrefix keys a listener's standing "let the seeker start calls anytime"
// grant for a persistent thread. It gates the seeker-initiated StartCall path.
const callGrantPrefix = "call_grant:"

// callGrantTTL keeps a standing call grant alive well past any realistic async
// thread lifetime, so the seeker's Call button doesn't silently disappear. The
// grant is a convenience toggle (it never touches money), so a Redis flush losing
// it just falls back to listener-only calls until the listener re-grants.
const callGrantTTL = 30 * 24 * time.Hour

// setCallGrant records (granted=true) or clears (granted=false) the standing
// grant that lets the SEEKER start a voice call in this thread.
func (s *reqStore) setCallGrant(ctx context.Context, sessionID string, granted bool) {
	if granted {
		_ = s.rdb.Set(ctx, callGrantPrefix+sessionID, "1", callGrantTTL).Err()
		return
	}
	_ = s.rdb.Del(ctx, callGrantPrefix+sessionID).Err()
}

// callGranted reports whether the seeker currently holds a call grant for the
// thread (best-effort: a Redis error reads as "not granted").
func (s *reqStore) callGranted(ctx context.Context, sessionID string) bool {
	n, err := s.rdb.Exists(ctx, callGrantPrefix+sessionID).Result()
	return err == nil && n > 0
}

// callStartPrefix keys a short-lived lock that serializes the chat->call
// escalation for a single thread.
const callStartPrefix = "call_start:"

// callStartTTL is a safety cap on the escalation lock so a crashed StartCall
// (between the Hold and the release below) can't wedge the thread out of future
// calls; it only needs to outlive one escalation round-trip.
const callStartTTL = 20 * time.Second

// claimCallStart elects the SINGLE StartCall that gets to escalate a chat thread
// to a call. Concurrent taps (e.g. a seeker double-tapping "Call") each pass the
// mode!="call" precondition, so this SETNX is the tiebreak that lets exactly one
// of them hold the fee and flip the mode; the losers get false and MUST NOT hold.
// The winner releases it as soon as the transition commits (releaseCallStart) so
// a legitimate later call on the same thread isn't blocked; the TTL only guards a
// mid-escalation crash. Redis error reads as "did not win" (fail-closed: never
// double-holds).
func (s *reqStore) claimCallStart(ctx context.Context, sessionID string) bool {
	won, err := s.rdb.SetNX(ctx, callStartPrefix+sessionID, "1", callStartTTL).Result()
	return err == nil && won
}

func (s *reqStore) releaseCallStart(ctx context.Context, sessionID string) {
	_ = s.rdb.Del(ctx, callStartPrefix+sessionID).Err()
}

// listenerCallPrefix keys the ONE-CALL-AT-A-TIME lock: while set, the listener is
// on a live call and cannot be pulled into a second one from a DIFFERENT session.
// The value is the session id that owns the call so a re-start of the SAME call
// is idempotent and only that session can release it. This is SEPARATE from the
// per-session claimCallStart lock (which serializes double-taps on one thread);
// this one serializes calls ACROSS a listener's threads.
const listenerCallPrefix = "listener_call:"

// listenerCallTTL is a crash backstop well past any real call, so a listener that
// crashes mid-call is freed for future calls even if EndCall never runs.
const listenerCallTTL = 6 * time.Hour

// claimListenerCallScript sets the lock iff free, otherwise succeeds only when it
// already holds THIS session (idempotent re-start). Returns 1 on win/own, 0 when
// held by a DIFFERENT session.
var claimListenerCallScript = redis.NewScript(`
if redis.call('SETNX', KEYS[1], ARGV[1]) == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
  return 1
end
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return 1
end
return 0
`)

// claimListenerCall atomically claims the listener's single call slot for
// sessionID. Returns true if it won the slot OR the slot already belongs to this
// same session (idempotent). Returns false when a DIFFERENT session holds it, so
// the caller must refuse the call (ErrListenerOnCall). A Redis error reads as
// "did not win" (fail-closed: never lets a second concurrent call slip through).
func (s *reqStore) claimListenerCall(ctx context.Context, listenerID, sessionID string) bool {
	res, err := claimListenerCallScript.Run(ctx, s.rdb,
		[]string{listenerCallPrefix + listenerID}, sessionID, int(listenerCallTTL.Seconds())).Int()
	return err == nil && res == 1
}

// listenerOnCall reports whether the listener currently holds a live-call lock.
// Best-effort: a Redis error reads as "not on a call".
func (s *reqStore) listenerOnCall(ctx context.Context, listenerID string) bool {
	n, err := s.rdb.Exists(ctx, listenerCallPrefix+listenerID).Result()
	return err == nil && n > 0
}

// releaseListenerCallScript deletes the lock only if it still belongs to this
// session (compare-and-del), so a release from one call never frees another.
var releaseListenerCallScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0
`)

// releaseListenerCall frees the listener's call slot iff it is held by sessionID.
// Best-effort and self-scoped: it never deletes a lock owned by a different call.
func (s *reqStore) releaseListenerCall(ctx context.Context, listenerID, sessionID string) {
	_ = releaseListenerCallScript.Run(ctx, s.rdb,
		[]string{listenerCallPrefix + listenerID}, sessionID).Err()
}
