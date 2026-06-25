package session

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Domain errors.
var (
	ErrInvalidMode = errors.New("session: invalid mode")
	ErrForbidden   = errors.New("session: not a participant")
)

// Result is a session plus the counterpart's alias for display.
type Result struct {
	Session       Session `json:"session"`
	ListenerAlias string  `json:"listener_alias"`
}

// RequestResult is returned to a seeker when a search starts. The seeker then
// waits on their user channel for a session.matched (listener accepted) or
// match.failed (no one took it) event.
type RequestResult struct {
	RequestID string `json:"request_id"`
	Status    string `json:"status"` // "searching"
}

// PreferenceLookup returns a user's match attributes (implemented by profile.Repo).
type PreferenceLookup interface {
	Preferences(ctx context.Context, accountID uuid.UUID) (langs, topics []string, err error)
	ListenerMatchInfo(ctx context.Context, accountID uuid.UUID) (langs, topics []string, gender string, rating float64, sessions int, err error)
}

// Publisher fans out events to a realtime channel (implemented by events.Client).
type Publisher interface {
	Publish(ctx context.Context, channel string, data json.RawMessage) error
}

// Service coordinates matching, the offer/accept dispatch loop, and session
// persistence.
type Service struct {
	repo     *Repo
	matcher  *Matcher
	reqs     *reqStore
	prefs    PreferenceLookup
	notifier Publisher
	now      func() time.Time
}

// NewService wires the session service. prefs and notifier may be nil.
func NewService(repo *Repo, matcher *Matcher, prefs PreferenceLookup, notifier Publisher) *Service {
	return &Service{
		repo:     repo,
		matcher:  matcher,
		reqs:     newReqStore(matcher.rdb),
		prefs:    prefs,
		notifier: notifier,
		now:      time.Now,
	}
}

// SetAvailability toggles a listener's presence in the matching pool. When going
// online their match attributes (languages, topics, gender, rating, experience)
// are denormalised into Redis so seekers can be ranked without touching Postgres.
func (s *Service) SetAvailability(ctx context.Context, listenerID uuid.UUID, available bool) error {
	if !available {
		return s.matcher.SetUnavailable(ctx, listenerID)
	}
	var p Prefs
	if s.prefs != nil {
		langs, topics, gender, rating, sessions, _ := s.prefs.ListenerMatchInfo(ctx, listenerID)
		p = Prefs{Langs: langs, Topics: topics, Gender: gender, Rating: rating, Sessions: sessions}
	}
	return s.matcher.SetAvailable(ctx, listenerID, p, s.now().Unix())
}

// Request starts a search: it ranks available listeners (or pins a preferred one
// for reconnect) and offers the session to the best candidate, who must accept.
// No session exists until someone accepts — a seeker can never message a listener
// directly. The returned RequestResult lets the seeker wait for the outcome on
// their user channel.
func (s *Service) Request(ctx context.Context, seekerID uuid.UUID, mode, genderPref string, topics []string, intent *string, preferred *uuid.UUID) (RequestResult, error) {
	if mode != "chat" && mode != "call" {
		return RequestResult{}, ErrInvalidMode
	}

	var langs, profTopics []string
	if s.prefs != nil {
		langs, profTopics, _ = s.prefs.Preferences(ctx, seekerID)
	}
	if len(topics) == 0 {
		topics = profTopics
	}

	var order []string
	if preferred != nil {
		if *preferred == seekerID {
			return RequestResult{}, ErrNoListeners // can't talk to yourself
		}
		avail, err := s.matcher.IsAvailable(ctx, *preferred)
		if err != nil {
			return RequestResult{}, err
		}
		if !avail {
			return RequestResult{}, ErrNoListeners
		}
		order = []string{preferred.String()}
	} else {
		cands, err := s.matcher.Candidates(ctx, seekerID)
		if err != nil {
			return RequestResult{}, err
		}
		if len(cands) == 0 {
			return RequestResult{}, ErrNoListeners
		}
		ranked := Rank(MatchRequest{Langs: langs, Topics: topics, GenderPref: genderPref, Exclude: seekerID}, cands, s.now().Unix(), s.now().UnixNano())
		if len(ranked) == 0 {
			return RequestResult{}, ErrNoListeners
		}
		order = make([]string, len(ranked))
		for i, id := range ranked {
			order[i] = id.String()
		}
	}

	seekerAlias, _ := s.repo.AliasOf(ctx, seekerID)
	now := s.now().Unix()
	req := &matchReq{
		ID:          uuid.NewString(),
		SeekerID:    seekerID.String(),
		SeekerAlias: seekerAlias,
		Mode:        mode,
		GenderPref:  genderPref,
		Topics:      topics,
		Langs:       langs,
		Candidates:  order,
		Idx:         0,
		Status:      "searching",
		CreatedAt:   now,
		Deadline:    now + requestTTLSec,
	}
	if intent != nil {
		req.Intent = *intent
	}

	if err := s.offerNext(ctx, req); err != nil {
		return RequestResult{}, err
	}
	return RequestResult{RequestID: req.ID, Status: req.Status}, nil
}

