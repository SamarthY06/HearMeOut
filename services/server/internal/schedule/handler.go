package schedule

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Handler exposes the scheduling endpoints (all authenticated).
type Handler struct {
	svc    *Service
	authMW func(http.Handler) http.Handler
}

// NewHandler builds the schedule handler.
func NewHandler(svc *Service, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{svc: svc, authMW: authMW}
}

// RegisterRoutes mounts the scheduling routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/schedules", h.authMW(http.HandlerFunc(h.propose)))
	mux.Handle("GET /v1/schedules", h.authMW(http.HandlerFunc(h.list)))
	mux.Handle("POST /v1/schedules/{id}/accept", h.authMW(http.HandlerFunc(h.accept)))
	mux.Handle("POST /v1/schedules/{id}/cancel", h.authMW(http.HandlerFunc(h.cancel)))
}

type proposeBody struct {
	WithAccountID string `json:"with_account_id"` // the other participant
	AsRole        string `json:"as_role"`         // "seeker" | "listener" (the caller's role)
	ScheduledAt   string `json:"scheduled_at"`    // RFC3339
	Mode          string `json:"mode"`            // chat | call
}

func (h *Handler) propose(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body proposeBody
	if !decode(w, r, &body) {
		return
	}
	other, err := uuid.Parse(body.WithAccountID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "with_account_id must be a uuid")
		return
	}
	at, err := time.Parse(time.RFC3339, body.ScheduledAt)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "scheduled_at must be RFC3339")
		return
	}
	if body.Mode != "chat" && body.Mode != "call" {
		writeErr(w, http.StatusBadRequest, "invalid_input", "mode must be chat or call")
		return
	}
	// The caller's role determines who is the seeker vs listener.
	seeker, listener := p.AccountID, other
	if body.AsRole == "listener" {
		seeker, listener = other, p.AccountID
	}
	sc, err := h.svc.Propose(r.Context(), p.AccountID, seeker, listener, at, body.Mode)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sc)
}

func (h *Handler) accept(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Accept(r.Context(), p.AccountID, id); err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": StatusAccepted})
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Cancel(r.Context(), p.AccountID, id); err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": StatusCancelled})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	items, err := h.svc.Upcoming(r.Context(), p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load schedules")
		return
	}
	if items == nil {
		items = []Scheduled{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": items})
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
	switch {
	case errors.Is(err, ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "schedule not found")
	case errors.Is(err, ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden", "not allowed")
	case errors.Is(err, ErrPastTime):
		writeErr(w, http.StatusBadRequest, "past_time", "the time must be in the future")
	case errors.Is(err, ErrState):
		writeErr(w, http.StatusConflict, "invalid_state", "this schedule can't change like that")
	default:
		writeErr(w, http.StatusInternalServerError, "internal", "scheduling failed")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid JSON body")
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
