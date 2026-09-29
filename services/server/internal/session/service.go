package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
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
	// ErrFilteredEmpty means listeners are online but the seeker's own filters
	// (e.g. a concrete gender preference) removed them all. Distinct from
	// ErrNoListeners so the client can offer to relax the filter and retry.
	ErrFilteredEmpty = errors.New("session: no listeners match the filters")
	// ErrCallNotGranted means the seeker tried to start a call in a thread where
	// the listener has not granted the standing "call anytime" permission
	// (-> 403 call_not_granted). The listener can always start a call themselves.
	ErrCallNotGranted = errors.New("session: seeker not granted call permission")
	// ErrListenerOnCall means a call could not start because the listener is
	// already on another call (a different session). Returned BEFORE any escrow
	// hold, so a rejected call moves no money (-> 409 listener_on_call).
	ErrListenerOnCall = errors.New("session: listener is on another call")

	// ErrAlreadyMatched is returned when a seeker cancels a search that a
	// listener has already accepted: the call is starting, nothing to cancel.
	ErrAlreadyMatched = errors.New("session: request already matched")
)

// defaultMaxConcurrentChats caps how many active chat threads a listener holds
// while staying matchable when no explicit cap is configured.
const defaultMaxConcurrentChats = 3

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
	ListenerMatchInfo(ctx context.Context, accountID uuid.UUID) (langs, topics []string, gender string, rating float64, sessions, offered, accepted, ghost int, err error)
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
// Optional; nil disables call-event chips. event is "call_started",
// "call_ended", or "call_declined"; durationSec is the call length in seconds
// (0 = unknown).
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

	// Hybrid wave fan-out config (nil/0 => defaults).
	waveSizes     []int
	waveWindowSec int
	temperature   float64

	// maxConcurrentChats caps how many active chat threads keep a listener in the
	// pool (0 => defaultMaxConcurrentChats). A listener is on at most one call.
	maxConcurrentChats int
}

// SetMaxConcurrentChats sets how many active chat threads a listener can hold and
// still remain matchable. Values <= 0 keep the default.
func (s *Service) SetMaxConcurrentChats(n int) {
	if n > 0 {
		s.maxConcurrentChats = n
	}
}

// chatCap is the effective concurrent-chat cap.
func (s *Service) chatCap() int {
	if s.maxConcurrentChats > 0 {
		return s.maxConcurrentChats
	}
	return defaultMaxConcurrentChats
}

// reconcileAvailability recomputes whether a listener belongs in the matcher pool
// and applies it. Pool membership is DERIVED state, recomputed from the listener's
// durable presence, live-call lock, and active-chat load on every event that can
// change any of them. The rules are evaluated in order:
//  1. durable is_online false  -> out of the pool (offline).
//  2. on a live call           -> out of the pool (busy; one call at a time).
//  3. active chats >= the cap   -> out of the pool (full).
//  4. otherwise                 -> in the pool (matchable).
//
// It only manages pool membership; presence broadcasts are the caller's concern.
// Best-effort per rule: a lookup error surfaces so the caller can log/ignore.
func (s *Service) reconcileAvailability(ctx context.Context, listenerID uuid.UUID) error {
	online, _, err := s.repo.OnlineStatus(ctx, listenerID)
	if err != nil {
		return err
	}
	if !online {
		return s.matcher.SetUnavailable(ctx, listenerID)
	}
	if s.reqs.listenerOnCall(ctx, listenerID.String()) {
		return s.matcher.SetUnavailable(ctx, listenerID)
	}
	n, err := s.repo.ActiveChatCount(ctx, listenerID)
	if err != nil {
		return err
	}
	if n >= s.chatCap() {
		return s.matcher.SetUnavailable(ctx, listenerID)
	}
	return s.matcher.SetAvailable(ctx, listenerID, s.listenerPrefs(ctx, listenerID), s.now().Unix())
}

// SetWaveConfig tunes the hybrid wave matcher: the escalating fan-out sizes, the
// per-wave window (seconds), and the softmax temperature for weighted-random
// candidate sampling. Zero/empty values keep the built-in defaults.
func (s *Service) SetWaveConfig(sizes []int, windowSec int, temperature float64) {
	if len(sizes) > 0 {
		s.waveSizes = sizes
	}
	if windowSec > 0 {
		s.waveWindowSec = windowSec
	}
	if temperature > 0 {
		s.temperature = temperature
	}
}

// waveSize returns the fan-out size for the nth wave (the last size repeats).
func (s *Service) waveSize(waveIdx int) int {
	sizes := s.waveSizes
	if len(sizes) == 0 {
		sizes = defaultWaveSizes
	}
	if waveIdx < len(sizes) {
		return sizes[waveIdx]
	}
	return sizes[len(sizes)-1]
}

// waveWindow is the per-wave offer window in seconds.
func (s *Service) waveWindow() int64 {
	if s.waveWindowSec > 0 {
		return int64(s.waveWindowSec)
	}
	return defaultWaveWindowSec
}

