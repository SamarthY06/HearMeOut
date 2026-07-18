package realtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Handler exposes realtime HTTP endpoints. All routes require authentication.
type Handler struct {
	svc    *Service
	authMW func(http.Handler) http.Handler
}

// NewHandler builds the realtime handler.
func NewHandler(svc *Service, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{svc: svc, authMW: authMW}
}

// RegisterRoutes mounts authenticated realtime routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/rt/token", h.authMW(http.HandlerFunc(h.connectionToken)))
	mux.Handle("POST /v1/rt/subscribe", h.authMW(http.HandlerFunc(h.subscriptionToken)))
	mux.Handle("POST /v1/sessions/{id}/messages", h.authMW(http.HandlerFunc(h.sendMessage)))
	mux.Handle("GET /v1/sessions/{id}/messages", h.authMW(http.HandlerFunc(h.history)))
}

type subscribeBody struct {
	Channel string `json:"channel"`
}

type sendBody struct {
	Body        string `json:"body"`
	ClientMsgID string `json:"client_msg_id"`
}

func (h *Handler) connectionToken(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	tok, ttl, err := h.svc.ConnectionToken(p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not mint token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "expires_in": ttl})
}

func (h *Handler) subscriptionToken(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body subscribeBody
	if !decode(w, r, &body) {
		return
	}
	tok, err := h.svc.SubscriptionToken(r.Context(), p.AccountID, body.Channel)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "channel": body.Channel})
}

func (h *Handler) sendMessage(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	var body sendBody
	if !decode(w, r, &body) {
		return
	}
	msg, err := h.svc.SendMessage(r.Context(), id, p.AccountID, p.Alias, body.Body, body.ClientMsgID)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	msgs, err := h.svc.History(r.Context(), id, p.AccountID, limit)
	if err != nil {
		mapErr(w, err)
		return
	}
	if msgs == nil {
		msgs = []Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

// --- helpers ---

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

func mapErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrEmptyBody):
		writeErr(w, http.StatusBadRequest, "empty_body", "message body is empty")
	case errors.Is(err, ErrInvalidChannel):
		writeErr(w, http.StatusBadRequest, "invalid_channel", "unknown channel")
	case errors.Is(err, ErrForbiddenChannel), errors.Is(err, ErrNotMember):
		writeErr(w, http.StatusForbidden, "forbidden", "not entitled to this resource")
	case errors.Is(err, ErrSessionClosed):
		writeErr(w, http.StatusConflict, "session_closed", "this conversation is closed")
	case errors.Is(err, ErrSessionNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "session not found")
	default:
		writeErr(w, http.StatusInternalServerError, "internal", "something went wrong")
	}
}
