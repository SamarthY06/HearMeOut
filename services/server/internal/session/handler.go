package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// ListenerCap reports whether an account is a verified listener (capability to
// go available). Implemented by profile.Repo.
type ListenerCap interface {
	IsVerifiedListener(ctx context.Context, id uuid.UUID) (bool, error)
}

// Handler exposes session HTTP endpoints. All routes require authentication.
type Handler struct {
	svc      *Service
	authMW   func(http.Handler) http.Handler
	gate     func(http.Handler) http.Handler // strong: listener go-online (verified)
	seekGate func(http.Handler) http.Handler // light: seeker search (email)
	cap      ListenerCap
}

// NewHandler builds the session handler. authMW protects every route. Asymmetric
// gating: `gate` (strong identity verification) restricts LISTENER go-online;
// `seekGate` (light email check) restricts SEEKER search. Either may be nil
// (then it's a no-op). cap gates listener-only actions by capability.
func NewHandler(svc *Service, authMW, gate, seekGate func(http.Handler) http.Handler, cap ListenerCap) *Handler {
	noop := func(next http.Handler) http.Handler { return next }
	if gate == nil {
		gate = noop
	}
	if seekGate == nil {
		seekGate = noop
	}
	return &Handler{svc: svc, authMW: authMW, gate: gate, seekGate: seekGate, cap: cap}
}

// RegisterRoutes mounts authenticated session routes. Connecting and going
// available are additionally verification-gated.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/listener/availability", h.authMW(h.gate(http.HandlerFunc(h.setAvailability))))
	// Hydrate the mobile online/offline toggle on mount (auth only; a read of the
	// caller's own durable presence).
	mux.Handle("GET /v1/listener/availability", h.authMW(http.HandlerFunc(h.getAvailability)))
	// Heartbeat is high-frequency: auth only, no verification DB lookup (already
	// enforced at go-online).
	mux.Handle("POST /v1/listener/heartbeat", h.authMW(http.HandlerFunc(h.heartbeat)))
	mux.Handle("GET /v1/listener/offer", h.authMW(http.HandlerFunc(h.pendingOffer)))
	mux.Handle("POST /v1/sessions", h.authMW(h.seekGate(http.HandlerFunc(h.request))))
	mux.Handle("GET /v1/requests/{id}", h.authMW(http.HandlerFunc(h.getRequest)))
	mux.Handle("POST /v1/requests/{id}/accept", h.authMW(http.HandlerFunc(h.accept)))
	mux.Handle("POST /v1/requests/{id}/decline", h.authMW(http.HandlerFunc(h.decline)))
	mux.Handle("POST /v1/requests/{id}/cancel", h.authMW(http.HandlerFunc(h.cancel)))
	mux.Handle("GET /v1/sessions/{id}", h.authMW(http.HandlerFunc(h.get)))
	mux.Handle("POST /v1/sessions/{id}/end", h.authMW(http.HandlerFunc(h.end)))
	mux.Handle("POST /v1/sessions/{id}/call/start", h.authMW(http.HandlerFunc(h.startCall)))
	mux.Handle("POST /v1/sessions/{id}/call/grant", h.authMW(http.HandlerFunc(h.grantCall)))
	mux.Handle("POST /v1/sessions/{id}/call/decline", h.authMW(http.HandlerFunc(h.declineCall)))
	mux.Handle("POST /v1/sessions/{id}/call/end", h.authMW(http.HandlerFunc(h.endCall)))
	mux.Handle("POST /v1/sessions/{id}/leave", h.authMW(http.HandlerFunc(h.leave)))
	mux.Handle("POST /v1/sessions/{id}/feedback", h.authMW(http.HandlerFunc(h.feedback)))
	mux.Handle("GET /v1/connections", h.authMW(http.HandlerFunc(h.connections)))
}

type availabilityBody struct {
	Available bool `json:"available"`
}

type requestBody struct {
	Mode                string   `json:"mode"`
	PreferredListenerID string   `json:"preferred_listener_id,omitempty"`
	Intent              string   `json:"intent,omitempty"`
	GenderPref          string   `json:"gender_pref,omitempty"`
	Topics              []string `json:"topics,omitempty"`
}

// validGenderPref allows an empty/"any" preference (no bias) or a specific
// gender that becomes a hard filter.
var validGenderPref = map[string]bool{
	"": true, "any": true, "female": true, "male": true, "nonbinary": true,
}