// temp is the softmax temperature for candidate sampling.
func (s *Service) temp() float64 {
	if s.temperature > 0 {
		return s.temperature
	}
	return defaultTemperature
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

// SetAvailability toggles a listener's presence. is_online in Postgres is the
// DURABLE source of truth (sticky presence: it survives app navigation/background
// and Redis restarts); the Redis pool is a fast cache of it. Going online writes
// is_online=true and adds the listener (with denormalised match attributes) to
// the pool; going offline writes is_online=false and removes them. Availability
// changes are published to the reserved presence:listeners channel.
func (s *Service) SetAvailability(ctx context.Context, listenerID uuid.UUID, available bool) error {
	if !available {
		_ = s.repo.SetOnline(ctx, listenerID, false) // durable truth first
		err := s.matcher.SetUnavailable(ctx, listenerID)
		s.publishPresence(ctx, listenerID, "offline")
		s.publishSessionPresence(ctx, listenerID, "offline")
		return err
	}
	// Listening is the skip-the-line path: going online admits you as a seeker too
	// (dual-mode — a listener never waits to also seek). Best-effort.
	if s.admission != nil {
		_ = s.admission.Admit(ctx, listenerID)
	}
	// Write durable truth FIRST so reconcile reads is_online=true, then let it
	// decide pool membership: going online respects the busy/cap rules (a listener
	// on a call, or already at their chat cap, stays out of the pool).
	_ = s.repo.SetOnline(ctx, listenerID, true)
	if err := s.reconcileAvailability(ctx, listenerID); err != nil {
		return err
	}
	s.publishPresence(ctx, listenerID, "online")
	s.publishSessionPresence(ctx, listenerID, "online")
	return nil
}

// listenerPrefs loads a listener's denormalised match attributes for the pool.
func (s *Service) listenerPrefs(ctx context.Context, listenerID uuid.UUID) Prefs {
	if s.prefs == nil {
		return Prefs{}
	}
	langs, topics, gender, rating, sessions, offered, accepted, ghost, _ := s.prefs.ListenerMatchInfo(ctx, listenerID)
	return Prefs{
		Langs: langs, Topics: topics, Gender: gender, Rating: rating, Sessions: sessions,
		Offered: offered, Accepted: accepted, GhostCount: ghost,
	}
}

// Availability reports a listener's durable online state and when they last went
// online (nil when offline), so the mobile toggle can hydrate on mount.
func (s *Service) Availability(ctx context.Context, listenerID uuid.UUID) (bool, *time.Time, error) {
	return s.repo.OnlineStatus(ctx, listenerID)
}

// ReconcilePresence rebuilds the Redis pool from the durable is_online flag in
// Postgres. Run on startup so a Redis flush/restart doesn't silently drop every
// online listener out of matching. Best-effort per listener.
func (s *Service) ReconcilePresence(ctx context.Context) error {
	ids, err := s.repo.OnlineListenerIDs(ctx)
	if err != nil {
		return err
	}
	now := s.now().Unix()
	for _, id := range ids {
		if ok, _ := s.matcher.IsAvailable(ctx, id, now); ok {
			continue // already in the pool
		}
		_ = s.matcher.SetAvailable(ctx, id, s.listenerPrefs(ctx, id), now)
	}
	return nil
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
		var err error
		if order, err = s.preferredOrder(ctx, seekerID, *preferred, langs, genderPref); err != nil {
			return RequestResult{}, err
		}
	} else {
		var err error
		if order, err = s.autoMatchOrder(ctx, seekerID, langs, topics, genderPref); err != nil {
			return RequestResult{}, err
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

	if err := s.dispatchWave(ctx, req); err != nil {
		// No listener could be reached — return any held fee to the seeker's wallet
		// (a no-op for chat, which never held; idempotent with failRequest).
		if s.escrow != nil && s.fee > 0 && mode == "call" {
			_ = s.escrow.Release(ctx, "request", req.ID)
		}
		return RequestResult{}, err
	}
	return RequestResult{RequestID: req.ID, Status: req.Status}, nil
}

// preferredOrder validates a reconnect target and returns it as a single-element
// fan-out order, applying the SAME hard filters as auto-match so a reconnect
// never offers a blocked listener or one failing the gender/language filter.
func (s *Service) preferredOrder(ctx context.Context, seekerID, preferred uuid.UUID, langs []string, genderPref string) ([]string, error) {
	if preferred == seekerID {
		return nil, ErrNoListeners // can't talk to yourself
	}
	avail, err := s.matcher.IsAvailable(ctx, preferred, s.now().Unix())
	if err != nil {
		return nil, err
	}
	if !avail {
		return nil, ErrNoListeners
	}
	var blocked map[uuid.UUID]bool
	if s.blocks != nil {
		blocked, _ = s.blocks.Blocked(ctx, seekerID)
	}
	if blocked != nil && blocked[preferred] {
		return nil, ErrNoListeners
	}
	if p, ok, _ := s.matcher.Get(ctx, preferred); ok {
		c := Candidate{ID: preferred, Prefs: p}
		if !passesHardFilters(MatchRequest{Langs: langs, GenderPref: genderPref, Exclude: seekerID}, c) {
			return nil, ErrNoListeners
		}
	}
	return []string{preferred.String()}, nil
}

// autoMatchOrder loads online candidates, applies the shared hard filters, and
// returns the wave fan-out order from weighted-random sampling. Returns
// ErrFilteredEmpty when online listeners exist but a concrete gender preference
// removed them all (the client can then relax it), or ErrNoListeners otherwise.
func (s *Service) autoMatchOrder(ctx context.Context, seekerID uuid.UUID, langs, topics []string, genderPref string) ([]string, error) {
	// Relationship continuity: boost listeners this seeker would reconnect with.
	affinity, _ := s.repo.AffinityListeners(ctx, seekerID)
	// Safety: never match a listener the seeker has blocked (or vice versa).
	var blocked map[uuid.UUID]bool
	if s.blocks != nil {
		blocked, _ = s.blocks.Blocked(ctx, seekerID)
	}
	mreq := MatchRequest{Langs: langs, Topics: topics, GenderPref: genderPref, Exclude: seekerID, Affinity: affinity, Blocked: blocked}

	// Bounded, filter-aware candidate loading: small pools load whole (identical
	// to a full scan); large pools load a random sample plus every online
	// affinity listener, topped up until enough pass the hard filters. When few or
	// none pass, the whole pool is loaded, so the filtered_empty check below still
	// sees every online listener.
	cands, err := s.matcher.CandidatesFor(ctx, mreq, nil, MaxWaveSize(s.waveSizes), s.now().Unix())
	if err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		return nil, ErrNoListeners // nobody online
	}

	eligible := make([]Candidate, 0, len(cands))
	ids := make([]uuid.UUID, 0, len(cands))
	for _, c := range cands {
		if passesHardFilters(mreq, c) {
			eligible = append(eligible, c)
			ids = append(ids, c.ID)
		}
	}
	if len(eligible) == 0 {
		// Online listeners exist but the filters emptied the pool. If a concrete
		// gender preference is the cause (relaxing it would yield candidates),
		// surface the distinct filtered_empty reason.
		if concreteGender(genderPref) {
			relaxed := mreq
			relaxed.GenderPref = ""
			for _, c := range cands {
				if passesHardFilters(relaxed, c) {
					return nil, ErrFilteredEmpty
				}
			}
		}
		return nil, ErrNoListeners
	}
	loads, _ := s.matcher.Loads(ctx, ids)
	ranked := SelectOrder(mreq, eligible, loads, s.now().Unix(), s.temp(), s.now().UnixNano())
	order := make([]string, len(ranked))
	for i, id := range ranked {
		order[i] = id.String()
	}
	return order, nil
}

// dispatchWave fans the next wave of offers out to a batch of candidates
// simultaneously (first-accept-wins). It walks the ranked order from req.Idx,
// reserving up to waveSize(WaveIdx) reachable listeners, and publishes each an
// offer with the wave window as the deadline. If a wave can reserve nobody it
// escalates to the next (larger) wave. When the ranked pool is exhausted it
// fails the request. Escrow is never touched here — the single per-request hold
// (call mode) is placed once at Request time.
func (s *Service) dispatchWave(ctx context.Context, req *matchReq) error {
	now := s.now().Unix()
	for req.Idx < len(req.Candidates) {
		size := s.waveSize(req.WaveIdx)
		reserved := make([]string, 0, size)
		for req.Idx < len(req.Candidates) && len(reserved) < size {
			idStr := req.Candidates[req.Idx]
			req.Idx++
			lid, err := uuid.Parse(idStr)
			if err != nil {
				continue
			}
			if avail, _ := s.matcher.IsAvailable(ctx, lid, now); !avail {
				continue
			}
			ok, err := s.matcher.Reserve(ctx, lid, req.ID, offerTTLSec)
			if err != nil {
				// Roll back this wave's reservations so nobody is stranded held.
				s.releaseIDs(ctx, req.ID, reserved)
				return err
			}
			if !ok {
				continue // held by another request right now
			}
			reserved = append(reserved, idStr)
		}
		req.WaveIdx++
		if len(reserved) == 0 {
			continue // this wave reserved nobody; escalate to the next
		}
		req.Status = "offered"
		req.Outstanding = reserved
		req.OfferAt = now
		req.OfferDeadline = now + s.waveWindow()
		if err := s.reqs.save(ctx, req); err != nil {
			s.releaseIDs(ctx, req.ID, reserved)
			return err
		}
		s.reqs.markActive(ctx, req.ID)
		ids := make([]uuid.UUID, 0, len(reserved))
		for _, idStr := range reserved {
			if lid, e := uuid.Parse(idStr); e == nil {
				ids = append(ids, lid)
			}
		}
		// Reliability: the acceptance-rate denominator, one statement per wave.
		_ = s.repo.IncrementOfferedMany(ctx, ids)
		// Publish the wave's offers concurrently (bounded by the wave size). A seek
		// then costs one publish round-trip instead of one per listener, so a slow
		// Centrifugo can't stretch a single seek to wave size x its timeout while it
		// holds pool connections. Still waits, so every offer is out before the
		// request returns; publishOffer only reads req, so this is race-free.
		var wg sync.WaitGroup
		for _, lid := range ids {
			wg.Add(1)
			go func(lid uuid.UUID) {
				defer wg.Done()
				s.publishOffer(ctx, req, lid)
			}(lid)
		}
		wg.Wait()
		return nil
	}

	s.failRequest(ctx, req, "no_listeners")
	return ErrNoListeners
}

// advance dispatches the next wave after the current one is declined/expired. A
// dry pool is not an error here — the failure has already been published.
func (s *Service) advance(ctx context.Context, req *matchReq) {
	if err := s.dispatchWave(ctx, req); err != nil && !errors.Is(err, ErrNoListeners) {
		// best-effort; transient Redis errors will be retried by the next sweep
		_ = err
	}
}

// releaseIDs drops the offer holds for a set of listener ids held by requestID.
func (s *Service) releaseIDs(ctx context.Context, requestID string, ids []string) {
	for _, idStr := range ids {
		if lid, e := uuid.Parse(idStr); e == nil {
			_ = s.matcher.Release(ctx, lid, requestID)
		}
	}
}

// releaseOutstanding frees every listener currently offered in the request's live
// wave and, when revoke is set, tells each their offer is gone so the incoming-
// offer UI dismisses. The listeners were only reserved (never claimed), so they
// remain online for the next seeker.
func (s *Service) releaseOutstanding(ctx context.Context, req *matchReq, revoke bool) {
	for _, idStr := range req.Outstanding {
		lid, err := uuid.Parse(idStr)
		if err != nil {
			continue
		}
		_ = s.matcher.Release(ctx, lid, req.ID)
		if revoke {
			s.publishRevoked(ctx, lid, req.ID)
		}
	}
}

// failRequest ends a request with no match: it frees + dismisses any outstanding
// offers, releases a held call fee (money safety for async timeouts), records the
// terminal state, and publishes match.failed with the given reason.
func (s *Service) failRequest(ctx context.Context, req *matchReq, reason string) {
	// Own the request's outcome first. If an Accept already won (a listener said
	// yes moments before the deadline), failing now would refund the seeker while
	// that listener delivers the paid call for free, so the accept owns it. A
	// Redis error also backs off; the sweeper retries on its next tick.
	if won, err := s.reqs.claimForMatch(ctx, req.ID); err != nil || !won {
		return
	}
	s.releaseOutstanding(ctx, req, true)
	req.Status = "failed"
	req.FailReason = reason
	req.Outstanding = nil
	_ = s.reqs.save(ctx, req)
	s.reqs.unmarkActive(ctx, req.ID)
	if req.Mode == "call" {
		s.resolveEscrow(ctx, "request", req.ID, uuid.Nil, false)
	}
	s.publishFailed(ctx, req, reason)
}

// Accept is called by the offered listener. It atomically claims them out of the
// pool, creates the active session, and notifies the seeker.
func (s *Service) Accept(ctx context.Context, listenerID uuid.UUID, requestID string) (Result, error) {
	req, err := s.reqs.get(ctx, requestID)
	if err != nil {
		return Result{}, err
	}
	if req.Status != "offered" || !req.hasOutstanding(listenerID.String()) {
		return Result{}, ErrOfferGone
	}
	if err := s.matcher.Claim(ctx, listenerID); err != nil {
		return Result{}, ErrOfferGone // taken by another match or went offline
	}
	// First-accept-wins across the WHOLE wave: the wave offers many listeners at
	// once, so two of them can both pass the "offered" check and each claim
	// themselves out of the pool (distinct keys). This atomic per-request claim is
	// the single-winner tiebreak — a sibling who already won makes this a no-op, so
	// we roll our listener claim back and report the offer gone.
	won, err := s.reqs.claimForMatch(ctx, requestID)
	if err != nil {
		_ = s.SetAvailability(ctx, listenerID, true) // roll back the claim
		return Result{}, err
	}
	if !won {
		_ = s.SetAvailability(ctx, listenerID, true) // a sibling already matched
		return Result{}, ErrOfferGone
	}

	seekerID, err := uuid.Parse(req.SeekerID)
	if err != nil {
		s.reqs.releaseMatchClaim(ctx, req.ID)
		_ = s.SetAvailability(ctx, listenerID, true)
		return Result{}, err
	}
	var intent *string
	if req.Intent != "" {
		intent = &req.Intent
	}
	sess, err := s.repo.Create(ctx, seekerID, listenerID, req.Mode, intent)
	if err != nil {
		// Drop the single-winner claim too, else the request wedges (every later
		// Accept sees it taken) until its deadline sweeper fails it.
		s.reqs.releaseMatchClaim(ctx, req.ID)
		_ = s.SetAvailability(ctx, listenerID, true) // roll back the claim
		return Result{}, err
	}

	// A native call session opens already on a call. Fund and record it BEFORE
	// the match becomes visible to anyone: first the in-progress call record (so
	// EndCall can find the hold), then move the seeker's held fee from the
	// request onto the session. If either fails the call must not run (it would
	// be unfunded or unsettleable), so abort this accept cleanly and leave the
	// request to the next listener. Chat is free and holds nothing.
	if req.Mode == "call" {
		if err := s.reqs.setActiveCall(ctx, sess.ID.String(), activeCall{RefType: "session", RefID: sess.ID.String(), StartUnix: s.now().Unix()}); err != nil {
			s.abortAccept(ctx, sess.ID, req.ID, listenerID)
			return Result{}, err
		}
		if s.escrow != nil && s.fee > 0 {
			if err := s.escrow.Rekey(ctx, "request", req.ID, "session", sess.ID.String()); err != nil {
				// ErrNoEscrow means the request's hold is already gone: never
				// deliver a paid call for free.
				s.reqs.clearActiveCall(ctx, sess.ID.String())
				s.abortAccept(ctx, sess.ID, req.ID, listenerID)
				if errors.Is(err, wallet.ErrNoEscrow) {
					return Result{}, ErrOfferGone
				}
				return Result{}, err
			}
		}
		// Claim the listener's single call slot so a concurrent second seeker
		// can't start another call on them.
		s.reqs.claimListenerCall(ctx, listenerID.String(), sess.ID.String())
	}

	// First-accept-wins: cancel every sibling offer in this wave. Free their
	// holds and tell each losing listener the offer is gone so their incoming-
	// offer UI dismisses; they stay online for the next seeker.
	for _, idStr := range req.Outstanding {
		if idStr == listenerID.String() {
			continue
		}
		if lid, e := uuid.Parse(idStr); e == nil {
			_ = s.matcher.Release(ctx, lid, req.ID)
			s.publishRevoked(ctx, lid, req.ID)
		}
	}

	listenerAlias, _ := s.repo.AliasOf(ctx, listenerID)
	req.Status = "matched"
	req.SessionID = sess.ID.String()
	req.ListenerAlias = listenerAlias
	req.Outstanding = nil
	_ = s.reqs.save(ctx, req)
	s.reqs.unmarkActive(ctx, req.ID)
	_ = s.matcher.Release(ctx, listenerID, req.ID)
	_ = s.repo.IncrementAccepted(ctx, listenerID) // reliability: acceptance-rate numerator
	// Pool membership is derived: recompute it now that a new session exists. A
	// CHAT accept re-adds the listener while they are under the concurrent-chat
	// cap; a CALL accept marks them busy (on a call) and out of the pool.
	_ = s.reconcileAvailability(ctx, listenerID)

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
	if !req.hasOutstanding(listenerID.String()) {
		return ErrOfferGone
	}
	_ = s.matcher.Release(ctx, listenerID, req.ID)
	// One listener passed. If others in the wave are still ringing, keep waiting;
	// only when the whole wave has declined do we escalate to the next wave
	// (Idx already points past this wave's candidates).
	if remaining := req.dropOutstanding(listenerID.String()); remaining == 0 {
		s.advance(ctx, req)
	} else {
		_ = s.reqs.save(ctx, req)
	}
	return nil
}

// RequestView is a seeker's poll-friendly snapshot of their in-flight search,
// so the client has a reliable fallback to the realtime session.matched event.
type RequestView struct {
	Status        string `json:"status"`
	Mode          string `json:"mode"`
	SessionID     string `json:"session_id,omitempty"`
	ListenerAlias string `json:"listener_alias,omitempty"`
	// Reason is the failure cause when Status=="failed" (no_listeners |
	// filtered_empty | timeout), so the poll fallback matches the realtime
	// match.failed event and can offer the "try anyone?" expand prompt.
	Reason string `json:"reason,omitempty"`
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
		Reason:        req.FailReason,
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
	if req.Status != "offered" || !req.hasOutstanding(listenerID.String()) {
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
	switch req.Status {
	case "cancelled", "failed":
		return nil // already over: a second cancel is a harmless no-op
	case "matched":
		return ErrAlreadyMatched
	}
	// Own the outcome before touching money. Exactly one of Accept / Cancel / the
	// sweeper's failRequest can win this claim, so a cancel can never refund the
	// fee of a call a listener has just accepted.
	won, err := s.reqs.claimForMatch(ctx, req.ID)
	if err != nil {
		return err
	}
	if !won {
		if cur, gerr := s.reqs.get(ctx, req.ID); gerr == nil && (cur.Status == "failed" || cur.Status == "cancelled") {
			return nil
		}
		return ErrAlreadyMatched
	}
	// Free + dismiss every offer still ringing for this abandoned search.
	s.releaseOutstanding(ctx, req, true)
	req.Status = "cancelled"
	req.Outstanding = nil
	_ = s.reqs.save(ctx, req)
	s.reqs.unmarkActive(ctx, req.ID)
	// Return the held fee to the seeker's wallet (no session happened).
	if req.Mode == "call" {
		s.resolveEscrow(ctx, "request", req.ID, uuid.Nil, false)
	}
	return nil
}

// Sweep advances offers that timed out and fails requests past their deadline.
// Safe to call repeatedly from a single background goroutine.
func (s *Service) Sweep(ctx context.Context) {
	// No heartbeat pruning: presence is sticky (durable is_online), so an online
	// listener stays matchable across app navigation/background until they toggle
	// off. Only offer/request timeouts are swept.
	ids, err := s.reqs.activeIDs(ctx)
	if err != nil {
		return
	}
	// One MGET round-trip per batch instead of a GET per active request, so a
	// sweep stays well inside its 3s tick at thousands of in-flight searches. A
	// transport error skips this tick (retried next) rather than unmarking every
	// request it failed to read.
	reqs, err := s.reqs.getMany(ctx, ids)
	if err != nil {
		return
	}
	now := s.now().Unix()
	for i, id := range ids {
		req := reqs[i]
		if req == nil {
			s.reqs.unmarkActive(ctx, id) // expired or undecodable
			continue
		}
		if req.Status != "offered" && req.Status != "searching" {
			s.reqs.unmarkActive(ctx, id)
			continue
		}
		if now > req.Deadline {
			// Overall deadline reached: give up (frees outstanding offers + a held
			// call fee) and tell the seeker their search timed out.
			s.failRequest(ctx, req, "timeout")
			continue
		}
		if req.Status == "offered" && now > req.OfferDeadline {
			// Wave window closed with no accept: free + dismiss the wave and ring
			// the next (larger) one.
			s.releaseOutstanding(ctx, req, true)
			req.Outstanding = nil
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
	ended, flipped, err := s.repo.End(ctx, sess.ID)
	if err != nil || !flipped {
		return // already ended by someone else: they own the teardown + counters
	}
	// Refund the seeker. A direct call holds under ("session", id) but a chat
	// escalated to a call holds under its recorded ("call", ...) ref, so resolve
	// the active call as well as the session ref (the other is a no-op).
	s.resolveActiveCall(ctx, ended)
	s.resolveEscrow(ctx, "session", sess.ID.String(), uuid.Nil, false)
	_ = s.repo.IncrementGhostCount(ctx, sess.ListenerID)
	// The listener was unresponsive — take them offline (durable + pool) until
	// they re-announce availability.
	_ = s.SetAvailability(ctx, sess.ListenerID, false)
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
	ticks := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep(ctx)
			s.SweepGhosts(ctx)
			ticks++
			if ticks%escrowReconcileEvery == 0 {
				if n, err := s.ReconcileEscrows(ctx); err != nil {
					slog.Warn("session: escrow reconcile failed", "err", err)
				} else if n > 0 {
					slog.Warn("session: reconciled stranded escrows", "count", n)
				}
			}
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
		"expiresInSec": int(s.waveWindow()),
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

// publishFailed tells the seeker their search ended without a match. reason is
// one of "no_listeners", "filtered_empty" or "timeout" so the client can tailor
// its retry (e.g. offer to relax a gender filter on filtered_empty).
func (s *Service) publishFailed(ctx context.Context, req *matchReq, reason string) {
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
		"reason":    reason,
	})
	_ = s.notifier.Publish(ctx, "user:"+seekerID.String(), payload)
}

// publishRevoked tells a losing listener their incoming offer is gone (a sibling
// in the same wave accepted, the seeker cancelled, or the wave window closed) so
// their incoming-offer UI dismisses.
func (s *Service) publishRevoked(ctx context.Context, listenerID uuid.UUID, requestID string) {
	if s.notifier == nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"type":      "session.offer_revoked",
		"requestId": requestID,
	})
	_ = s.notifier.Publish(ctx, "user:"+listenerID.String(), payload)
}

// publishPresence broadcasts a listener's online/offline transition to the
// reserved presence:listeners channel so future consumers get live presence.
func (s *Service) publishPresence(ctx context.Context, listenerID uuid.UUID, state string) {
	if s.notifier == nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"type":       "presence",
		"listenerId": listenerID.String(),
		"state":      state,
	})
	_ = s.notifier.Publish(ctx, "presence:listeners", payload)
}

