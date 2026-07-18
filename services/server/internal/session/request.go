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

func (s *reqStore) setActiveCall(ctx context.Context, sessionID string, ac activeCall) {
	raw, err := json.Marshal(ac)
	if err != nil {
		return
	}
	// TTL well past any real call so a crashed EndCall can't strand the key.
	_ = s.rdb.Set(ctx, activeCallPrefix+sessionID, raw, 6*time.Hour).Err()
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

func (s *reqStore) clearActiveCall(ctx context.Context, sessionID string) {
	_ = s.rdb.Del(ctx, activeCallPrefix+sessionID).Err()
}
