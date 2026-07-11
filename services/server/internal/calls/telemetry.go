package calls

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/redis/go-redis/v9"
)

const callStatsTTL = 5 * time.Minute

// CallStats is a client getStats summary posted periodically during a call.
type CallStats struct {
	SetupMs                   float64 `json:"setup_ms"`
	IceState                  string  `json:"ice_state"`
	SelectedCandidatePairType string  `json:"selected_candidate_pair_type"`
	JitterMs                  float64 `json:"jitter_ms"`
	PacketsLostPct            float64 `json:"packets_lost_pct"`
	RttMs                     float64 `json:"rtt_ms"`
	AudioLevelInbound         float64 `json:"audio_level_inbound"`
}

// MetricsRecorder records call-quality metrics (implemented by observability.Metrics).
type MetricsRecorder interface {
	ObserveCallSetup(ms float64)
	ObserveJitter(ms float64)
	ObserveLoss(pct float64)
	IncICE(success bool)
	IncNonRelay()
}

// Telemetry ingests call stats: stores the latest snapshot in Redis and feeds
// Prometheus metrics.
type Telemetry struct {
	lookup  SessionLookup
	rdb     redis.UniversalClient
	metrics MetricsRecorder
	engage  Engager
	authMW  func(http.Handler) http.Handler
}

// Engager records session engagement (implemented by session.Service). A
// connected call means the listener joined — that counts as showing up.
type Engager interface {
	MarkEngaged(ctx context.Context, sessionID, accountID uuid.UUID)
}

// NewTelemetry wires the telemetry ingestor.
func NewTelemetry(lookup SessionLookup, rdb redis.UniversalClient, metrics MetricsRecorder, authMW func(http.Handler) http.Handler) *Telemetry {
	return &Telemetry{lookup: lookup, rdb: rdb, metrics: metrics, authMW: authMW}
}

// SetEngagement attaches the engagement recorder (best-effort on connect).
func (t *Telemetry) SetEngagement(e Engager) { t.engage = e }

// RegisterRoutes mounts the authenticated call-stats route.
func (t *Telemetry) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/sessions/{id}/call-stats", t.authMW(http.HandlerFunc(t.ingest)))
}

func statsKey(sessionID uuid.UUID) string { return "hmo:call:{" + sessionID.String() + "}:stats" }

// Record validates membership, stores the latest stats, and updates metrics.
func (t *Telemetry) Record(ctx context.Context, sessionID, userID uuid.UUID, stats CallStats) error {
	info, err := t.lookup.Lookup(ctx, sessionID)
	if err != nil {
		return err
	}
	if userID != info.Seeker && userID != info.Listener {
		return ErrNotMember
	}

	raw, err := json.Marshal(stats)
	if err != nil {
		return fmt.Errorf("telemetry: marshal: %w", err)
	}
	if err := t.rdb.Set(ctx, statsKey(sessionID), raw, callStatsTTL).Err(); err != nil {
		return fmt.Errorf("telemetry: store: %w", err)
	}

	if t.metrics != nil {
		if stats.SetupMs > 0 {
			t.metrics.ObserveCallSetup(stats.SetupMs)
		}
		t.metrics.ObserveJitter(stats.JitterMs)
		t.metrics.ObserveLoss(stats.PacketsLostPct)
		t.metrics.IncICE(stats.IceState == "connected" || stats.IceState == "completed")
		// Anonymity assertion: a healthy call must be relayed on both ends.
		if stats.SelectedCandidatePairType != "" && stats.SelectedCandidatePairType != "relay/relay" {
			t.metrics.IncNonRelay()
		}
	}

	// Engagement gates settlement (listener gets paid vs. seeker ghost-refunded),
	// so it must not be self-certifiable by the party who benefits. Only the
	// SEEKER's "connected" report counts: the seeker pays and has no incentive to
	// falsely claim the listener showed up, and a no-show listener cannot forge
	// the seeker's client report. (ice_state remains client-supplied, so it must
	// never gate settlement from the listener side.)
	//
	// It must also only apply to a session that is actually a live voice call:
	// a chat session (no call) or an already-ended session can never legitimately
	// prove listener participation, so forged telemetry there is rejected. This
	// mirrors the call-token issuance guard (mode in {call, ai}, status active).
	isVoice := info.Mode == "call" || info.Mode == "ai"
	if t.engage != nil && userID == info.Seeker && isVoice && info.Status == "active" &&
		(stats.IceState == "connected" || stats.IceState == "completed") {
		t.engage.MarkEngaged(ctx, sessionID, info.Listener)
	}
	return nil
}

func (t *Telemetry) ingest(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	var stats CallStats
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&stats); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	if err := t.Record(r.Context(), id, p.AccountID, stats); err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}
