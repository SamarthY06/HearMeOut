package transcript

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
)

// Handler exposes the internal analysis-plane ingest API. It is authenticated
// by a shared service token (the Python analysis worker holds it), NOT by user
// JWTs - these routes are internal and should sit behind a private network in
// production.
type Handler struct {
	svc   *Service
	token string
}

// NewHandler builds the ingest handler. If token is empty the routes are
// disabled (return 503), so transcription stays off until configured.
func NewHandler(svc *Service, token string) *Handler {
	return &Handler{svc: svc, token: token}
}

// RegisterRoutes mounts the internal ingest routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /internal/v1/transcripts", h.auth(http.HandlerFunc(h.ingest)))
	mux.Handle("POST /internal/v1/transcripts/batch", h.auth(http.HandlerFunc(h.ingestBatch)))
}

// auth enforces the shared service token via Bearer header.
func (h *Handler) auth(next http.Handler) http.Handler {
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

type segmentBody struct {
	SessionID string `json:"session_id"`
	SpeakerID string `json:"speaker_id"`
	Text      string `json:"text"`
	Lang      string `json:"lang"`
	StartMs   *int   `json:"start_ms"`
	EndMs     *int   `json:"end_ms"`
	IsFinal   *bool  `json:"is_final"`
}

type verdictDTO struct {
	Flagged    bool     `json:"flagged"`
	Action     string   `json:"action"`
	Categories []string `json:"categories"`
	Severity   int      `json:"severity"`
}

func (b segmentBody) toInput() (IngestInput, error) {
	sid, err := uuid.Parse(b.SessionID)
	if err != nil {
		return IngestInput{}, errors.New("invalid session_id")
	}
	in := IngestInput{SessionID: sid, Text: b.Text, Lang: b.Lang, StartMs: b.StartMs, EndMs: b.EndMs}
	if b.SpeakerID != "" {
		spk, perr := uuid.Parse(b.SpeakerID)
		if perr != nil {
			return IngestInput{}, errors.New("invalid speaker_id")
		}
		in.SpeakerID = &spk
	}
	in.IsFinal = true
	if b.IsFinal != nil {
		in.IsFinal = *b.IsFinal
	}
	return in, nil
}

func (h *Handler) ingest(w http.ResponseWriter, r *http.Request) {
	var body segmentBody
	if !decode(w, r, &body) {
		return
	}
	in, err := body.toInput()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	seg, verdict, err := h.svc.Ingest(r.Context(), in)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"segment": seg,
		"verdict": toVerdictDTO(verdict),
	})
}

func (h *Handler) ingestBatch(w http.ResponseWriter, r *http.Request) {
	var bodies []segmentBody
	if !decode(w, r, &bodies) {
		return
	}
	segs := make([]Segment, 0, len(bodies))
	total := 0
	for _, b := range bodies {
		in, err := b.toInput()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		seg, verdict, err := h.svc.Ingest(r.Context(), in)
		if err != nil {
			mapErr(w, err)
			return
		}
		segs = append(segs, seg)
		if verdict.Flagged {
			total++
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"segments":   segs,
		"flag_count": total,
	})
}

func toVerdictDTO(v safety.Verdict) verdictDTO {
	return verdictDTO{Flagged: v.Flagged, Action: v.Action, Categories: v.Categories, Severity: v.Severity}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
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
	case errors.Is(err, ErrSessionNotFound):
		writeErr(w, http.StatusNotFound, "session_not_found", "unknown session")
	case errors.Is(err, ErrEmptyText):
		writeErr(w, http.StatusBadRequest, "empty_text", "segment text is empty")
	default:
		writeErr(w, http.StatusInternalServerError, "internal", "ingest failed")
	}
}