// publishSessionPresence fans an account's presence transition onto the session
// channel of each of their LIVE threads, so the peer's chat header updates:
// {type:"presence","state":<state>,"accountId":<id>,"lastSeen"?:<iso>}. state is
// "online" (available / back from a call), "busy" (on a call), or "offline"
// (went offline) — lastSeen is stamped only for offline, where "last seen" is
// meaningful. accountId lets a client ignore its own echo on a shared channel.
// This is the per-conversation reshape of the global presence:listeners event.
// Best-effort.
func (s *Service) publishSessionPresence(ctx context.Context, accountID uuid.UUID, state string) {
	if s.notifier == nil {
		return
	}
	ids, err := s.repo.ActiveSessionIDs(ctx, accountID)
	if err != nil || len(ids) == 0 {
		return
	}
	m := map[string]any{
		"type":      "presence",
		"state":     state,
		"accountId": accountID.String(),
	}
	if state == "offline" {
		m["lastSeen"] = s.now().UTC().Format(time.RFC3339)
	}
	payload, err := json.Marshal(m)
	if err != nil {
		return
	}
	for _, sid := range ids {
		_ = s.notifier.Publish(ctx, "session:"+sid.String(), payload)
	}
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
	ended, flipped, err := s.repo.End(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	// Only the caller that actually ended the session runs the one-shot teardown
	// (outcome, reliability counters, fee). A concurrent second End sees
	// flipped=false and skips it, so counters are never double-applied; the fee
	// moves are idempotent regardless, and any that fail are re-driven by
	// ReconcileEscrows.
	if flipped {
		// Capture the outcome (the moat data) for every ended session.
		_ = s.repo.RecordOutcome(ctx, sessionID, sess.SeekerID, sess.ListenerID, ended.EngagedAt != nil, ended.DurationSec, sess.Mode)
		if ended.EngagedAt != nil {
			_ = s.repo.IncrementSessionCount(ctx, sess.ListenerID) // the listener showed up
		} else {
			_ = s.repo.IncrementGhostCount(ctx, sess.ListenerID) // accepted, never engaged
		}
		// Settle (engaged) or refund (ghost) the live call's fee via its RECORDED
		// ref: a direct call holds under ("session", id), a chat escalated to a
		// call under ("call", ...). A pure chat has no active call: nothing moves.
		s.resolveActiveCall(ctx, ended)
	}
	// The thread is gone: free the listener's call slot (a direct-call session
	// ending here must release it, else they stay "busy" for the lock's TTL) and
	// recompute pool membership under the cap/busy rules (ending a chat frees a
	// slot). Replaces the old unconditional re-add so the derived rules apply.
	s.reqs.releaseListenerCall(ctx, sess.ListenerID.String(), sessionID.String())
	_ = s.reconcileAvailability(ctx, sess.ListenerID)
	// Drop a "Call ended" chip into the thread when a voice call closes (WhatsApp
	// style). Best-effort + idempotent, so it never blocks or double-posts.
	if flipped && ended.Mode == "call" && s.callEvents != nil {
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
	ended, flipped, err := s.repo.End(ctx, sessionID)
	if err != nil {
		return err
	}
	// Settle the live call's escrow so a report during a paid call never strands
	// the held fee until its Redis TTL. Same engaged rule EndCall/End use: if the
	// listener engaged (showed up) the fee settles to them, otherwise it is
	// refunded to the seeker. Guarded by wasActive so a report on an
	// already-ended session is a no-op (never double-settles); a chat thread has
	// no active call, so hasCall is false and escrow is untouched. Always clear
	// the activeCall key so nothing dangles.
	if flipped {
		if hadCall := s.resolveActiveCall(ctx, ended); hadCall && ended.EngagedAt != nil {
			_ = s.repo.IncrementSessionCount(ctx, sess.ListenerID)
		}
	}
	// Free the listener's call slot (if this session held one) and recompute pool
	// membership: the terminated thread no longer counts toward the chat cap.
	s.reqs.releaseListenerCall(ctx, sess.ListenerID.String(), sessionID.String())
	_ = s.reconcileAvailability(ctx, sess.ListenerID)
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
	if flipped && ended.Mode == "call" && s.callEvents != nil {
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
	// The listener can always start a call. A SEEKER may start one only when the
	// listener has granted the standing "call anytime" permission for this thread
	// (see GrantCall). The escrow below still holds the SEEKER's fee either way, so
	// a seeker-initiated call follows the exact same hold/settle/refund path.
	if accountID == sess.SeekerID && !s.reqs.callGranted(ctx, sessionID.String()) {
		return ErrCallNotGranted
	}
	if sess.Mode != "call" {
		// Serialize the chat->call escalation: two concurrent taps both see
		// mode!="call" here, so without this lock each would Hold a distinct escrow
		// ref and setActiveCall would keep only the last, stranding the first hold
		// forever. The winner escalates; a loser treats it as "a call is already
		// starting" (nil) so a double-tap is a harmless no-op, not a double charge.
		if !s.reqs.claimCallStart(ctx, sessionID.String()) {
			return nil
		}
		// Release as soon as this escalation resolves (success or rollback) so a
		// legitimate later call on the same thread isn't blocked; the lock's TTL is
		// only a crash backstop.
		defer s.reqs.releaseCallStart(ctx, sessionID.String())
		// Re-read under the claim: a racing StartCall may have escalated AND released
		// between our initial snapshot (taken before the claim) and now, so our
		// sess.Mode could be a stale "chat". Bail if the thread is already on a call
		// so we never hold a second fee off the stale snapshot.
		if fresh, ferr := s.repo.Get(ctx, sessionID); ferr == nil && fresh.Mode == "call" {
			return nil
		}
		// One call at a time: refuse if this listener is already on a call in a
		// DIFFERENT session. Checked BEFORE any escrow Balance/Hold below, so a
		// rejected second call moves NO money. Idempotent for this same session
		// (a re-entry re-owns its own lock). The claim is released on every exit
		// path that tears the call down (EndCall/DeclineCall/End/terminate) or on
		// the SetMode rollback just below.
		if !s.reqs.claimListenerCall(ctx, sess.ListenerID.String(), sessionID.String()) {
			return ErrListenerOnCall
		}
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
			// Roll back the just-made hold AND the call-slot claim so a failed
			// escalation costs nothing and never wedges the listener out of calls.
			if s.escrow != nil && s.fee > 0 {
				_ = s.escrow.Release(ctx, "call", callRef)
			}
			s.reqs.releaseListenerCall(ctx, sess.ListenerID.String(), sessionID.String())
			_ = s.reconcileAvailability(ctx, sess.ListenerID)
			return err
		}
		// Record the in-progress call so EndCall settles this exact escrow. If the
		// record can't be written EndCall could never find this hold, so undo the
		// whole escalation (refund, back to chat, free the call slot) instead of
		// running a call whose fee would be stranded.
		if err := s.reqs.setActiveCall(ctx, sessionID.String(), activeCall{RefType: "call", RefID: callRef, StartUnix: s.now().Unix()}); err != nil {
			s.resolveEscrow(ctx, "call", callRef, uuid.Nil, false)
			_ = s.repo.SetMode(ctx, sessionID, "chat")
			s.reqs.releaseListenerCall(ctx, sess.ListenerID.String(), sessionID.String())
			_ = s.reconcileAvailability(ctx, sess.ListenerID)
			return err
		}
		// On a call now: recompute pool membership (busy => out of the pool).
		_ = s.reconcileAvailability(ctx, sess.ListenerID)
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
	// The listener is now on a call: mark them busy across their live threads so
	// other seekers' chat headers reflect it (they come back to "online" when the
	// call ends via EndCall's return-to-pool). Best-effort.
	s.publishSessionPresence(ctx, sess.ListenerID, "busy")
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
	// Atomically TAKE the active-call record: when both parties hang up at once
	// only one caller gets it, so the fee is resolved and the session counted
	// exactly once; the other just runs the idempotent chat revert below.
	ac, hasCall := s.reqs.takeActiveCall(ctx, sessionID.String())
	if hasCall && ac.StartUnix > 0 {
		if d := s.now().Unix() - ac.StartUnix; d > 0 {
			dur = int(d)
		}
	}
	// Settle this call's escrow: pay the listener if they engaged (showed up),
	// otherwise refund the seeker. Retried and never blocks teardown; if it still
	// fails, ReconcileEscrows re-drives the same decision.
	if hasCall {
		engaged := sess.EngagedAt != nil
		s.resolveEscrow(ctx, ac.RefType, ac.RefID, sess.ListenerID, engaged)
		if engaged && s.escrow != nil && s.fee > 0 {
			_ = s.repo.IncrementSessionCount(ctx, sess.ListenerID)
		}
	}

	// Revert to chat so the thread persists and messaging continues.
	_ = s.repo.SetMode(ctx, sessionID, "chat")
	// The call is over: free the listener's call slot and recompute pool
	// membership (the reverted chat now counts toward the cap; if they are under
	// it they are matchable again). Then republish presence so peers' chat headers
	// flip from "busy" back to "online".
	s.reqs.releaseListenerCall(ctx, sess.ListenerID.String(), sessionID.String())
	_ = s.reconcileAvailability(ctx, sess.ListenerID)
	s.publishSessionPresence(ctx, sess.ListenerID, "online")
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

// DeclineCall is the seeker tapping "Stay on chat" on a listener-initiated call
// before it connects. It undoes the StartCall escalation: it RELEASES (refunds)
// the call hold — no call happened, so it is never settled to the listener —
// reverts the thread to chat, tells both clients the call was declined, and drops
// a "seeker wants to chat" system chip into the thread. Only the seeker may
// decline. Idempotent + safe: a no-op if the thread isn't currently on a call
// (already ended / never escalated).
func (s *Service) DeclineCall(ctx context.Context, sessionID, seekerID uuid.UUID) (Session, error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	if seekerID != sess.SeekerID {
		// Only the seeker declines a call; the listener would use EndCall.
		return Session{}, ErrForbidden
	}
	if sess.Status != "active" || sess.Mode != "call" {
		// Not on a live call (already declined/ended, or a plain chat thread).
		return sess, nil
	}

	// Release this call's escrow: no call took place, so the seeker's hold is
	// refunded (NEVER settled to the listener). Best-effort; a wallet hiccup must
	// not block the teardown.
	if ac, hasCall := s.reqs.getActiveCall(ctx, sessionID.String()); hasCall {
		if s.escrow != nil && s.fee > 0 {
			_ = s.escrow.Release(ctx, ac.RefType, ac.RefID)
		}
	}
	s.reqs.clearActiveCall(ctx, sessionID.String())
	// The (aborted) call frees the listener's call slot: release it and recompute
	// pool membership so the reverted chat thread applies the cap/busy rules.
	s.reqs.releaseListenerCall(ctx, sess.ListenerID.String(), sessionID.String())
	_ = s.reconcileAvailability(ctx, sess.ListenerID)

	// Revert the thread to chat so messaging continues (StartCall flipped it).
	_ = s.repo.SetMode(ctx, sessionID, "chat")

	// Post a persistent "seeker wants to chat" chip so both sides see it in history
	// (rendered centered from event:"call_declined"). Best-effort + idempotent.
	if s.callEvents != nil {
		_ = s.callEvents.EmitCallEvent(ctx, sessionID, "call_declined", 0)
	}
	// Tell both clients to drop the ringing/call UI and return to the chat.
	if s.notifier != nil {
		payload, _ := json.Marshal(map[string]any{
			"type":      "call.declined",
			"sessionId": sessionID.String(),
			"mode":      "chat",
		})
		_ = s.notifier.Publish(ctx, "session:"+sessionID.String(), payload)
	}
	// The listener is no longer busy on this (aborted) call.
	s.publishSessionPresence(ctx, sess.ListenerID, "online")
	sess.Mode = "chat"
	return sess, nil
}

// MessageGate reports, in a single session lookup, whether senderID is a member
// of a thread AND whether the thread still accepts new messages. A thread is open
// only while it is active (a terminated/ended thread is closed) and the two
// members share no permanent never-match bar (a report closes messaging both
// ways). Backs the realtime send gate for the persistent-thread model: a member
// may message anytime the thread is open, with no live-session/call precondition.
func (s *Service) MessageGate(ctx context.Context, sessionID, senderID uuid.UUID) (member, open bool, err error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return false, false, err
	}
	if senderID != sess.SeekerID && senderID != sess.ListenerID {
		return false, false, nil
	}
	if sess.Status != "active" {
		return true, false, nil // member, but the thread is closed
	}
	// A report bars the pair permanently (never_match, folded into the block
	// lookup): refuse messaging even on a still-active sibling thread.
	if s.blocks != nil {
		if blocked, berr := s.blocks.Blocked(ctx, sess.SeekerID); berr == nil && blocked[sess.ListenerID] {
			return true, false, nil
		}
	}
	return true, true, nil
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
		// The listener opened this thread: record presence so the ghost sweeper
		// won't tear a chat down while they compose their first reply. Presence
		// only, never engagement, so it can't make a call-ghosting listener paid.
		s.repo.MarkListenerSeen(ctx, sessionID, accountID)
	}
	alias, _ := s.repo.AliasOf(ctx, counterpart)
	// Hydrate the standing call grant so the seeker's Call button reflects the
	// current permission on load (not only after a live call.grant event).
	granted := s.reqs.callGranted(ctx, sessionID.String())
	sess.CallGrant = &granted
	return Result{Session: sess, ListenerAlias: alias}, nil
}

// Connections returns the account's reconnectable conversations across both
// roles: the listeners they've sought (as_listener false) and the seekers
// they've listened to (as_listener true), unified and most-recent first.
func (s *Service) Connections(ctx context.Context, accountID uuid.UUID, limit int) ([]Connection, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return s.repo.Connections(ctx, accountID, limit)
}

// GrantCall records (or revokes) the LISTENER's standing "let the seeker start a
// call anytime" permission for a thread, and publishes call.grant on the session
// channel so the seeker's UI shows/hides its Call button. Only the listener may
// set it (the seeker can't grant themselves call rights). It never touches money:
// a seeker-initiated call still holds/settles the fee exactly like any other call
// (see StartCall). Returns the session for the caller's view.
func (s *Service) GrantCall(ctx context.Context, accountID, sessionID uuid.UUID, granted bool) (Session, error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	if accountID != sess.ListenerID {
		// Listener-only: a seeker (or a non-member) can't grant call rights.
		return Session{}, ErrForbidden
	}
	s.reqs.setCallGrant(ctx, sessionID.String(), granted)
	if s.notifier != nil {
		payload, _ := json.Marshal(map[string]any{
			"type":      "call.grant",
			"sessionId": sessionID.String(),
			"granted":   granted,
		})
		_ = s.notifier.Publish(ctx, "session:"+sessionID.String(), payload)
	}
	return sess, nil
}

// Leave marks that a participant stepped away from a chat thread WITHOUT ending
// it (the thread stays open for async messaging). It publishes an "offline"
// presence for the leaver on the thread's session channel (so the peer's chat
// header updates) and posts a persistent "left" system chip into the thread (so
// history shows someone stepped away). Only a member may leave. Idempotent: the
// system chip dedupes on (session, event) and re-publishing presence is harmless.
func (s *Service) Leave(ctx context.Context, accountID, sessionID uuid.UUID) error {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	if accountID != sess.SeekerID && accountID != sess.ListenerID {
		return ErrForbidden
	}
	// Presence offline for the leaver on THIS thread only (publishSessionPresence
	// fans across every thread; a leave is per-conversation, so publish directly).
	if s.notifier != nil {
		payload, _ := json.Marshal(map[string]any{
			"type":      "presence",
			"state":     "offline",
			"accountId": accountID.String(),
			"lastSeen":  s.now().UTC().Format(time.RFC3339),
		})
		_ = s.notifier.Publish(ctx, "session:"+sessionID.String(), payload)
	}
	// Durable + live "left" chip. Reuses the call-event path (idempotent via the
	// (session, event) dedup). Does NOT end/terminate the thread.
	if s.callEvents != nil {
		_ = s.callEvents.EmitCallEvent(ctx, sessionID, "left", 0)
	}
	// A leave never changes the thread's active state, so pool membership should
	// not move; recompute anyway (harmless) so any drift is corrected.
	_ = s.reconcileAvailability(ctx, sess.ListenerID)
	return nil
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

// resolveEscrow settles one held fee to the listener (settle=true) or refunds it
// to the seeker. Teardown must never silently drop a money move, nor let a
// client hanging up cancel it midway, so this runs detached from the caller's
// context (bounded), retries transient faults, and treats "already resolved" or
// "no such hold" as done (Settle/Release are idempotent). If it still fails the
// fee stays held and ReconcileEscrows re-drives the same decision later.
func (s *Service) resolveEscrow(ctx context.Context, refType, refID string, listener uuid.UUID, settle bool) {
	if s.escrow == nil || s.fee <= 0 {
		return
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if settle {
			err = s.escrow.Settle(wctx, refType, refID, listener)
		} else {
			err = s.escrow.Release(wctx, refType, refID)
		}
		if err == nil || errors.Is(err, wallet.ErrNoEscrow) {
			return
		}
		if wctx.Err() != nil {
			break
		}
		time.Sleep(time.Duration(50*(attempt+1)) * time.Millisecond)
	}
	slog.Error("session: escrow resolution failed, reconciler will retry",
		"err", err, "ref_type", refType, "ref_id", refID, "settle", settle)
}

// resolveActiveCall settles (engaged) or refunds the session's in-progress call,
// if it has one, by the same engaged rule every teardown uses, and removes the
// record. Reports whether there was a call.
func (s *Service) resolveActiveCall(ctx context.Context, sess Session) bool {
	ac, has := s.reqs.takeActiveCall(ctx, sess.ID.String())
	if !has {
		return false
	}
	s.resolveEscrow(ctx, ac.RefType, ac.RefID, sess.ListenerID, sess.EngagedAt != nil)
	return true
}

// abortAccept undoes an Accept that won the request but could not safely start
// its session: it deletes the never-shown session row, drops the single-winner
// claim so the request can still be matched (or cancelled / failed) by someone
// else, and returns the listener to the pool.
func (s *Service) abortAccept(ctx context.Context, sessionID uuid.UUID, requestID string, listenerID uuid.UUID) {
	if err := s.repo.Abort(ctx, sessionID); err != nil {
		slog.Error("session: abort accept: delete session", "err", err, "session", sessionID)
	}
	s.reqs.releaseMatchClaim(ctx, requestID)
	_ = s.SetAvailability(ctx, listenerID, true)
}

// escrowReconcileGrace is how old a held fee must be before the reconciler may
// touch it. It comfortably exceeds a request's whole lifetime (the 120s deadline
// plus escalation) and any teardown; live calls are skipped explicitly (their
// active-call record references the hold), so money in use is never resolved.
const escrowReconcileGrace = 10 * time.Minute

// escrowReconcileEvery runs the reconciler once per this many sweeper ticks
// (about once a minute at the 3s sweep interval).
const escrowReconcileEvery = 20

// heldEscrowScanner is implemented by *wallet.Repo. Kept optional so escrow
// fakes need not implement it.
type heldEscrowScanner interface {
	HeldEscrows(ctx context.Context, olderThan time.Duration, limit int) ([]wallet.HeldEscrow, error)
}

// ReconcileEscrows is the backstop for any teardown whose money move failed or
// never ran (crash or DB fault between steps). It finds fees still held past the
// grace window and re-drives the decision the teardown would have made:
//   - request-keyed holds: a funded session always re-keys its hold (Accept aborts
//     if it can't), so a request hold past the grace window is an orphan and is
//     refunded. A legacy strand whose request matched a session is resolved by
//     that session's engaged rule instead, so its listener is still paid.
//   - session/call-keyed holds: skipped while that call is live; otherwise settled
//     to the listener if the session was engaged, else refunded to the seeker.
//
// Idempotent and safe alongside live traffic. Returns how many were resolved.
func (s *Service) ReconcileEscrows(ctx context.Context) (int, error) {
	if s.escrow == nil || s.fee <= 0 {
		return 0, nil
	}
	sc, ok := s.escrow.(heldEscrowScanner)
	if !ok {
		return 0, nil
	}
	held, err := sc.HeldEscrows(ctx, escrowReconcileGrace, 200)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range held {
		switch e.RefType {
		case "request":
			req, gerr := s.reqs.get(ctx, e.RefID)
			if gerr == nil && (req.Status == "searching" || req.Status == "offered") {
				continue // still in flight (not expected past the grace window)
			}
			if gerr == nil && req.Status == "matched" && req.SessionID != "" {
				if sid, perr := uuid.Parse(req.SessionID); perr == nil {
					if sess, serr := s.repo.Get(ctx, sid); serr == nil {
						s.resolveEscrow(ctx, e.RefType, e.RefID, sess.ListenerID, sess.EngagedAt != nil)
						n++
						continue
					}
				}
			}
			s.resolveEscrow(ctx, e.RefType, e.RefID, uuid.Nil, false)
			n++
		case "session", "call":
			sidStr := e.RefID
			if e.RefType == "call" {
				if i := strings.IndexByte(sidStr, ':'); i > 0 {
					sidStr = sidStr[:i]
				}
			}
			sid, perr := uuid.Parse(sidStr)
			if perr != nil {
				continue
			}
			sess, serr := s.repo.Get(ctx, sid)
			if errors.Is(serr, ErrSessionNotFound) {
				s.resolveEscrow(ctx, e.RefType, e.RefID, uuid.Nil, false) // no session: refund
				n++
				continue
			}
			if serr != nil {
				continue
			}
			if sess.Status == "active" {
				if ac, live := s.reqs.getActiveCall(ctx, sid.String()); live && ac.RefType == e.RefType && ac.RefID == e.RefID {
					continue // that call is still running
				}
			}
			s.resolveEscrow(ctx, e.RefType, e.RefID, sess.ListenerID, sess.EngagedAt != nil)
			n++
		}
	}
	return n, nil
}
