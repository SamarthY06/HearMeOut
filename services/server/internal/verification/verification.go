// Package verification implements account-level identity (selfie) verification.
// Every account must reach status 'verified' before it can browse or connect.
// Selfies are uploaded through the API (proxied into private object storage)
// and reviewed by operators in the admin plane. In non-prod environments
// submissions are auto-verified so local testing is not blocked.
package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// maxSelfieBytes caps the proxied upload (selfies are small JPEGs).
const maxSelfieBytes = 6 << 20 // 6 MiB

// Store is the blob backend for selfies (implemented by platform/objectstore).
type Store interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
}

// Repo persists verification submissions and account status.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a verification Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Status returns the account's verification status, or "" if never submitted.
func (r *Repo) Status(ctx context.Context, accountID uuid.UUID) (string, error) {
	var s *string
	err := r.pool.QueryRow(ctx,
		`SELECT verification_status::text FROM accounts WHERE id=$1`, accountID).Scan(&s)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("verification: status: %w", err)
	}
	if s == nil {
		return "", nil
	}
	return *s, nil
}

// Submit records a verification submission (selfie photo or liveness video, +
// an optional social handle) and sets the account status. In dev (autoVerify)
// it is immediately verified; otherwise it goes to pending admin review.
func (r *Repo) Submit(ctx context.Context, accountID uuid.UUID, docRef, contentType, docType, socialHandle string, autoVerify bool) (string, error) {
	if docType == "" {
		docType = "selfie"
	}
	status := "pending"
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("verification: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var decision *string
	var decidedAt *time.Time
	if autoVerify {
		status = "verified"
		now := time.Now()
		d := "verified"
		decision, decidedAt = &d, &now
	}
	var social *string
	if socialHandle != "" {
		social = &socialHandle
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO verifications (account_id, doc_type, doc_ref, content_type, social_handle, decision, decided_at)
		 VALUES ($1,$2,$3,$4,$5,$6::verification_status,$7)`,
		accountID, docType, docRef, contentType, social, decision, decidedAt); err != nil {
		return "", fmt.Errorf("verification: insert: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE accounts SET verification_status=$2::verification_status, updated_at=now() WHERE id=$1`,
		accountID, status); err != nil {
		return "", fmt.Errorf("verification: set status: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("verification: commit: %w", err)
	}
	return status, nil
}

// Handler exposes the self-service verification endpoints.
type Handler struct {
	repo       *Repo
	store      Store
	authMW     func(http.Handler) http.Handler
	autoVerify bool
}

// NewHandler builds the verification handler. store may be nil to disable the
// upload path (dev without MinIO). autoVerify immediately verifies submissions.
func NewHandler(repo *Repo, store Store, authMW func(http.Handler) http.Handler, autoVerify bool) *Handler {
	return &Handler{repo: repo, store: store, authMW: authMW, autoVerify: autoVerify}
}

// RegisterRoutes mounts the authenticated verification routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/me/verification", h.authMW(http.HandlerFunc(h.status)))
	mux.Handle("POST /v1/me/verification/selfie", h.authMW(http.HandlerFunc(h.submitSelfie)))
	mux.Handle("POST /v1/me/verification/liveness", h.authMW(http.HandlerFunc(h.submitLiveness)))
}

// maxLivenessBytes caps the liveness video upload (a few seconds, low-res).
const maxLivenessBytes = 12 << 20 // 12 MB

// submitLiveness accepts a short liveness video + a social handle (listener
// strong verification). Body is the raw video; the social handle is a query
// param. Stored privately; goes to admin review (or auto-verifies in dev).
func (h *Handler) submitLiveness(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	if h.store == nil {
		writeErr(w, http.StatusServiceUnavailable, "storage_unavailable", "verification storage is not configured")
		return
	}
	contentType := r.Header.Get("Content-Type")
	if contentType != "video/mp4" && contentType != "video/quicktime" {
		writeErr(w, http.StatusBadRequest, "invalid_input", "liveness must be an mp4 or mov video")
		return
	}
	social := strings.TrimSpace(r.URL.Query().Get("social"))
	if len(social) < 3 || len(social) > 120 {
		writeErr(w, http.StatusBadRequest, "invalid_input", "add a valid social handle or profile link")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxLivenessBytes))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "too_large", "video too large — keep it short (a few seconds)")
		return
	}
	if len(body) < 8192 {
		writeErr(w, http.StatusBadRequest, "invalid_input", "video is empty or too small")
		return
	}
	ext := "mp4"
	if contentType == "video/quicktime" {
		ext = "mov"
	}
	key := fmt.Sprintf("liveness/%s/%s.%s", p.AccountID, uuid.NewString(), ext)
	if err := h.store.Put(r.Context(), key, bytes.NewReader(body), int64(len(body)), contentType); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not store video")
		return
	}
	status, err := h.repo.Submit(r.Context(), p.AccountID, key, contentType, "video_selfie", social, h.autoVerify)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not record verification")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status})
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	s, err := h.repo.Status(r.Context(), p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load status")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": s})
}

func (h *Handler) submitSelfie(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	if h.store == nil {
		writeErr(w, http.StatusServiceUnavailable, "storage_unavailable", "verification storage is not configured")
		return
	}
	contentType := r.Header.Get("Content-Type")
	if contentType != "image/jpeg" && contentType != "image/png" {
		writeErr(w, http.StatusBadRequest, "invalid_input", "selfie must be image/jpeg or image/png")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSelfieBytes))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "too_large", "selfie too large or unreadable")
		return
	}
	if len(body) < 1024 {
		writeErr(w, http.StatusBadRequest, "invalid_input", "selfie image is empty or too small")
		return
	}
	ext := "jpg"
	if contentType == "image/png" {
		ext = "png"
	}
	key := fmt.Sprintf("selfies/%s/%s.%s", p.AccountID, uuid.NewString(), ext)
	if err := h.store.Put(r.Context(), key, bytes.NewReader(body), int64(len(body)), contentType); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not store selfie")
		return
	}
	status, err := h.repo.Submit(r.Context(), p.AccountID, key, contentType, "selfie", "", h.autoVerify)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not record verification")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status})
}

// RequireVerified is middleware (applied after auth) that blocks accounts whose
// identity is not yet verified with a 403 verification_required.
func RequireVerified(repo *Repo) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFrom(r.Context())
			if !ok {
				writeErr(w, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}
			s, err := repo.Status(r.Context(), p.AccountID)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "internal", "could not check verification")
				return
			}
			if s != "verified" {
				// Distinguish "submitted, awaiting review" from "not submitted / rejected"
				// so the client can show the right message instead of implying the user
				// never verified.
				switch s {
				case "pending":
					writeErr(w, http.StatusForbidden, "verification_pending",
						"Your verification is under review. We'll let you know the moment it's approved.")
				case "rejected":
					writeErr(w, http.StatusForbidden, "verification_rejected",
						"Your verification wasn't approved. Please record your video again.")
				default:
					writeErr(w, http.StatusForbidden, "verification_required",
						"Record your verification video to go online as a listener.")
				}
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, errCode, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]string{"code": errCode, "message": msg}})
}
