package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth/social"
	"github.com/hearmeout/hearmeout/services/server/internal/push"
	"github.com/hearmeout/hearmeout/services/server/internal/settings"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
	"github.com/jackc/pgx/v5"
)

// Notifier fans a visible tray notification out to every device an account owns.
// Implemented by *push.Pusher. Optional on the Handler; nil disables the
// verification-decision notifications (the admin action still succeeds).
type Notifier interface {
	NotifyAccount(ctx context.Context, accountID uuid.UUID, n push.Notification)
}

// PayoutStore lists and settles manual listener cash-outs (implemented by
// *wallet.Repo). Optional on the Handler; nil disables the payout routes.
type PayoutStore interface {
	PendingPayouts(ctx context.Context, limit int) ([]wallet.PendingPayout, error)
	MarkPayoutPaid(ctx context.Context, id uuid.UUID, reference string) error
	RefundPayout(ctx context.Context, id uuid.UUID, reason string) error
	EarningsOwed(ctx context.Context, limit int) ([]wallet.EarningOwed, error)
	PayEarnings(ctx context.Context, listenerID uuid.UUID, reference string) (int64, error)
}

type ctxKey int

const adminKey ctxKey = iota

type adminPrincipal struct {
	ID       uuid.UUID
	Username string
}

// Handler exposes the admin API.
type Handler struct {
	repo    *Repo
	issuer  *TokenIssuer
	limiter *rateLimiter
	sys     *System

	// Google operator sign-in (optional). google is the shared Google ID-token
	// verifier (audience = GOOGLE_WEB_CLIENT_ID); adminEmails is the normalised
	// (trimmed + lowercased) allowlist; adminUser is the admin row Google sessions
	// attach to. All unset => the Google login route rejects everything.
	google      social.Verifier
	adminEmails []string
	adminUser   string

	// settings is the global app-settings store (operator-controlled flags such
	// as the call-transcription switch). Optional; nil disables the settings
	// routes' backing store (they return a 500 if called).
	settings *settings.Repo

	// notifier pushes a visible message to a user's devices after a verification
	// decision. Optional; nil disables decision notifications (best-effort either
	// way — a push failure never fails the admin action).
	notifier Notifier

	// payouts lists + settles manual listener cash-outs. Optional; nil disables
	// the /v1/admin/payouts routes.
	payouts PayoutStore
}

// NewHandler builds the admin handler.
func NewHandler(repo *Repo, issuer *TokenIssuer, sys *System) *Handler {
	return &Handler{repo: repo, issuer: issuer, limiter: newRateLimiter(), sys: sys}
}

// SetGoogleAuth enables the Google operator sign-in path. verifier is the shared
// social Google verifier (nil disables the path); adminEmails is the allowlist of
// operator Google accounts; adminUser is the admins.username that Google logins
// map onto. The allowlist is normalised (trim + lowercase) and empties dropped,
// so an unset/empty ADMIN_EMAILS closes the path (never fails open).
func (h *Handler) SetGoogleAuth(verifier social.Verifier, adminEmails []string, adminUser string) {
	h.google = verifier
	h.adminUser = adminUser
	h.adminEmails = h.adminEmails[:0]
	for _, e := range adminEmails {
		if norm := strings.ToLower(strings.TrimSpace(e)); norm != "" {
			h.adminEmails = append(h.adminEmails, norm)
		}
	}
}

// SetSettings wires the global app-settings store used by the settings routes.
func (h *Handler) SetSettings(repo *settings.Repo) { h.settings = repo }

// SetNotifier wires the device push fan-out used to tell a user their listener
// verification was approved or rejected. Optional; nil leaves decisions silent.
func (h *Handler) SetNotifier(n Notifier) { h.notifier = n }

// SetPayouts wires the manual listener cash-out store used by the payout routes.
func (h *Handler) SetPayouts(s PayoutStore) { h.payouts = s }