// offerNext walks the candidate list from req.Idx, reserving the first reachable
// listener and publishing them an offer. If none can be reached it marks the
// request failed and notifies the seeker, returning ErrNoListeners.
func (s *Service) offerNext(ctx context.Context, req *matchReq) error {
	for req.Idx < len(req.Candidates) {
		lid, err := uuid.Parse(req.Candidates[req.Idx])
		if err != nil {
			req.Idx++
			continue
		}
		if avail, _ := s.matcher.IsAvailable(ctx, lid); !avail {
			req.Idx++
			continue
		}
		ok, err := s.matcher.Reserve(ctx, lid, req.ID, offerTTLSec)
		if err != nil {
			return err
		}
		if !ok {
			req.Idx++ // held by another request right now
			continue
		}
		now := s.now().Unix()
		req.OfferedTo = lid.String()
		req.Status = "offered"
		req.OfferAt = now
		req.OfferDeadline = now + offerTTLSec
		if err := s.reqs.save(ctx, req); err != nil {
			_ = s.matcher.Release(ctx, lid, req.ID)
			return err
		}
		s.reqs.markActive(ctx, req.ID)
		s.publishOffer(ctx, req, lid)
		return nil
	}

	req.Status = "failed"
	req.OfferedTo = ""
	_ = s.reqs.save(ctx, req)
	s.reqs.unmarkActive(ctx, req.ID)
	s.publishFailed(ctx, req)
	return ErrNoListeners
}

// advance moves a request to its next candidate after a decline/timeout. A
// dry pool is not an error here — the failure has already been published.
func (s *Service) advance(ctx context.Context, req *matchReq) {
	if err := s.offerNext(ctx, req); err != nil && !errors.Is(err, ErrNoListeners) {
		// best-effort; transient Redis errors will be retried by the next sweep
		_ = err
	}
}

// Accept is called by the offered listener. It atomically claims them out of the
// pool, creates the active session, and notifies the seeker.
func (s *Service) Accept(ctx context.Context, listenerID uuid.UUID, requestID string) (Result, error) {
	req, err := s.reqs.get(ctx, requestID)
	if err != nil {
		return Result{}, err
	}
	if req.Status != "offered" || req.OfferedTo != listenerID.String() {
		return Result{}, ErrOfferGone
	}
	if err := s.matcher.Claim(ctx, listenerID); err != nil {
		return Result{}, ErrOfferGone // taken by another match or went offline
	}

	seekerID, err := uuid.Parse(req.SeekerID)
	if err != nil {
		_ = s.SetAvailability(ctx, listenerID, true)
		return Result{}, err
	}
	var intent *string
	if req.Intent != "" {
		intent = &req.Intent
	}
	sess, err := s.repo.Create(ctx, seekerID, listenerID, req.Mode, intent)
	if err != nil {
		_ = s.SetAvailability(ctx, listenerID, true) // roll back the claim
		return Result{}, err
	}

	listenerAlias, _ := s.repo.AliasOf(ctx, listenerID)
	req.Status = "matched"
	req.SessionID = sess.ID.String()
	req.ListenerAlias = listenerAlias
	_ = s.reqs.save(ctx, req)
	s.reqs.unmarkActive(ctx, req.ID)
	_ = s.matcher.Release(ctx, listenerID, req.ID)

	s.publishMatched(ctx, seekerID, sess, listenerAlias)

	// The listener's view of the counterpart is the seeker.
	return Result{Session: sess, ListenerAlias: req.SeekerAlias}, nil
}

// Decline is called by the offered listener to pass; the request advances to the
// next candidate.
func (s *Service) Decline(ctx context.Context, listenerID uuid.UUID, requestID string) error {
	req, err := s.reqs.get(ctx, requestID)
	if err != nil {
		return err
	}
	if req.OfferedTo != listenerID.String() {
		return ErrOfferGone
	}
	_ = s.matcher.Release(ctx, listenerID, req.ID)
	req.Idx++
	s.advance(ctx, req)
	return nil
}

// RequestView is a seeker's poll-friendly snapshot of their in-flight search,
// so the client has a reliable fallback to the realtime session.matched event.
type RequestView struct {
	Status        string `json:"status"`
	Mode          string `json:"mode"`
	SessionID     string `json:"session_id,omitempty"`
	ListenerAlias string `json:"listener_alias,omitempty"`
}

