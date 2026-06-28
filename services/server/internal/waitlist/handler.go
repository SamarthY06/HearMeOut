package waitlist

import (
	"encoding/json"
	"net/http"

	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Handler exposes the waitlist status endpoint.
type Handler struct {
	svc    *Service
	authMW func(http.Handler) http.Handler
}

// NewHandler builds the waitlist handler.
func NewHandler(svc *Service, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{svc: svc, authMW: authMW}
}

// RegisterRoutes mounts the waitlist routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/waitlist/status", h.authMW(http.HandlerFunc(h.status)))
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	e, err := h.svc.Status(r.Context(), p.AccountID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": map[string]string{"code": "internal", "message": "could not load waitlist"},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":  h.svc.Enabled(),
		"joined":   e.Joined,
		"admitted": e.Admitted,
		"position": e.Position,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