// RegisterRoutes mounts admin routes. Login is public (rate-limited); everything
// else requires a valid admin token. All responses carry hardening headers.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/admin/login", h.secure(http.HandlerFunc(h.login)))
	mux.Handle("POST /v1/admin/auth/google", h.secure(http.HandlerFunc(h.googleLogin)))
	mux.Handle("GET /v1/admin/stats", h.mw(h.stats))
	mux.Handle("GET /v1/admin/system", h.mw(h.system))
	mux.Handle("GET /v1/admin/online", h.mw(h.online))
	mux.Handle("GET /v1/admin/sessions", h.mw(h.sessions))
	mux.Handle("GET /v1/admin/sessions/{id}", h.mw(h.sessionDetail))
	mux.Handle("GET /v1/admin/flags", h.mw(h.flags))
	mux.Handle("POST /v1/admin/flags/{id}/resolve", h.mw(h.resolveFlag))
	mux.Handle("GET /v1/admin/reports", h.mw(h.reports))
	mux.Handle("POST /v1/admin/reports/{id}/resolve", h.mw(h.resolveReport))
	mux.Handle("GET /v1/admin/verifications", h.mw(h.verifications))
	mux.Handle("POST /v1/admin/listeners/{id}/verify", h.mw(h.verifyListener))
	mux.Handle("POST /v1/admin/listeners/{id}/reject", h.mw(h.rejectListener))
	mux.Handle("POST /v1/admin/accounts/{id}/suspend", h.mw(h.suspendAccount))
	mux.Handle("POST /v1/admin/accounts/{id}/unsuspend", h.mw(h.unsuspendAccount))
	mux.Handle("GET /v1/admin/payments", h.mw(h.payments))
	mux.Handle("GET /v1/admin/earnings", h.mw(h.earningsOwed))
	mux.Handle("POST /v1/admin/earnings/{id}/paid", h.mw(h.payEarnings))
	mux.Handle("GET /v1/admin/payouts", h.mw(h.pendingPayouts))
	mux.Handle("POST /v1/admin/payouts/{id}/paid", h.mw(h.markPayoutPaid))
	mux.Handle("POST /v1/admin/payouts/{id}/refund", h.mw(h.refundPayout))
	mux.Handle("GET /v1/admin/settings", h.mw(h.getSettings))
	mux.Handle("PUT /v1/admin/settings/transcription", h.mw(h.setTranscription))
	mux.Handle("GET /v1/admin/audit", h.mw(h.auditLog))
	mux.Handle("GET /v1/admin/mfa", h.mw(h.mfaStatus))
	mux.Handle("POST /v1/admin/mfa/setup", h.mw(h.mfaSetup))
	mux.Handle("POST /v1/admin/mfa/enable", h.mw(h.mfaEnable))
	mux.Handle("POST /v1/admin/mfa/disable", h.mw(h.mfaDisable))
}

// secure adds hardening headers (and a no-store policy) to admin responses.
func (h *Handler) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// mw authenticates the admin bearer token and injects the principal.
func (h *Handler) mw(next http.HandlerFunc) http.Handler {
	return h.secure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := bearer(r)
		if tok == "" {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "missing token")
			return
		}
		id, username, err := h.issuer.Parse(tok)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
			return
		}
		ctx := context.WithValue(r.Context(), adminKey, adminPrincipal{ID: id, Username: username})
		next.ServeHTTP(w, r.WithContext(ctx))
	}))
}

func principal(ctx context.Context) adminPrincipal {
	p, _ := ctx.Value(adminKey).(adminPrincipal)
	return p
}

