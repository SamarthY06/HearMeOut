package settings

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
)

// InternalHandler exposes the analysis-plane read of operator flags. It is
// authenticated by the same shared service token as the transcript ingest API
// (ANALYSIS_INGEST_TOKEN, via Bearer header) and should sit behind a private
// network in production.
type InternalHandler struct {
	repo  *Repo
	token string
}

// NewInternalHandler builds the internal settings handler. If token is empty the
// routes are disabled (return 503), matching the ingest API.
func NewInternalHandler(repo *Repo, token string) *InternalHandler {
	return &InternalHandler{repo: repo, token: token}
}

// RegisterRoutes mounts the internal settings routes.
func (h *InternalHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /internal/v1/transcription/enabled", h.auth(http.HandlerFunc(h.transcriptionEnabled)))
}

// auth enforces the shared service token via Bearer header (constant-time
// compare), identical to the transcript ingest handler.
func (h *InternalHandler) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.token == "" {
			writeErr(w, http.StatusServiceUnavailable, "transcription_disabled", "ingest token not configured")
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(h.token)) != 1 {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid service token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *InternalHandler) transcriptionEnabled(w http.ResponseWriter, r *http.Request) {
	enabled, err := h.repo.TranscriptionEnabled(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load setting")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
