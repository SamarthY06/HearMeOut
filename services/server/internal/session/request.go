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
	// offerTTLSec is how long a single listener has to accept an offer before it
	// is reassigned to the next candidate.
	offerTTLSec = 30
	// requestTTLSec bounds how long a request keeps trying candidates before it
	// fails (Phase 1 — the long-lived pending queue + SLA escalation is Phase 2).
	requestTTLSec = 120
	// reqKeyTTL keeps the request record around a little past its deadline so a
	// late accept/cancel sees a clean "offer gone" rather than a missing key.
	reqKeyTTL = 10 * time.Minute

	reqKeyPrefix  = "match_req:"
	activeReqsKey = "match_reqs:active"
)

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
	Idx           int      `json:"idx"`
	OfferedTo     string   `json:"offered_to,omitempty"`
	Status        string   `json:"status"` // searching|offered|matched|failed|cancelled
	SessionID     string   `json:"session_id,omitempty"`
	ListenerAlias string   `json:"listener_alias,omitempty"` // set on accept, for the seeker's view
	CreatedAt     int64    `json:"created_at"`
	OfferAt       int64    `json:"offer_at,omitempty"`
	OfferDeadline int64    `json:"offer_deadline,omitempty"`
	Deadline      int64    `json:"deadline"`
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