type feedbackBody struct {
	Sentiment      string   `json:"sentiment"` // "up" | "down"
	WouldReconnect bool     `json:"would_reconnect"`
	Tags           []string `json:"tags,omitempty"`
}

type callGrantBody struct {
	Granted bool `json:"granted"`
}

func (h *Handler) setAvailability(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	if h.cap != nil {
		ok, err := h.cap.IsVerifiedListener(r.Context(), p.AccountID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "could not check listener status")
			return
		}
		if !ok {
			writeErr(w, http.StatusForbidden, "not_a_listener", "become a verified listener first")
			return
		}
	}
	var body availabilityBody
	if !decode(w, r, &body) {
		return
	}
	// Consent gate (server-side belt-and-suspenders over the client redirect): a
	// listener must have accepted the listener agreement before going online.
	// Only enforced on go-online; going offline is never blocked.
	if body.Available {
		ok, err := h.svc.ListenerAgreementAccepted(r.Context(), p.AccountID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "could not check listener agreement")
			return
		}
		if !ok {
			writeErr(w, http.StatusForbidden, "listener_agreement_required", "Please accept the listener responsibilities to go online.")
			return
		}
	}
	if err := h.svc.SetAvailability(r.Context(), p.AccountID, body.Available); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not update availability")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"available": body.Available})
}

// getAvailability returns the caller's durable online state so the mobile toggle
// can hydrate on mount: {"available": bool, "since": string|null}.
func (h *Handler) getAvailability(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	online, since, err := h.svc.Availability(r.Context(), p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not read availability")
		return
	}
	resp := map[string]any{"available": online, "since": nil}
	if since != nil {
		resp["since"] = since.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, resp)
}

