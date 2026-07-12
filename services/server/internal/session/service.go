package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/waitlist"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
)

// waitlistErr aliases the waitlist sentinel so Request can map it to ErrWaitlisted.
var waitlistErr = waitlist.ErrWaitlisted

// Domain errors.
var (
	ErrInvalidMode         = errors.New("session: invalid mode")
	ErrForbidden           = errors.New("session: not a participant")
	ErrInsufficientBalance = errors.New("session: insufficient wallet balance")
	ErrWaitlisted          = errors.New("session: seeker is waitlisted")
	// ErrSeekerAgreementRequired means the seeker has not accepted the seeker
	// agreement yet (server-side consent gate; -> 403 seeker_agreement_required).
	ErrSeekerAgreementRequired = errors.New("session: seeker agreement not accepted")
	// ErrListenerAgreementRequired means the listener has not accepted the
	// listener agreement (server-side consent gate; -> 403 listener_agreement_required).
	ErrListenerAgreementRequired = errors.New("session: listener agreement not accepted")
)

// InsufficientBalanceError enriches ErrInsufficientBalance with the amounts the
// client needs to render its top-up screen ("you need ₹X, you have ₹Y"). It
// unwraps to ErrInsufficientBalance so existing errors.Is checks keep working.
type InsufficientBalanceError struct {
	RequiredPaise int64 // the fee that couldn't be covered
	BalancePaise  int64 // the seeker's current wallet balance
}

func (e *InsufficientBalanceError) Error() string { return ErrInsufficientBalance.Error() }
func (e *InsufficientBalanceError) Unwrap() error { return ErrInsufficientBalance }

// Admission gates the seek action behind a waitlist (implemented by
// *waitlist.Service). Optional; nil disables gating. Admit is the skip-the-line
// path used when an account starts listening.
type Admission interface {
	RequireAdmitted(ctx context.Context, accountID uuid.UUID) error
	Admit(ctx context.Context, accountID uuid.UUID) error
}

// AgreementGate reports per-role agreement acceptance (implemented by
// *auth.Repo). Optional; nil disables server-side consent enforcement (e.g. in
// tests). A single indexed accounts lookup, cheap enough for the hot paths.
type AgreementGate interface {
	SeekerAgreementAccepted(ctx context.Context, accountID uuid.UUID) (bool, error)
	ListenerAgreementAccepted(ctx context.Context, accountID uuid.UUID) (bool, error)
}

// Escrow holds/settles/releases a seeker's session fee (implemented by
// *wallet.Repo). Optional; nil disables payments (e.g. in tests / free mode).
type Escrow interface {
	Balance(ctx context.Context, accountID uuid.UUID) (int64, error)
	Hold(ctx context.Context, seeker uuid.UUID, amount int64, refType, refID string) error
	Rekey(ctx context.Context, fromType, fromID, toType, toID string) error
	Settle(ctx context.Context, refType, refID string, listener uuid.UUID) error
	Release(ctx context.Context, refType, refID string) error
}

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

// Notifier fans a visible tray push out to every device an account owns (wakes a
// backgrounded/killed app), so a seeker/listener learns of a match even when
// their in-app realtime channel isn't connected. Implemented by *push.Pusher via
// a thin main.go adapter (keeps this package free of the push import). Optional;
// nil disables match pushes (the realtime event still fires either way).
type Notifier interface {
	NotifyAccount(ctx context.Context, accountID uuid.UUID, title, body string, data map[string]string) error
}

// CallEventEmitter posts a WhatsApp-style system call-event chip into a
// session's chat thread (durable + live). Implemented by realtime.Service.
// Optional; nil disables call-event chips. event is "call_started" or
// "call_ended"; durationSec is the call length in seconds (0 = unknown).
type CallEventEmitter interface {
	EmitCallEvent(ctx context.Context, sessionID uuid.UUID, event string, durationSec int) error
}

