package verification

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// EmailService implements the seeker's light "phone + email" verification: the
// user submits an email, we send a 6-digit code (mock sender in dev — the code
// is stored in Redis like the SMS OTP; swap for a real provider in prod), and
// they confirm it. Email is kept private (never shown to other users); it's a
// reachability + mild Sybil-resistance signal, preserving anonymity.
type EmailService struct {
	pool       *pgxpool.Pool
	rdb        redis.UniversalClient
	log        *slog.Logger
	codes      codeSender
	autoVerify bool   // dev: accept any code (mirrors the selfie dev-bypass)
	master     string // demo master code (shared with MASTER_OTP); empty = disabled
}

// codeSender delivers the email verification code (mock logs it; prod sends mail).
type codeSender interface {
	Send(ctx context.Context, email, code string) error
}

const emailCodeTTL = 10 * time.Minute

// NewEmailService wires the email verification service. autoVerify (dev only)
// accepts any code so local/e2e flows aren't blocked; prod checks the real code.
func NewEmailService(pool *pgxpool.Pool, rdb redis.UniversalClient, logger *slog.Logger, sender codeSender, autoVerify bool, master string) *EmailService {
	return &EmailService{pool: pool, rdb: rdb, log: logger, codes: sender, autoVerify: autoVerify, master: master}
}

func emailCodeKey(accountID uuid.UUID) string { return "email:code:" + accountID.String() }

func gen6() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	return fmt.Sprintf("%06d", n.Int64()+100000)
}

// Start records the email on the account (unverified) and sends a code.
func (s *EmailService) Start(ctx context.Context, accountID uuid.UUID, email string) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if _, err := mail.ParseAddress(email); err != nil {
		return errInvalidEmail
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE accounts SET email=$2, email_verified=false WHERE id=$1`, accountID, email); err != nil {
		return fmt.Errorf("email: store: %w", err)
	}
	code := gen6()
	if err := s.rdb.Set(ctx, emailCodeKey(accountID), code, emailCodeTTL).Err(); err != nil {
		return fmt.Errorf("email: code store: %w", err)
	}
	if s.codes != nil {
		_ = s.codes.Send(ctx, email, code)
	}
	return nil
}

// Confirm checks the code and marks the email verified.
func (s *EmailService) Confirm(ctx context.Context, accountID uuid.UUID, code string) error {
	// Demo master code (shared with MASTER_OTP): accept a fixed code so onboarding
	// completes without a real email provider. The runtime override (admin System
	// page) wins over the env value. Empty = disabled.
	master := s.master
	if v, err := s.rdb.Get(ctx, auth.MasterOTPKey).Result(); err == nil {
		master = v
	}
	masterOK := master != "" && strings.TrimSpace(code) == master
	if !s.autoVerify && !masterOK {
		want, err := s.rdb.Get(ctx, emailCodeKey(accountID)).Result()
		if err != nil || want == "" {
			return errCodeExpired
		}
		if strings.TrimSpace(code) != want {
			return errBadCode
		}
	}
	if _, err := s.pool.Exec(ctx, `UPDATE accounts SET email_verified=true WHERE id=$1`, accountID); err != nil {
		return fmt.Errorf("email: verify: %w", err)
	}
	_ = s.rdb.Del(ctx, emailCodeKey(accountID)).Err()
	return nil
}

// Verified reports whether the account has a confirmed email (the seeker gate).
func (s *EmailService) Verified(ctx context.Context, accountID uuid.UUID) (bool, error) {
	var v bool
	if err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(email_verified,false) FROM accounts WHERE id=$1`, accountID).Scan(&v); err != nil {
		return false, err
	}
	return v, nil
}

var (
	errInvalidEmail = fmt.Errorf("verification: invalid email")
	errCodeExpired  = fmt.Errorf("verification: code expired")
	errBadCode      = fmt.Errorf("verification: wrong code")
)

// --- HTTP ---

// EmailHandler exposes the seeker email endpoints.
type EmailHandler struct {
	svc    *EmailService
	authMW func(http.Handler) http.Handler
}

// NewEmailHandler builds the email handler.
func NewEmailHandler(svc *EmailService, authMW func(http.Handler) http.Handler) *EmailHandler {
	return &EmailHandler{svc: svc, authMW: authMW}
}

// RegisterRoutes mounts the email verification routes.
func (h *EmailHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/me/email", h.authMW(http.HandlerFunc(h.start)))
	mux.Handle("POST /v1/me/email/verify", h.authMW(http.HandlerFunc(h.confirm)))
}

func (h *EmailHandler) start(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body struct {
		Email string `json:"email"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	if err := h.svc.Start(r.Context(), p.AccountID, body.Email); err != nil {
		if err == errInvalidEmail {
			writeErr(w, http.StatusBadRequest, "invalid_email", "enter a valid email address")
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "could not send the code")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"sent": true})
}

func (h *EmailHandler) confirm(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	if err := h.svc.Confirm(r.Context(), p.AccountID, body.Code); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_code", "that code didn't match, try again")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"email_verified": true})
}

// RequireEmail gates seeker actions (search/browse) on a confirmed email. Light
// + anonymous — no selfie. Listeners use the stronger RequireVerified gate.
func RequireEmail(svc *EmailService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFrom(r.Context())
			if !ok {
				writeErr(w, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}
			v, err := svc.Verified(r.Context(), p.AccountID)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "internal", "could not check email")
				return
			}
			if !v {
				writeErr(w, http.StatusForbidden, "email_required", "verify your email to continue")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// MockEmailSender logs the code (dev). Swap for a real provider in prod.
type MockEmailSender struct{ Log *slog.Logger }

func (m MockEmailSender) Send(_ context.Context, email, code string) error {
	if m.Log != nil {
		m.Log.Info("email verification (mock)", "to", email, "code", code)
	}
	return nil
}