// GetRequest returns the current state of a seeker's match request.
func (s *Service) GetRequest(ctx context.Context, seekerID uuid.UUID, requestID string) (RequestView, error) {
	req, err := s.reqs.get(ctx, requestID)
	if err != nil {
		return RequestView{}, err
	}
	if req.SeekerID != seekerID.String() {
		return RequestView{}, ErrForbidden
	}
	return RequestView{
		Status:        req.Status,
		Mode:          req.Mode,
		SessionID:     req.SessionID,
		ListenerAlias: req.ListenerAlias,
	}, nil
}

// OfferView is a listener's poll-friendly snapshot of an incoming offer — the
// reliable fallback to the realtime session.offered push (a seeker can request
// in the brief window before a just-online listener's subscription establishes).
type OfferView struct {
	RequestID    string   `json:"request_id"`
	Mode         string   `json:"mode"`
	SeekerAlias  string   `json:"seeker_alias"`
	Topics       []string `json:"topics,omitempty"`
	Intent       string   `json:"intent,omitempty"`
	GenderPref   string   `json:"gender_pref,omitempty"`
	ExpiresInSec int      `json:"expires_in_sec"`
}

// PendingOffer returns the offer currently outstanding to a listener, if any.
func (s *Service) PendingOffer(ctx context.Context, listenerID uuid.UUID) (*OfferView, error) {
	reqID, ok, err := s.matcher.PendingOffer(ctx, listenerID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	req, err := s.reqs.get(ctx, reqID)
	if err != nil {
		return nil, nil // request gone; nothing pending
	}
	if req.Status != "offered" || req.OfferedTo != listenerID.String() {
		return nil, nil
	}
	remaining := req.OfferDeadline - s.now().Unix()
	if remaining <= 0 {
		return nil, nil
	}
	return &OfferView{
		RequestID:    req.ID,
		Mode:         req.Mode,
		SeekerAlias:  req.SeekerAlias,
		Topics:       req.Topics,
		Intent:       req.Intent,
		GenderPref:   req.GenderPref,
		ExpiresInSec: int(remaining),
	}, nil
}

// Cancel is called by the seeker to abandon their search.
func (s *Service) Cancel(ctx context.Context, seekerID uuid.UUID, requestID string) error {
	req, err := s.reqs.get(ctx, requestID)
	if err != nil {
		return err
	}
	if req.SeekerID != seekerID.String() {
		return ErrForbidden
	}
	if req.OfferedTo != "" {
		if lid, e := uuid.Parse(req.OfferedTo); e == nil {
			_ = s.matcher.Release(ctx, lid, req.ID)
		}
	}
	req.Status = "cancelled"
	_ = s.reqs.save(ctx, req)
	s.reqs.unmarkActive(ctx, req.ID)
	return nil
}

// Sweep advances offers that timed out and fails requests past their deadline.
// Safe to call repeatedly from a single background goroutine.
func (s *Service) Sweep(ctx context.Context) {
	ids, err := s.reqs.activeIDs(ctx)
	if err != nil {
		return
	}
	now := s.now().Unix()
	for _, id := range ids {
		req, err := s.reqs.get(ctx, id)
		if err != nil {
			s.reqs.unmarkActive(ctx, id)
			continue
		}
		if req.Status != "offered" && req.Status != "searching" {
			s.reqs.unmarkActive(ctx, id)
			continue
		}
		if now > req.Deadline {
			if req.OfferedTo != "" {
				if lid, e := uuid.Parse(req.OfferedTo); e == nil {
					_ = s.matcher.Release(ctx, lid, req.ID)
				}
			}
			req.Status = "failed"
			req.OfferedTo = ""
			_ = s.reqs.save(ctx, req)
			s.reqs.unmarkActive(ctx, req.ID)
			s.publishFailed(ctx, req)
			continue
		}
		if req.Status == "offered" && now > req.OfferDeadline {
			if lid, e := uuid.Parse(req.OfferedTo); e == nil {
				_ = s.matcher.Release(ctx, lid, req.ID)
			}
			req.Idx++
			s.advance(ctx, req)
		}
	}
}

// RunSweeper drives Sweep on an interval until ctx is cancelled.
func (s *Service) RunSweeper(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep(ctx)
		}
	}
}

// --- realtime notifications (all best-effort) ---

func (s *Service) publishOffer(ctx context.Context, req *matchReq, listenerID uuid.UUID) {
	if s.notifier == nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"type":         "session.offered",
		"requestId":    req.ID,
		"mode":         req.Mode,
		"seekerAlias":  req.SeekerAlias,
		"topics":       req.Topics,
		"genderPref":   req.GenderPref,
		"intent":       req.Intent,
		"expiresInSec": offerTTLSec,
	})
	_ = s.notifier.Publish(ctx, "user:"+listenerID.String(), payload)
}