type loginBody struct {
	Username string `json:"username"`
	Password string `json:"password"`
	OTP      string `json:"otp"`
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !h.limiter.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, slow down")
		return
	}
	var body loginBody
	if !decode(w, r, &body) {
		return
	}
	id, err := h.repo.Authenticate(r.Context(), body.Username, body.Password, body.OTP)
	switch {
	case errors.Is(err, ErrMFARequired):
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": map[string]string{"code": "mfa_required", "message": "enter your authenticator code"},
		})
		return
	case errors.Is(err, ErrInvalidMFA):
		writeErr(w, http.StatusUnauthorized, "invalid_mfa", "incorrect authenticator code")
		return
	case errors.Is(err, ErrLocked):
		writeErr(w, http.StatusTooManyRequests, "locked", "too many failed attempts; try again later")
		return
	case err != nil:
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "incorrect username or password")
		return
	}
	tok, ttl, err := h.issuer.Issue(id, body.Username)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not issue token")
		return
	}
	h.repo.Audit(r.Context(), id, "login", "", ip)
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "expires_in": ttl, "username": body.Username})
}

type googleLoginBody struct {
	IDToken string `json:"id_token"`
}

// googleLogin authenticates an allow-listed Google account as an operator. Google
// is the second factor (the verified identity) and ADMIN_EMAILS is the gate, so
// this path deliberately skips the TOTP MFA that password login enforces. On
// success it issues the SAME admin session token as password login and returns
// the identical response body so the frontend treats both paths uniformly.
func (h *Handler) googleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !h.limiter.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, slow down")
		return
	}
	if h.google == nil {
		writeErr(w, http.StatusUnauthorized, "provider_disabled", "google sign-in is not configured")
		return
	}
	var body googleLoginBody
	if !decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.IDToken) == "" {
		writeErr(w, http.StatusUnauthorized, "invalid_token", "missing id token")
		return
	}
	// Verify signature, audience (GOOGLE_WEB_CLIENT_ID), issuer, and expiry via the
	// shared social verifier, then require a verified email.
	ident, err := h.google.Verify(r.Context(), body.IDToken)
	if err != nil || !ident.EmailVerified {
		writeErr(w, http.StatusUnauthorized, "invalid_token", "could not verify google identity")
		return
	}
	email := strings.ToLower(strings.TrimSpace(ident.Email))
	if email == "" || !h.emailAllowed(email) {
		// Closed by default: an empty allowlist rejects everyone.
		writeErr(w, http.StatusForbidden, "not_authorized", "this account is not an operator")
		return
	}
	id, username, err := h.repo.AdminForGoogle(r.Context(), h.adminUser)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not resolve admin identity")
		return
	}
	tok, ttl, err := h.issuer.Issue(id, username)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not issue token")
		return
	}
	h.repo.Audit(r.Context(), id, "login", "google", ip)
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "expires_in": ttl, "username": username})
}

// emailAllowed reports whether a normalised email is in the operator allowlist.
// An empty allowlist matches nothing, so the Google path never fails open.
func (h *Handler) emailAllowed(email string) bool {
	for _, e := range h.adminEmails {
		if e == email {
			return true
		}
	}
	return false
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	s, err := h.repo.Stats(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load stats")
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) online(w http.ResponseWriter, r *http.Request) {
	users, err := h.repo.Online(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load online users")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"online": users})
}

func (h *Handler) sessions(w http.ResponseWriter, r *http.Request) {
	activeOnly := r.URL.Query().Get("status") == "active"
	rows, err := h.repo.Sessions(r.Context(), activeOnly, 50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load sessions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": rows})
}

func (h *Handler) sessionDetail(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid session id")
		return
	}
	d, err := h.repo.SessionDetail(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load session")
		return
	}
	p := principal(r.Context())
	// Reading decrypted conversation content is the most sensitive action;
	// always audit it with the operator IP.
	h.repo.Audit(r.Context(), p.ID, "view_conversation", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) flags(w http.ResponseWriter, r *http.Request) {
	openOnly := r.URL.Query().Get("open") == "true"
	flags, err := h.repo.Flags(r.Context(), openOnly, 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load flags")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"flags": flags})
}

func (h *Handler) resolveFlag(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid flag id")
		return
	}
	if err := h.repo.ResolveFlag(r.Context(), id); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not resolve flag")
		return
	}
	p := principal(r.Context())
	h.repo.Audit(r.Context(), p.ID, "resolve_flag", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"status": "resolved"})
}

func (h *Handler) reports(w http.ResponseWriter, r *http.Request) {
	openOnly := r.URL.Query().Get("open") == "true"
	reps, err := h.repo.Reports(r.Context(), openOnly, 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load reports")
		return
	}
	if reps == nil {
		reps = []Report{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": reps})
}

// payments lists recent wallet top-ups (money-in) for operator visibility.
func (h *Handler) payments(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.RecentPayments(r.Context(), 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load payments")
		return
	}
	if rows == nil {
		rows = []PaymentRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"payments": rows})
}

// earningsOwed lists listeners with unpaid, un-requested earnings so an operator
// can decide when to bulk-pay them.
func (h *Handler) earningsOwed(w http.ResponseWriter, r *http.Request) {
	if h.payouts == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "payouts are not configured")
		return
	}
	rows, err := h.payouts.EarningsOwed(r.Context(), 500)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load earnings")
		return
	}
	if rows == nil {
		rows = []wallet.EarningOwed{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"earnings": rows})
}

