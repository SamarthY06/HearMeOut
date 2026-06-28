package reports

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Handler exposes user reporting + blocking endpoints (authenticated).
type Handler struct {
	svc    *Service
	authMW func(http.Handler) http.Handler
}

// NewHandler builds the reports handler.
func NewHandler(svc *Service, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{svc: svc, authMW: authMW}
}

// RegisterRoutes mounts the reporting routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/reports", h.authMW(http.HandlerFunc(h.report)))
	mux.Handle("POST /v1/blocks", h.authMW(http.HandlerFunc(h.block)))
	mux.Handle("DELETE /v1/blocks/{id}", h.authMW(http.HandlerFunc(h.unblock)))
}

type reportBody struct {
	SessionID string `json:"session_id"`
	Reason    string `json:"reason"`
	Details   string `json:"details"`
	Block     bool   `json:"block"`
}

func (h *Handler) report(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body reportBody
	if !decode(w, r, &body) {
		return
	}
	sid, err := uuid.Parse(body.SessionID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "session_id must be a uuid")
		return
	}
	if len(body.Details) > 1000 {
		body.Details = body.Details[:1000]
	}
	id, err := h.svc.Report(r.Context(), sid, p.AccountID, body.Reason, body.Details, body.Block)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidReason):
			writeErr(w, http.StatusBadRequest, "invalid_reason", "unknown report reason")
		case errors.Is(err, ErrNotParticipant):
			writeErr(w, http.StatusForbidden, "forbidden", "you were not in this session")
		default:
			writeErr(w, http.StatusInternalServerError, "internal", "could not file report")
		}
		return
	}
	// Reassuring, non-committal acknowledgement.
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":      id.String(),
		"message": "Thanks — our team will review this.",
	})
}

type blockBody struct {
	AccountID string `json:"account_id"`
}

func (h *Handler) block(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body blockBody
	if !decode(w, r, &body) {
		return
	}
	blocked, err := uuid.Parse(body.AccountID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "account_id must be a uuid")
		return
	}
	if err := h.svc.Block(r.Context(), p.AccountID, blocked); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not block")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"blocked": true})
}

func (h *Handler) unblock(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	blocked, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid id")
		return
	}
	if err := h.svc.Unblock(r.Context(), p.AccountID, blocked); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not unblock")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"blocked": false})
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
