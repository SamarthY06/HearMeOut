package calls

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Handler exposes the call-token endpoint. Requires authentication.
type Handler struct {
	svc    *Service
	authMW func(http.Handler) http.Handler
}

// NewHandler builds the calls handler.
func NewHandler(svc *Service, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{svc: svc, authMW: authMW}
}

// RegisterRoutes mounts the authenticated call-token route.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/sessions/{id}/call-token", h.authMW(http.HandlerFunc(h.callToken)))
}

func (h *Handler) callToken(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	tok, err := h.svc.GetCallToken(r.Context(), id, p.AccountID, p.Alias)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tok)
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
	case errors.Is(err, ErrNotMember):
		writeErr(w, http.StatusForbidden, "forbidden", "you are not part of this session")
	case errors.Is(err, ErrSessionNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "session not found")
	case errors.Is(err, ErrNotCall):
		writeErr(w, http.StatusConflict, "not_a_call", "this session is not a call")
	case errors.Is(err, ErrNotActive):
		writeErr(w, http.StatusConflict, "not_active", "this session is not active")
	default:
		writeErr(w, http.StatusInternalServerError, "internal", "something went wrong")
	}
}