// Service coordinates matching, the offer/accept dispatch loop, and session
// persistence.
type Service struct {
	repo        *Repo
	matcher     *Matcher
	reqs        *reqStore
	prefs       PreferenceLookup
	notifier    Publisher
	pusher      Notifier
	escrow      Escrow
	fee         int64
	admission   Admission
	blocks      BlockLookup
	ghostWindow time.Duration
	callEvents  CallEventEmitter
	agreements  AgreementGate
	now         func() time.Time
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

// SetEscrow attaches wallet escrow + the per-session fee (paise). When set, a
// seeker's fee is held at request, settled to the listener on resolve/end, and
// released back on no-match / cancel.
func (s *Service) SetEscrow(e Escrow, feePaise int64) {
	s.escrow = e
	s.fee = feePaise
}

// SetAdmission attaches waitlist gating for the seek action. nil = no gating.
func (s *Service) SetAdmission(a Admission) { s.admission = a }

// SetNotifier attaches the device push fan-out used to tell a listener a seeker
// wants them, and a seeker they've been connected. Optional; nil leaves those
// pushes off (the in-app realtime events are unaffected). Best-effort either way.
func (s *Service) SetNotifier(n Notifier) { s.pusher = n }

// pushNotify delivers a best-effort visible tray push to one account. It runs in
// a detached goroutine with its own timeout so a slow FCM/APNs round-trip never
// blocks or fails the match dispatch. A failure is logged, never propagated.
func (s *Service) pushNotify(accountID uuid.UUID, title, body string, data map[string]string) {
	if s.pusher == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.pusher.NotifyAccount(ctx, accountID, title, body, data); err != nil {
			slog.Warn("session: match push failed", "err", err, "account", accountID)
		}
	}()
}

// SetAgreementGate attaches per-role agreement enforcement (seek requires the
// seeker agreement; go-online requires the listener agreement). nil = disabled.
func (s *Service) SetAgreementGate(g AgreementGate) { s.agreements = g }

// ListenerAgreementAccepted reports whether a listener has accepted the listener
// agreement. Used by the go-online handler as a server-side consent gate. With
// no gate configured it reports true (enforcement disabled, e.g. in tests).
func (s *Service) ListenerAgreementAccepted(ctx context.Context, id uuid.UUID) (bool, error) {
	if s.agreements == nil {
		return true, nil
	}
	return s.agreements.ListenerAgreementAccepted(ctx, id)
}

// SetCallEvents attaches the emitter that posts call-start/end chips into the
// chat thread. nil = no chips.
func (s *Service) SetCallEvents(e CallEventEmitter) { s.callEvents = e }

// BlockLookup returns the set of accounts hidden from a user (blocks). Optional.
type BlockLookup interface {
	Blocked(ctx context.Context, accountID uuid.UUID) (map[uuid.UUID]bool, error)
}

// SetBlockLookup attaches block-aware matching (blocked listeners are excluded).
func (s *Service) SetBlockLookup(b BlockLookup) { s.blocks = b }

// SetAvailability toggles a listener's presence in the matching pool. When going
// online their match attributes (languages, topics, gender, rating, experience)
// are denormalised into Redis so seekers can be ranked without touching Postgres.
func (s *Service) SetAvailability(ctx context.Context, listenerID uuid.UUID, available bool) error {
	if !available {
		return s.matcher.SetUnavailable(ctx, listenerID)
	}
	// Listening is the skip-the-line path: going online admits you as a seeker too
	// (dual-mode — a listener never waits to also seek). Best-effort.
	if s.admission != nil {
		_ = s.admission.Admit(ctx, listenerID)
	}
	var p Prefs
	if s.prefs != nil {
		langs, topics, gender, rating, sessions, _ := s.prefs.ListenerMatchInfo(ctx, listenerID)
		p = Prefs{Langs: langs, Topics: topics, Gender: gender, Rating: rating, Sessions: sessions}
	}
	return s.matcher.SetAvailable(ctx, listenerID, p, s.now().Unix())
}