// payEarnings records that the operator paid a listener their current earnings by
// hand (debits the earnings + records a paid payout in one step).
func (h *Handler) payEarnings(w http.ResponseWriter, r *http.Request) {
	if h.payouts == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "payouts are not configured")
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid listener id")
		return
	}
	var body struct {
		Reference string `json:"reference"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	amt, err := h.payouts.PayEarnings(r.Context(), id, strings.TrimSpace(body.Reference))
	if err != nil {
		switch {
		case errors.Is(err, wallet.ErrNothingToPayout):
			writeErr(w, http.StatusConflict, "nothing_to_pay", "this listener has no unpaid earnings")
		case errors.Is(err, wallet.ErrNoPayoutMethod):
			writeErr(w, http.StatusBadRequest, "no_payout_method", "this listener has not set a UPI yet")
		default:
			writeErr(w, http.StatusInternalServerError, "internal", "could not record payment")
		}
		return
	}
	p := principal(r.Context())
	h.repo.Audit(r.Context(), p.ID, "earnings_paid", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"paid_paise": amt})
}

// pendingPayouts lists listener cash-outs awaiting a manual UPI transfer.
func (h *Handler) pendingPayouts(w http.ResponseWriter, r *http.Request) {
	if h.payouts == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "payouts are not configured")
		return
	}
	rows, err := h.payouts.PendingPayouts(r.Context(), 200)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load payouts")
		return
	}
	if rows == nil {
		rows = []wallet.PendingPayout{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"payouts": rows})
}

// markPayoutPaid records that the operator sent the money for a pending payout.
func (h *Handler) markPayoutPaid(w http.ResponseWriter, r *http.Request) {
	if h.payouts == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "payouts are not configured")
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid payout id")
		return
	}
	var body struct {
		Reference string `json:"reference"` // optional UTR / txn id
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	if err := h.payouts.MarkPayoutPaid(r.Context(), id, strings.TrimSpace(body.Reference)); err != nil {
		if errors.Is(err, wallet.ErrPayoutNotPending) {
			writeErr(w, http.StatusConflict, "not_pending", "this payout was already settled")
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "could not update payout")
		return
	}
	p := principal(r.Context())
	h.repo.Audit(r.Context(), p.ID, "payout_paid", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"status": "paid"})
}

// refundPayout cancels a pending payout and returns the earnings to the wallet.
func (h *Handler) refundPayout(w http.ResponseWriter, r *http.Request) {
	if h.payouts == nil {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "payouts are not configured")
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid payout id")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		reason = "refunded by operator"
	}
	if err := h.payouts.RefundPayout(r.Context(), id, reason); err != nil {
		if errors.Is(err, wallet.ErrPayoutNotPending) {
			writeErr(w, http.StatusConflict, "not_pending", "this payout was already settled")
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "could not refund payout")
		return
	}
	p := principal(r.Context())
	h.repo.Audit(r.Context(), p.ID, "payout_refund", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"status": "refunded"})
}

func (h *Handler) resolveReport(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid report id")
		return
	}
	var body struct {
		Status     string `json:"status"`     // reviewing | resolved
		Resolution string `json:"resolution"` // operator note
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body)
	if body.Status != "reviewing" && body.Status != "resolved" {
		body.Status = "resolved"
	}
	if err := h.repo.ResolveReport(r.Context(), id.String(), body.Status, body.Resolution); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not update report")
		return
	}
	p := principal(r.Context())
	h.repo.Audit(r.Context(), p.ID, "resolve_report", id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"status": body.Status})
}

func (h *Handler) verifications(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.PendingVerifications(r.Context(), 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load verifications")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verifications": rows})
}

func (h *Handler) verifyListener(w http.ResponseWriter, r *http.Request) {
	h.listenerDecision(w, r, h.repo.VerifyListener, "verify_listener", "verified")
}

func (h *Handler) rejectListener(w http.ResponseWriter, r *http.Request) {
	h.listenerDecision(w, r, h.repo.RejectListener, "reject_listener", "rejected")
}

func (h *Handler) listenerDecision(w http.ResponseWriter, r *http.Request, fn func(context.Context, uuid.UUID) error, action, status string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid account id")
		return
	}
	if err := fn(r.Context(), id); errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "not_found", "no listener profile for that account")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not update listener")
		return
	}
	p := principal(r.Context())
	h.repo.Audit(r.Context(), p.ID, action, id.String(), clientIP(r))
	h.notifyDecision(id, status)
	writeJSON(w, http.StatusOK, map[string]any{"status": status})
}

// notifyDecision tells the user their verification was approved or rejected.
// Best-effort and non-blocking: it runs in a detached goroutine with its own
// context, and any error is swallowed + logged inside the pusher, so a push
// failure never fails or slows the admin action.
func (h *Handler) notifyDecision(accountID uuid.UUID, status string) {
	if h.notifier == nil {
		return
	}
	var n push.Notification
	switch status {
	case "verified":
		n = push.Notification{Title: "You're verified", Body: "You can go online now and start listening."}
	case "rejected":
		n = push.Notification{Title: "Verification update", Body: "Your verification needs another look. You can record a new video and resubmit."}
	default:
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		h.notifier.NotifyAccount(ctx, accountID, n)
	}()
}

func (h *Handler) suspendAccount(w http.ResponseWriter, r *http.Request) {
	h.accountStatus(w, r, h.repo.SuspendAccount, "suspend_account", "suspended")
}

func (h *Handler) unsuspendAccount(w http.ResponseWriter, r *http.Request) {
	h.accountStatus(w, r, h.repo.UnsuspendAccount, "unsuspend_account", "active")
}

func (h *Handler) accountStatus(w http.ResponseWriter, r *http.Request, fn func(context.Context, uuid.UUID) error, action, status string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid account id")
		return
	}
	if err := fn(r.Context(), id); errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "not_found", "account not found")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not update account")
		return
	}
	p := principal(r.Context())
	h.repo.Audit(r.Context(), p.ID, action, id.String(), clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"status": status})
}

// getSettings returns the current global operator flags.
func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	if h.settings == nil {
		writeErr(w, http.StatusInternalServerError, "internal", "settings unavailable")
		return
	}
	enabled, err := h.settings.TranscriptionEnabled(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"transcription_enabled": enabled})
}

// setTranscription toggles the global call-transcription switch and records the
// change in the admin audit trail (target = "true"/"false").
func (h *Handler) setTranscription(w http.ResponseWriter, r *http.Request) {
	if h.settings == nil {
		writeErr(w, http.StatusInternalServerError, "internal", "settings unavailable")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !decode(w, r, &body) {
		return
	}
	value := "false"
	if body.Enabled {
		value = "true"
	}
	if err := h.settings.Set(r.Context(), settings.KeyTranscriptionEnabled, value); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not update setting")
		return
	}
	p := principal(r.Context())
	h.repo.Audit(r.Context(), p.ID, "set_transcription", value, clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"transcription_enabled": body.Enabled})
}

func (h *Handler) auditLog(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.AuditLog(r.Context(), 200)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load audit log")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": rows})
}

func (h *Handler) mfaStatus(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	enabled, err := h.repo.MFAStatus(r.Context(), p.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load mfa status")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled})
}

func (h *Handler) mfaSetup(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	secret, uri, err := h.repo.BeginMFAEnrollment(r.Context(), p.ID, p.Username)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not start mfa setup")
		return
	}
	h.repo.Audit(r.Context(), p.ID, "mfa_setup", "", clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"secret": secret, "otpauth_url": uri})
}

type otpBody struct {
	OTP string `json:"otp"`
}

func (h *Handler) mfaEnable(w http.ResponseWriter, r *http.Request) {
	var body otpBody
	if !decode(w, r, &body) {
		return
	}
	p := principal(r.Context())
	if err := h.repo.ConfirmMFA(r.Context(), p.ID, body.OTP); errors.Is(err, ErrInvalidMFA) {
		writeErr(w, http.StatusBadRequest, "invalid_mfa", "incorrect code")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not enable mfa")
		return
	}
	h.repo.Audit(r.Context(), p.ID, "mfa_enabled", "", clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true})
}

func (h *Handler) mfaDisable(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if err := h.repo.DisableMFA(r.Context(), p.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not disable mfa")
		return
	}
	h.repo.Audit(r.Context(), p.ID, "mfa_disabled", "", clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
}

// --- helpers ---

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func clientIP(r *http.Request) string {
	// We sit behind exactly one trusted reverse proxy (Caddy), which sets
	// X-Forwarded-For to the real client IP. Take the RIGHTMOST entry — the one
	// added by our proxy, closest to us — so a client that prepends spoofed
	// values (e.g. to farm fresh rate-limit buckets on admin login) cannot forge
	// its apparent IP. The leftmost entry is fully client-controlled.
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, errCode, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]string{"code": errCode, "message": msg}})
}

// rateLimiter is a tiny per-IP fixed-window limiter for the login route, to
// blunt brute-force / credential-stuffing without external infra.
//
// allow only prunes the key it is asked about, so IPs that hit once and never
// return would stay in the map forever. A janitor goroutine (started lazily on
// the first allow, stopped by stop) sweeps every window and deletes keys whose
// timestamps have all aged out, bounding memory to the IPs seen in one window.
type rateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	max    int
	window time.Duration

	janitorOnce sync.Once
	stopOnce    sync.Once
	stopCh      chan struct{} // guarded by mu; created on first start or stop
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{hits: map[string][]time.Time{}, max: 10, window: time.Minute}
}

// stopChan returns the (lazily created) stop channel.
func (l *rateLimiter) stopChan() chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopCh == nil {
		l.stopCh = make(chan struct{})
	}
	return l.stopCh
}

// startJanitor launches the sweep loop. If stop already ran, the loop exits at once.
func (l *rateLimiter) startJanitor() {
	if l.window <= 0 {
		return // nothing ever ages out; NewTicker would panic
	}
	stop := l.stopChan()
	go func() {
		t := time.NewTicker(l.window)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-t.C:
				l.sweep(now)
			}
		}
	}()
}

// stop ends the janitor goroutine. Safe to call more than once, or before any allow.
func (l *rateLimiter) stop() {
	ch := l.stopChan()
	l.stopOnce.Do(func() { close(ch) })
}

// sweep deletes every key whose timestamps are all outside the window ending at
// now. Keys with any in-window hit are left untouched, so allow's decisions
// are identical with or without the janitor.
func (l *rateLimiter) sweep(now time.Time) {
	cutoff := now.Add(-l.window)
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, ts := range l.hits {
		fresh := false
		for _, t := range ts {
			if t.After(cutoff) {
				fresh = true
				break
			}
		}
		if !fresh {
			delete(l.hits, key)
		}
	}
}

func (l *rateLimiter) allow(key string) bool {
	l.janitorOnce.Do(l.startJanitor)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-l.window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}