// heartbeat refreshes the caller's listener presence. Returns whether they are
// still in the pool; false tells the client to re-go-online.
func (h *Handler) heartbeat(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	present, err := h.svc.Heartbeat(r.Context(), p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not record heartbeat")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"available": present})
}

func (h *Handler) request(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	// Any authenticated account may seek (dual-mode identity).
	var body requestBody
	if !decode(w, r, &body) {
		return
	}
	var preferred *uuid.UUID
	if body.PreferredListenerID != "" {
		id, err := uuid.Parse(body.PreferredListenerID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_input", "invalid preferred_listener_id")
			return
		}
		preferred = &id
	}
	var intent *string
	if t := trimIntent(body.Intent); t != "" {
		intent = &t
	}
	if !validGenderPref[body.GenderPref] {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid gender_pref")
		return
	}
	res, err := h.svc.Request(r.Context(), p.AccountID, body.Mode, body.GenderPref, body.Topics, intent, preferred)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	// 202: the search has started; the seeker waits on their user channel for the
	// match outcome (no session exists until a listener accepts).
	writeJSON(w, http.StatusAccepted, res)
}

func (h *Handler) pendingOffer(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	ov, err := h.svc.PendingOffer(r.Context(), p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not check offers")
		return
	}
	if ov == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (h *Handler) getRequest(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	v, err := h.svc.GetRequest(r.Context(), p.AccountID, r.PathValue("id"))
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) accept(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	res, err := h.svc.Accept(r.Context(), p.AccountID, r.PathValue("id"))
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *Handler) decline(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	if err := h.svc.Decline(r.Context(), p.AccountID, r.PathValue("id")); err != nil {
		writeSvcErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	if err := h.svc.Cancel(r.Context(), p.AccountID, r.PathValue("id")); err != nil {
		writeSvcErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) feedback(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	var body feedbackBody
	if !decode(w, r, &body) {
		return
	}
	sentiment := 1
	switch body.Sentiment {
	case "up":
		sentiment = 1
	case "down":
		sentiment = -1
	default:
		writeErr(w, http.StatusBadRequest, "invalid_input", "sentiment must be up or down")
		return
	}
	if err := h.svc.SubmitFeedback(r.Context(), id, p.AccountID, sentiment, body.WouldReconnect, body.Tags); err != nil {
		writeSvcErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	res, err := h.svc.Get(r.Context(), p.AccountID, id)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) end(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	sess, err := h.svc.End(r.Context(), p.AccountID, id)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

func (h *Handler) startCall(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	if err := h.svc.StartCall(r.Context(), p.AccountID, id); err != nil {
		writeSvcErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// grantCall records the LISTENER's standing "let the seeker start a call
// anytime" permission (body {"granted": bool}) and broadcasts call.grant so the
// seeker's Call button appears/disappears. Listener-only (enforced in the
// service); a seeker/non-member gets 403 forbidden.
func (h *Handler) grantCall(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	var body callGrantBody
	if !decode(w, r, &body) {
		return
	}
	sess, err := h.svc.GrantCall(r.Context(), p.AccountID, id, body.Granted)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

// leave marks the caller as having stepped away from a chat thread: it posts a
// "left" system chip + an offline presence on the session channel, without
// ending the thread (async messaging continues). Member-only.
func (h *Handler) leave(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	if err := h.svc.Leave(r.Context(), p.AccountID, id); err != nil {
		writeSvcErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// declineCall is the seeker tapping "Stay on chat" on a listener-initiated call:
// it refunds the call hold, reverts the thread to chat, and returns the session.
func (h *Handler) declineCall(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	sess, err := h.svc.DeclineCall(r.Context(), id, p.AccountID)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

// endCall ends the voice call but keeps the session thread alive (persistent
// thread): the parties drop back into their chat and can call again later.
func (h *Handler) endCall(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	sess, err := h.svc.EndCall(r.Context(), p.AccountID, id)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

func (h *Handler) connections(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	conns, err := h.svc.Connections(r.Context(), p.AccountID, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load connections")
		return
	}
	if conns == nil {
		conns = []Connection{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": conns})
}

// --- helpers ---

// trimIntent trims and caps the seeker's free-text intent.
func trimIntent(s string) string {
	s = strings.TrimSpace(s)
	const max = 280
	if len(s) > max {
		s = s[:max]
	}
	return s
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// writeInsufficient writes a 402 insufficient_balance body enriched with the
// price that couldn't be covered and the current wallet balance, so the client
// can show "you need ₹X, you have ₹Y".
func writeInsufficient(w http.ResponseWriter, msg string, requiredPaise, balancePaise int64) {
	writeJSON(w, http.StatusPaymentRequired, map[string]any{
		"error":          map[string]string{"code": "insufficient_balance", "message": msg},
		"required_paise": requiredPaise,
		"balance_paise":  balancePaise,
	})
}

func writeSvcErr(w http.ResponseWriter, err error) {
	// Insufficient balance carries the amounts so the client can render its
	// top-up screen. errors.As unwraps to the enriched value.
	var insuff *InsufficientBalanceError
	if errors.As(err, &insuff) {
		writeInsufficient(w, "add money to your wallet to continue", insuff.RequiredPaise, insuff.BalancePaise)
		return
	}
	switch {
	case errors.Is(err, ErrInvalidMode):
		writeErr(w, http.StatusBadRequest, "invalid_mode", "mode must be chat or call")
	case errors.Is(err, ErrNoListeners):
		writeErr(w, http.StatusServiceUnavailable, "no_listeners", "no listeners available right now")
	case errors.Is(err, ErrFilteredEmpty):
		writeErr(w, http.StatusServiceUnavailable, "filtered_empty", "no listeners match your filters right now")
	case errors.Is(err, ErrCallNotGranted):
		writeErr(w, http.StatusForbidden, "call_not_granted", "the listener hasn't enabled calls in this chat yet")
	case errors.Is(err, ErrAlreadyMatched):
		writeErr(w, http.StatusConflict, "already_matched", "A listener just accepted. Your session is starting.")
	case errors.Is(err, ErrListenerOnCall):
		writeErr(w, http.StatusConflict, "listener_on_call", "This listener is on another call right now.")
	case errors.Is(err, ErrInsufficientBalance):
		writeErr(w, http.StatusPaymentRequired, "insufficient_balance", "add money to your wallet to continue")
	case errors.Is(err, ErrWaitlisted):
		writeErr(w, http.StatusForbidden, "waitlisted", "you're on the waitlist — we'll let you in soon")
	case errors.Is(err, ErrSeekerAgreementRequired):
		writeErr(w, http.StatusForbidden, "seeker_agreement_required", "Please accept the seeker agreement to continue.")
	case errors.Is(err, ErrListenerAgreementRequired):
		writeErr(w, http.StatusForbidden, "listener_agreement_required", "Please accept the listener responsibilities to go online.")
	case errors.Is(err, ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden", "you are not part of this session")
	case errors.Is(err, ErrSessionNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "session not found")
	case errors.Is(err, ErrRequestNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "request not found or expired")
	case errors.Is(err, ErrOfferGone):
		writeErr(w, http.StatusConflict, "offer_gone", "this offer is no longer available")
	default:
		writeErr(w, http.StatusInternalServerError, "internal", "something went wrong")
	}
}