// Heartbeat refreshes a listener's presence. Returns whether they are still in
// the pool (false => they lapsed/toggled off and should re-go-online).
func (s *Service) Heartbeat(ctx context.Context, listenerID uuid.UUID) (bool, error) {
	return s.matcher.Heartbeat(ctx, listenerID, s.now().Unix())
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

	// Consent gate (server-side belt-and-suspenders over the client redirect): a
	// seeker must have accepted the seeker agreement before they can search.
	if s.agreements != nil {
		ok, err := s.agreements.SeekerAgreementAccepted(ctx, seekerID)
		if err != nil {
			return RequestResult{}, err
		}
		if !ok {
			return RequestResult{}, ErrSeekerAgreementRequired
		}
	}

	// Waitlist gate (seek-only; listening is never gated).
	if s.admission != nil {
		if err := s.admission.RequireAdmitted(ctx, seekerID); err != nil {
			if errors.Is(err, waitlistErr) {
				return RequestResult{}, ErrWaitlisted
			}
			return RequestResult{}, err
		}
	}

	// Fail fast if the wallet can't cover the fee (so the user is told to top up
	// even when no listener is free). The Hold below re-checks atomically.
	if s.escrow != nil && s.fee > 0 {
		bal, err := s.escrow.Balance(ctx, seekerID)
		if err != nil {
			return RequestResult{}, err
		}
		if bal < s.fee {
			return RequestResult{}, &InsufficientBalanceError{RequiredPaise: s.fee, BalancePaise: bal}
		}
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
		avail, err := s.matcher.IsAvailable(ctx, *preferred, s.now().Unix())
		if err != nil {
			return RequestResult{}, err
		}
		if !avail {
			return RequestResult{}, ErrNoListeners
		}
		order = []string{preferred.String()}
	} else {
		cands, err := s.matcher.Candidates(ctx, seekerID, s.now().Unix())
		if err != nil {
			return RequestResult{}, err
		}
		if len(cands) == 0 {
			return RequestResult{}, ErrNoListeners
		}
		// Relationship continuity: boost listeners this seeker would reconnect with.
		affinity, _ := s.repo.AffinityListeners(ctx, seekerID)
		// Safety: never match a listener the seeker has blocked (or vice versa).
		var blocked map[uuid.UUID]bool
		if s.blocks != nil {
			blocked, _ = s.blocks.Blocked(ctx, seekerID)
		}
		ranked := Rank(MatchRequest{Langs: langs, Topics: topics, GenderPref: genderPref, Exclude: seekerID, Affinity: affinity, Blocked: blocked}, cands, s.now().Unix(), s.now().UnixNano())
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

	// Hold the session fee up front — but ONLY for calls. Chat is free: it is
	// balance-gated at the same fee above (a seeker must be able to afford a call)
	// yet nothing is charged/held/settled for a chat. If the chat is later
	// escalated to a call, the hold happens at that point (see StartCall).
	if s.escrow != nil && s.fee > 0 && mode == "call" {
		if err := s.escrow.Hold(ctx, seekerID, s.fee, "request", req.ID); err != nil {
			if errors.Is(err, wallet.ErrInsufficient) {
				// Lost the fail-fast race (balance dropped between the check and the
				// hold). Re-read the balance so the 402 still carries the numbers.
				bal, _ := s.escrow.Balance(ctx, seekerID)
				return RequestResult{}, &InsufficientBalanceError{RequiredPaise: s.fee, BalancePaise: bal}
			}
			return RequestResult{}, err
		}
	}

	if err := s.offerNext(ctx, req); err != nil {
		// No listener could be reached — return any held fee to the seeker's wallet
		// (a no-op for chat, which never held).
		if s.escrow != nil && s.fee > 0 && mode == "call" {
			_ = s.escrow.Release(ctx, "request", req.ID)
		}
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
		if avail, _ := s.matcher.IsAvailable(ctx, lid, s.now().Unix()); !avail {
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
		_ = s.repo.IncrementOffered(ctx, lid) // reliability: acceptance-rate denominator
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
	_ = s.repo.IncrementAccepted(ctx, listenerID) // reliability: acceptance-rate numerator

	// Re-key the held fee from the request onto the live session so settlement
	// can find it on resolve/end.
	if s.escrow != nil && s.fee > 0 {
		_ = s.escrow.Rekey(ctx, "request", req.ID, "session", sess.ID.String())
	}

	// A native call session opens already on a call: record it as the in-progress
	// call (escrow ref = the just-rekeyed session hold) so EndCall settles the
	// right escrow. Chat sessions record their first call later, in StartCall.
	if req.Mode == "call" {
		s.reqs.setActiveCall(ctx, sess.ID.String(), activeCall{RefType: "session", RefID: sess.ID.String(), StartUnix: s.now().Unix()})
	}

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
	// Return the held fee to the seeker's wallet (no session happened).
	if s.escrow != nil && s.fee > 0 {
		_ = s.escrow.Release(ctx, "request", req.ID)
	}
	return nil
}

// Sweep advances offers that timed out and fails requests past their deadline.
// Safe to call repeatedly from a single background goroutine.
func (s *Service) Sweep(ctx context.Context) {
	// Drop listeners whose heartbeat lapsed (app killed/backgrounded) so seekers
	// never match a dead listener.
	_ = s.matcher.PruneStale(ctx, s.now().Unix())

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

// defaultGhostWindow is how long a listener has to engage after accepting before
// the session is auto-treated as a ghost (refund the seeker, penalize the listener).
const defaultGhostWindow = 45 * time.Second

// SetGhostWindow overrides the engage-or-ghost window (0 keeps the default).
func (s *Service) SetGhostWindow(d time.Duration) {
	if d > 0 {
		s.ghostWindow = d
	}
}

func (s *Service) ghostWindowOrDefault() time.Duration {
	if s.ghostWindow > 0 {
		return s.ghostWindow
	}
	return defaultGhostWindow
}

// SweepGhosts auto-cleans accept-then-ghost sessions: the seeker is refunded and
// nudged to re-search, the listener is dropped from the pool and marked a ghost.
// This means a seeker never sits charged in a dead session waiting to give up.
func (s *Service) SweepGhosts(ctx context.Context) {
	cutoff := s.now().Add(-s.ghostWindowOrDefault())
	sessions, err := s.repo.GhostCandidates(ctx, cutoff)
	if err != nil {
		return
	}
	for _, sess := range sessions {
		s.ghostSession(ctx, sess)
	}
}

// ghostSession ends one un-engaged session and applies the ghost consequences.
func (s *Service) ghostSession(ctx context.Context, sess Session) {
	ended, err := s.repo.End(ctx, sess.ID)
	if err != nil || ended.Status != "ended" {
		return
	}
	if s.escrow != nil && s.fee > 0 {
		_ = s.escrow.Release(ctx, "session", sess.ID.String())
	}
	_ = s.repo.IncrementGhostCount(ctx, sess.ListenerID)
	// The listener was unresponsive — take them out of the pool until they
	// re-announce availability.
	_ = s.matcher.SetUnavailable(ctx, sess.ListenerID)
	s.publishGhosted(ctx, sess)
}

func (s *Service) publishGhosted(ctx context.Context, sess Session) {
	if s.notifier == nil {
		return
	}
	mk := func(rematch bool) json.RawMessage {
		b, _ := json.Marshal(map[string]any{
			"type":      "session.ghosted",
			"sessionId": sess.ID.String(),
			"rematch":   rematch,
		})
		return b
	}
	// The seeker should re-search; the listener just leaves.
	_ = s.notifier.Publish(ctx, "user:"+sess.SeekerID.String(), mk(true))
	_ = s.notifier.Publish(ctx, "user:"+sess.ListenerID.String(), mk(false))
}

// RunSweeper drives Sweep + SweepGhosts on an interval until ctx is cancelled.
func (s *Service) RunSweeper(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep(ctx)
			s.SweepGhosts(ctx)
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

	// Wake the listener's phone too (their app may be backgrounded/killed), so an
	// incoming offer isn't missed just because their realtime channel is asleep.
	s.pushNotify(listenerID, "Someone wants to talk",
		"A seeker is looking for a listener right now.",
		map[string]string{"type": "session.offered", "requestId": req.ID, "mode": req.Mode})
}

func (s *Service) publishMatched(ctx context.Context, seekerID uuid.UUID, sess Session, listenerAlias string) {
	// Push first so the seeker learns they're connected even if their app has
	// backgrounded during the search (the realtime event below only reaches a live
	// channel). The listener alias is already shown in-app, so it's safe in the body.
	body := "Your listener is ready to talk."
	if listenerAlias != "" {
		body = listenerAlias + " is ready to talk."
	}
	s.pushNotify(seekerID, "You're connected", body,
		map[string]string{"type": "session.matched", "sessionId": sess.ID.String(), "mode": sess.Mode})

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
	// Whether this call is the one that transitions the session to ended (guards
	// the call-event chip so a double end / already-ended read never re-posts it).
	wasActive := sess.Status == "active"
	ended, err := s.repo.End(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	if ended.Status == "ended" {
		// Capture the outcome (the moat data) for every ended session.
		_ = s.repo.RecordOutcome(ctx, sessionID, sess.SeekerID, sess.ListenerID, sess.EngagedAt != nil, ended.DurationSec, sess.Mode)
		if sess.EngagedAt != nil {
			// The listener showed up — count the session and settle the fee to them.
			_ = s.repo.IncrementSessionCount(ctx, sess.ListenerID)
			if s.escrow != nil && s.fee > 0 {
				_ = s.escrow.Settle(ctx, "session", sessionID.String(), sess.ListenerID)
			}
		} else {
			// Accepted but never engaged (ghost): refund the seeker, mark a ghost.
			if s.escrow != nil && s.fee > 0 {
				_ = s.escrow.Release(ctx, "session", sessionID.String())
			}
			_ = s.repo.IncrementGhostCount(ctx, sess.ListenerID)
		}
	}
	_ = s.SetAvailability(ctx, sess.ListenerID, true)
	// Drop a "Call ended" chip into the thread when a voice call closes (WhatsApp
	// style). Best-effort + idempotent, so it never blocks or double-posts.
	if wasActive && ended.Status == "ended" && ended.Mode == "call" && s.callEvents != nil {
		_ = s.callEvents.EmitCallEvent(ctx, sessionID, "call_ended", durationOrZero(ended.DurationSec))
	}
	return ended, nil
}

// durationOrZero unwraps a nullable duration to 0 (unknown) for a call-event chip.
func durationOrZero(d *int) int {
	if d == nil {
		return 0
	}
	return *d
}

// MarkEngaged records that a participant acted in a session. Only the listener's
// activity counts toward engagement (settlement gating) — the repo guards on
// listener_id. Best-effort; safe to call on every message / call-connect.
func (s *Service) MarkEngaged(ctx context.Context, sessionID, accountID uuid.UUID) {
	_, _ = s.repo.MarkEngaged(ctx, sessionID, accountID)
}

// TerminateForSafety ends a session because the safety system flagged a
// terminate-grade violation. It marks the session ended, returns the listener to
// the pool, and publishes a session.terminated event so both clients leave.
func (s *Service) TerminateForSafety(ctx context.Context, sessionID, offender uuid.UUID, reason string, categories []string) error {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	wasActive := sess.Status == "active"
	ended, err := s.repo.End(ctx, sessionID)
	if err != nil {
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
	// If safety terminated a live voice call, record the call end in the thread
	// too (audit + peer history). Best-effort + idempotent.
	if wasActive && ended.Mode == "call" && s.callEvents != nil {
		_ = s.callEvents.EmitCallEvent(ctx, sessionID, "call_ended", durationOrZero(ended.DurationSec))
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
		// Starting a paid call on a (free) chat thread: hold the fee now. Each call
		// on a persistent thread is its own paid unit, so it gets its OWN escrow ref
		// (call:<session>:<nano>) rather than the reused session id — that way a
		// second/third call on the same thread holds + settles independently (no
		// free repeat calls, no collision with an already-settled prior call). Gate
		// on balance first so a call only starts if the seeker can pay.
		callRef := sessionID.String() + ":" + strconv.FormatInt(s.now().UnixNano(), 10)
		if s.escrow != nil && s.fee > 0 {
			bal, err := s.escrow.Balance(ctx, sess.SeekerID)
			if err != nil {
				return err
			}
			if bal < s.fee {
				return &InsufficientBalanceError{RequiredPaise: s.fee, BalancePaise: bal}
			}
			if err := s.escrow.Hold(ctx, sess.SeekerID, s.fee, "call", callRef); err != nil {
				if errors.Is(err, wallet.ErrInsufficient) {
					bal, _ := s.escrow.Balance(ctx, sess.SeekerID)
					return &InsufficientBalanceError{RequiredPaise: s.fee, BalancePaise: bal}
				}
				return err
			}
		}
		if err := s.repo.SetMode(ctx, sessionID, "call"); err != nil {
			// Roll back the just-made hold so a failed escalation costs nothing.
			if s.escrow != nil && s.fee > 0 {
				_ = s.escrow.Release(ctx, "call", callRef)
			}
			return err
		}
		// Record the in-progress call so EndCall settles this exact escrow.
		s.reqs.setActiveCall(ctx, sessionID.String(), activeCall{RefType: "call", RefID: callRef, StartUnix: s.now().Unix()})
		// A chat just escalated to a voice call: post a "Call started" chip into
		// the thread. Best-effort + idempotent (once per session escalation).
		if s.callEvents != nil {
			_ = s.callEvents.EmitCallEvent(ctx, sessionID, "call_started", 0)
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

// EndCall ends only the VOICE CALL, not the conversation. The session thread
// stays active so both parties keep their chat and can text anytime and start
// another call later (the persistent-thread model — no "reconnect" dead-end).
// It settles this call's fee to the listener (or refunds it if the listener
// never engaged), returns the listener to the available pool so they can take
// other seekers between calls, reverts the thread to chat mode, posts a
// "call ended" chip, and signals both clients to drop back into the chat.
// Idempotent: a no-op when the session isn't currently on a call.
func (s *Service) EndCall(ctx context.Context, accountID, sessionID uuid.UUID) (Session, error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	if accountID != sess.SeekerID && accountID != sess.ListenerID {
		return Session{}, ErrForbidden
	}
	if sess.Status != "active" || sess.Mode != "call" {
		// Not on a live call (already ended, or a chat thread): nothing to tear down.
		return sess, nil
	}

	dur := 0
	ac, hasCall := s.reqs.getActiveCall(ctx, sessionID.String())
	if hasCall && ac.StartUnix > 0 {
		if d := s.now().Unix() - ac.StartUnix; d > 0 {
			dur = int(d)
		}
	}
	// Settle this call's escrow: pay the listener if they engaged (showed up),
	// otherwise refund the seeker. Best-effort; a wallet hiccup never blocks the
	// call teardown.
	if s.escrow != nil && s.fee > 0 && hasCall {
		if sess.EngagedAt != nil {
			_ = s.escrow.Settle(ctx, ac.RefType, ac.RefID, sess.ListenerID)
			_ = s.repo.IncrementSessionCount(ctx, sess.ListenerID)
		} else {
			_ = s.escrow.Release(ctx, ac.RefType, ac.RefID)
		}
	}
	s.reqs.clearActiveCall(ctx, sessionID.String())

	// Revert to chat so the thread persists and messaging continues.
	_ = s.repo.SetMode(ctx, sessionID, "chat")
	// The listener is free again between calls, so put them back in the pool.
	_ = s.SetAvailability(ctx, sess.ListenerID, true)
	// Drop a "Call ended" chip into the thread (best-effort + idempotent).
	if s.callEvents != nil {
		_ = s.callEvents.EmitCallEvent(ctx, sessionID, "call_ended", dur)
	}
	// Tell both clients to leave the call UI and return to the chat thread.
	if s.notifier != nil {
		payload, _ := json.Marshal(map[string]any{
			"type":        "call.ended",
			"sessionId":   sessionID.String(),
			"mode":        "chat",
			"durationSec": dur,
		})
		_ = s.notifier.Publish(ctx, "session:"+sessionID.String(), payload)
	}
	sess.Mode = "chat"
	return sess, nil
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
	// Only a seeker's rating of a listener feeds the public listener rating + the
	// outcome/affinity data (helped + would-reconnect drives future matching).
	if raterID == sess.SeekerID {
		_ = s.repo.RecomputeListenerRating(ctx, sess.ListenerID)
		resolved := false
		for _, t := range tags {
			if t == "resolved" {
				resolved = true
			}
		}
		_ = s.repo.MergeFeedbackOutcome(ctx, sessionID, sentiment > 0, wouldReconnect, resolved)
	}
	return nil
}
