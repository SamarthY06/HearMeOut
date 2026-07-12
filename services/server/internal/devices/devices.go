// Package devices manages push-notification device tokens (FCM / APNs VoIP)
// used to wake a listener's phone for an incoming call.
package devices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Device is a registered push target for an account.
type Device struct {
	Platform  string `json:"platform"` // android | ios
	FCMToken  string `json:"fcm_token,omitempty"`
	VoIPToken string `json:"voip_token,omitempty"`
}

// Repo persists device tokens.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a device Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Upsert registers or updates the device for an (account, platform).
//
// A push token is bound to ONE physical device, but the table's uniqueness is
// (account_id, platform), not the token. So if this device was previously
// registered under a different account (e.g. the user signed into another account
// on the same phone), that stale row still carries this token — and a broadcast
// (or any fan-out) would then deliver the SAME push to the device once per stale
// account (the "4 identical notifications" bug), while an event push aimed at the
// old account would even reach the new user's phone. So before writing, reassign
// the token to the current account by clearing it from every other account. Done
// in one transaction so a token belongs to exactly one account at all times.
func (r *Repo) Upsert(ctx context.Context, accountID uuid.UUID, d Device) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("devices: begin: %w", err)
	}
	defer tx.Rollback(ctx)

	if d.FCMToken != "" {
		if _, err := tx.Exec(ctx,
			`DELETE FROM device_tokens WHERE fcm_token=$1 AND account_id<>$2`,
			d.FCMToken, accountID); err != nil {
			return fmt.Errorf("devices: reassign fcm token: %w", err)
		}
	}
	if d.VoIPToken != "" {
		if _, err := tx.Exec(ctx,
			`DELETE FROM device_tokens WHERE voip_token=$1 AND account_id<>$2`,
			d.VoIPToken, accountID); err != nil {
			return fmt.Errorf("devices: reassign voip token: %w", err)
		}
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO device_tokens (account_id, platform, fcm_token, voip_token)
		 VALUES ($1,$2,$3,$4)
		 ON CONFLICT (account_id, platform)
		 DO UPDATE SET fcm_token=EXCLUDED.fcm_token, voip_token=EXCLUDED.voip_token, updated_at=now()`,
		accountID, d.Platform, nullable(d.FCMToken), nullable(d.VoIPToken)); err != nil {
		return fmt.Errorf("devices: upsert: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("devices: commit: %w", err)
	}
	return nil
}

// ListByAccount returns all registered devices for an account.
func (r *Repo) ListByAccount(ctx context.Context, accountID uuid.UUID) ([]Device, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT platform, COALESCE(fcm_token,''), COALESCE(voip_token,'')
		   FROM device_tokens WHERE account_id=$1`, accountID)
	if err != nil {
		return nil, fmt.Errorf("devices: list: %w", err)
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.Platform, &d.FCMToken, &d.VoIPToken); err != nil {
			return nil, fmt.Errorf("devices: scan: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

var validPlatform = map[string]bool{"android": true, "ios": true}

// Handler exposes device registration.
type Handler struct {
	repo   *Repo
	authMW func(http.Handler) http.Handler
}

// NewHandler builds the device handler.
func NewHandler(repo *Repo, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{repo: repo, authMW: authMW}
}

// RegisterRoutes mounts the authenticated device routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/devices", h.authMW(http.HandlerFunc(h.register)))
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var d Device
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&d); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	if !validPlatform[d.Platform] {
		writeErr(w, http.StatusBadRequest, "invalid_input", "platform must be android or ios")
		return
	}
	if d.FCMToken == "" && d.VoIPToken == "" {
		writeErr(w, http.StatusBadRequest, "invalid_input", "fcm_token or voip_token required")
		return
	}
	if err := h.repo.Upsert(r.Context(), p.AccountID, d); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not register device")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "registered"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// ErrNotFound is returned when a device lookup misses (reserved for future use).
var ErrNotFound = errors.New("devices: not found")
