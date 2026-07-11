package aicompanion

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
)

// InternalHandler serves the AI agent's server-to-server calls: fetch a
// session's persona + memory on start, and store a conversation summary on end.
// Authenticated by a shared bearer token (the agent worker holds the same value).
type InternalHandler struct {
	memory *MemoryRepo
	token  string
}

// NewInternalHandler builds the agent-facing handler. An empty token disables
// the endpoints (returns 503), so they're never open by accident.
func NewInternalHandler(memory *MemoryRepo, token string) *InternalHandler {
	return &InternalHandler{memory: memory, token: token}
}

// RegisterRoutes mounts the internal agent routes.
func (h *InternalHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /internal/v1/ai/context", h.auth(http.HandlerFunc(h.context)))
	mux.Handle("POST /internal/v1/ai/memory", h.auth(http.HandlerFunc(h.addMemory)))
	mux.Handle("POST /internal/v1/ai/transcript", h.auth(http.HandlerFunc(h.saveTranscript)))
}

func (h *InternalHandler) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.token == "" {
			writeErr(w, http.StatusServiceUnavailable, "ai_internal_disabled", "agent token not configured")
			return
		}
		got := bearer(r)
		if subtle.ConstantTimeCompare([]byte(got), []byte(h.token)) != 1 {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid service token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// context returns {account_id, persona, memory} for an ai session (?room=<id>).
func (h *InternalHandler) context(w http.ResponseWriter, r *http.Request) {
	room, err := uuid.Parse(r.URL.Query().Get("room"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "room must be a session uuid")
		return
	}
	sc, err := h.memory.Context(r.Context(), room)
	if err != nil {
		if errors.Is(err, ErrNotActive) {
			writeErr(w, http.StatusNotFound, "not_found", "no such ai session")
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "could not load context")
		return
	}
	writeJSON(w, http.StatusOK, sc)
}

// addMemory stores a conversation summary for an ai session's owner.
func (h *InternalHandler) addMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Room    string `json:"room"`
		Summary string `json:"summary"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid JSON body")
		return
	}
	room, err := uuid.Parse(body.Room)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "room must be a session uuid")
		return
	}
	if err := h.memory.AddMemory(r.Context(), room, body.Summary); err != nil {
		if errors.Is(err, ErrNotActive) {
			writeErr(w, http.StatusNotFound, "not_found", "no such ai session")
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "could not store memory")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"stored": true})
}

// saveTranscript upserts the current recent-turns snapshot for an ai session's
// conversation, so a paused conversation's live transcript survives to be
// replayed on resume. The agent calls this periodically and on shutdown.
func (h *InternalHandler) saveTranscript(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Room  string `json:"room"`
		Turns []Turn `json:"turns"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid JSON body")
		return
	}
	room, err := uuid.Parse(body.Room)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "room must be a session uuid")
		return
	}
	if err := h.memory.SaveTranscript(r.Context(), room, body.Turns); err != nil {
		if errors.Is(err, ErrNotActive) {
			writeErr(w, http.StatusNotFound, "not_found", "no such ai session")
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "could not save transcript")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

func bearer(r *http.Request) string {
	const p = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) > len(p) && h[:len(p)] == p {
		return h[len(p):]
	}
	return ""
}