func (s *Service) publishMatched(ctx context.Context, seekerID uuid.UUID, sess Session, listenerAlias string) {
	if s.notifier == nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"type":          "session.matched",
		"sessionId":     sess.ID.String(),
		"mode":          sess.Mode,
		"listenerAlias": listenerAlias,
	})
	_ = s.notifier.Publish(ctx, "user:"+seekerID.String(), payload)
}

func (s *Service) publishFailed(ctx context.Context, req *matchReq) {
	if s.notifier == nil {
		return
	}
	seekerID, err := uuid.Parse(req.SeekerID)
	if err != nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"type":      "match.failed",
		"requestId": req.ID,
	})
	_ = s.notifier.Publish(ctx, "user:"+seekerID.String(), payload)
}

// End terminates a session. Only a participant may end it. The listener is
// returned to the available pool so they can take the next seeker, and their
// completed-session count is incremented.
func (s *Service) End(ctx context.Context, accountID, sessionID uuid.UUID) (Session, error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	if accountID != sess.SeekerID && accountID != sess.ListenerID {
		return Session{}, ErrForbidden
	}
	ended, err := s.repo.End(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	if ended.Status == "ended" {
		_ = s.repo.IncrementSessionCount(ctx, sess.ListenerID)
	}
	_ = s.SetAvailability(ctx, sess.ListenerID, true)
	return ended, nil
}

// TerminateForSafety ends a session because the safety system flagged a
// terminate-grade violation. It marks the session ended, returns the listener to
// the pool, and publishes a session.terminated event so both clients leave.
func (s *Service) TerminateForSafety(ctx context.Context, sessionID, offender uuid.UUID, reason string, categories []string) error {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	if _, err := s.repo.End(ctx, sessionID); err != nil {
		return err
	}
	_ = s.SetAvailability(ctx, sess.ListenerID, true)
	if s.notifier != nil {
		payload, _ := json.Marshal(map[string]any{
			"type":       "session.terminated",
			"sessionId":  sessionID.String(),
			"reason":     reason,
			"reportedId": offender.String(),
			"categories": categories,
		})
		_ = s.notifier.Publish(ctx, "session:"+sessionID.String(), payload)
	}
	return nil
}

// StartCall upgrades an active chat session to a call when a participant taps
// "Call" mid-chat, and notifies both parties on the session channel so their
// apps switch into the call together.
func (s *Service) StartCall(ctx context.Context, accountID, sessionID uuid.UUID) error {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	if accountID != sess.SeekerID && accountID != sess.ListenerID {
		return ErrForbidden
	}
	if sess.Status != "active" {
		return ErrSessionNotFound
	}
	if sess.Mode != "call" {
		if err := s.repo.SetMode(ctx, sessionID, "call"); err != nil {
			return err
		}
	}
	if s.notifier != nil {
		payload, _ := json.Marshal(map[string]any{
			"type":      "call.started",
			"sessionId": sessionID.String(),
			"mode":      "call",
		})
		_ = s.notifier.Publish(ctx, "session:"+sessionID.String(), payload)
	}
	return nil
}

// Get returns a session for a participant, with the counterpart's alias - used
// by the app to resume an in-flight session after a restart.
func (s *Service) Get(ctx context.Context, accountID, sessionID uuid.UUID) (Result, error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return Result{}, err
	}
	if accountID != sess.SeekerID && accountID != sess.ListenerID {
		return Result{}, ErrForbidden
	}
	counterpart := sess.ListenerID
	if accountID == sess.ListenerID {
		counterpart = sess.SeekerID
	}
	alias, _ := s.repo.AliasOf(ctx, counterpart)
	return Result{Session: sess, ListenerAlias: alias}, nil
}

// Connections returns a seeker's reconnectable listeners.
func (s *Service) Connections(ctx context.Context, seekerID uuid.UUID, limit int) ([]Connection, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return s.repo.Connections(ctx, seekerID, limit)
}

// SubmitFeedback records a participant's post-session rating and, when the
// seeker rates the listener, recomputes the listener's aggregate rating.
func (s *Service) SubmitFeedback(ctx context.Context, sessionID, raterID uuid.UUID, sentiment int, wouldReconnect bool, tags []string) error {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	if raterID != sess.SeekerID && raterID != sess.ListenerID {
		return ErrForbidden
	}
	ratee := sess.ListenerID
	if raterID == sess.ListenerID {
		ratee = sess.SeekerID
	}
	if err := s.repo.SaveFeedback(ctx, sessionID, raterID, ratee, sentiment, wouldReconnect, tags); err != nil {
		return err
	}
	// Only a seeker's rating of a listener feeds the public listener rating.
	if raterID == sess.SeekerID {
		_ = s.repo.RecomputeListenerRating(ctx, sess.ListenerID)
	}
	return nil
}
