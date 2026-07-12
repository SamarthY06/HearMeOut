package aicompanion

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Handler exposes the AI companion endpoints (authenticated).
type Handler struct {
	svc    *Service
	authMW func(http.Handler) http.Handler
}

// NewHandler builds the AI companion handler.
func NewHandler(svc *Service, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{svc: svc, authMW: authMW}
}

// RegisterRoutes mounts the routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/ai/config", h.authMW(http.HandlerFunc(h.config)))
	mux.Handle("POST /v1/ai/start", h.authMW(http.HandlerFunc(h.start)))
	mux.Handle("POST /v1/ai/{id}/tick", h.authMW(http.HandlerFunc(h.tick)))
	mux.Handle("POST /v1/ai/{id}/stop", h.authMW(http.HandlerFunc(h.stop)))
}

// config tells the client whether the AI is available + the per-minute price
// (for the live cost meter and the fallback "Talk to our AI" card).
func (h *Handler) config(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":            h.svc.Enabled(),
		"rate_paise_per_min": h.svc.RatePerMin(),
	})
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body struct {
		Persona        string `json:"persona"`
		Language       string `json:"language"`
		ConversationID string `json:"conversation_id"` // optional: resume this conversation
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	convID := uuid.Nil
	if body.ConversationID != "" {
		parsed, err := uuid.Parse(body.ConversationID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_input", "invalid conversation_id")
			return
		}
		convID = parsed
	}
	res, err := h.svc.Start(r.Context(), p.AccountID, body.Persona, body.Language, convID)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"session_id":         res.SessionID.String(),
		"conversation_id":    res.ConversationID.String(),
		"resumed":            res.Resumed,
		"rate_paise_per_min": h.svc.RatePerMin(),
	})
}

func (h *Handler) tick(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		MinuteIndex int `json:"minute_index"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	res, err := h.svc.Tick(r.Context(), p.AccountID, id, body.MinuteIndex)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) stop(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, _ := auth.PrincipalFrom(r.Context())
	if err := h.svc.Stop(r.Context(), id, p.AccountID); err != nil {
		switch {
		case errors.Is(err, ErrNotOwner):
			writeErr(w, http.StatusForbidden, "forbidden", "not your session")
		default:
			writeErr(w, http.StatusInternalServerError, "internal", "could not end AI session")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ended"})
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid id")
		return uuid.Nil, false
	}
	return id, true
}

func mapErr(w http.ResponseWriter, err error) {
	// Insufficient balance carries the amounts so the client can render its
	// top-up screen. errors.As unwraps to the enriched value.
	var insuff *InsufficientError
	if errors.As(err, &insuff) {
		writeInsufficient(w, "please top up to keep talking", insuff.RequiredPaise, insuff.BalancePaise)
		return
	}
	switch {
	case errors.Is(err, ErrDisabled):
		writeErr(w, http.StatusServiceUnavailable, "ai_disabled", "the AI companion isn't available right now")
	case errors.Is(err, ErrInsufficient):
		writeErr(w, http.StatusPaymentRequired, "insufficient_balance", "please top up to keep talking")
	case errors.Is(err, ErrNotOwner):
		writeErr(w, http.StatusForbidden, "forbidden", "not your session")
	case errors.Is(err, ErrSeekerAgreementRequired):
		writeErr(w, http.StatusForbidden, "seeker_agreement_required", "Please accept the seeker agreement to continue.")
	default:
		writeErr(w, http.StatusInternalServerError, "internal", "AI companion error")
	}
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
// per-minute rate that couldn't be covered and the current wallet balance, so
// the client can show "you need ₹X, you have ₹Y".
func writeInsufficient(w http.ResponseWriter, msg string, requiredPaise, balancePaise int64) {
	writeJSON(w, http.StatusPaymentRequired, map[string]any{
		"error":          map[string]string{"code": "insufficient_balance", "message": msg},
		"required_paise": requiredPaise,
		"balance_paise":  balancePaise,
	})
}
