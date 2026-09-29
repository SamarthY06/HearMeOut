package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Crediter credits a confirmed payment into a wallet (implemented by *wallet.Repo).
type Crediter interface {
	Topup(ctx context.Context, accountID uuid.UUID, amount int64, paymentID string) (int64, error)
}

// Handler exposes the order-creation endpoint and the Razorpay webhook.
type Handler struct {
	repo          *Repo
	client        *Client // nil when Razorpay isn't configured
	wallet        Crediter
	webhookSecret string
	authMW        func(http.Handler) http.Handler
}

// NewHandler builds the payments handler. client/webhookSecret may be empty
// (then only dev-topup funds wallets and the webhook rejects everything).
func NewHandler(repo *Repo, client *Client, wallet Crediter, webhookSecret string, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{repo: repo, client: client, wallet: wallet, webhookSecret: webhookSecret, authMW: authMW}
}

// RegisterRoutes mounts payment routes. The webhook is unauthenticated (it is
// signature-verified instead).
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	if h.client != nil {
		mux.Handle("POST /v1/wallet/order", h.authMW(http.HandlerFunc(h.createOrder)))
		mux.HandleFunc("GET /checkout", h.Checkout)
		mux.HandleFunc("GET /checkout/done", h.CheckoutDone)
		mux.HandleFunc("POST /checkout/done", h.CheckoutDone)
	}
	mux.HandleFunc("POST /v1/webhooks/razorpay", h.webhook)
}

type createOrderBody struct {
	AmountPaise int64 `json:"amount_paise"`
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body createOrderBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil || body.AmountPaise <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid_input", "amount_paise must be positive")
		return
	}
	// Razorpay caps receipt at 40 chars; "wallet_"+UUID(36) is 43. Strip the
	// UUID dashes -> "w_"+32 = 34 chars (still unique per account).
	receipt := "w_" + strings.ReplaceAll(p.AccountID.String(), "-", "")
	order, err := h.client.CreateOrder(r.Context(), body.AmountPaise,
		receipt, map[string]string{"account_id": p.AccountID.String()})
	if err != nil {
		slog.Error("razorpay create order", "err", err)
		writeErr(w, http.StatusBadGateway, "gateway", "could not create order")
		return
	}
	if err := h.repo.CreateIntent(r.Context(), p.AccountID, body.AmountPaise, order.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not record order")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"order_id": order.ID,
		"key_id":   h.client.KeyID(),
		"amount":   body.AmountPaise,
		"currency": "INR",
		// Hosted checkout URL the app opens in an in-app browser (no native SDK).
		"checkout_url": fmt.Sprintf("/checkout?order_id=%s&amount=%d", order.ID, body.AmountPaise),
	})
}

// webhook handles Razorpay webhooks. It verifies the signature over the RAW body
// (re-marshaling would change the hash), then credits the wallet on
// payment.captured — amount-checked and idempotent.
func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_body", "could not read body")
		return
	}
	sig := r.Header.Get("X-Razorpay-Signature")
	if h.webhookSecret == "" || !VerifyWebhookSignature(raw, sig, h.webhookSecret) {
		writeErr(w, http.StatusUnauthorized, "bad_signature", "signature mismatch")
		return
	}

	var ev WebhookEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", "could not parse event")
		return
	}
	// We only act on captured payments; acknowledge everything else so Razorpay
	// stops retrying.
	if ev.Event != "payment.captured" {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": ev.Event})
		return
	}
	pay := ev.Payload.Payment.Entity

	intent, found, err := h.repo.ByOrder(r.Context(), pay.OrderID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "lookup failed")
		return
	}
	if !found || (intent.Status != "created" && intent.Status != "paid") {
		// Unknown order, or an intent in a terminal non-paid state: ack without
		// crediting so Razorpay stops retrying.
		writeJSON(w, http.StatusOK, map[string]any{"status": "noop"})
		return
	}
	// Defend against a captured-for-less mismatch: the captured amount must match
	// what we recorded. Refuse (and don't mark paid) otherwise.
	if pay.Amount != intent.Amount {
		slog.Warn("razorpay amount mismatch", "order", pay.OrderID, "want", intent.Amount, "got", pay.Amount)
		writeErr(w, http.StatusBadRequest, "amount_mismatch", "captured amount does not match order")
		return
	}

	// The two writes below must not be abandoned halfway because Razorpay's HTTP
	// client gave up on us: detach them from the request's cancellation (keeping
	// a bound) so a slow DB can't turn "marked paid" into "never credited".
	wctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
	defer cancel()

	if intent.Status == "created" {
		ok, err := h.repo.MarkPaid(wctx, pay.OrderID, pay.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "could not mark paid")
			return
		}
		if !ok {
			// A concurrent webhook flipped it first. Re-read which payment it
			// recorded and fall through to ensure that credit landed.
			if intent, _, err = h.repo.ByOrder(wctx, pay.OrderID); err != nil {
				writeErr(w, http.StatusInternalServerError, "internal", "lookup failed")
				return
			}
		} else {
			intent.PaymentID = pay.ID
		}
	}
	// Status is paid here. Only the payment recorded on the intent may credit it:
	// a different captured payment for the same order must never credit twice.
	if intent.PaymentID != pay.ID {
		slog.Warn("razorpay webhook for a payment the order did not record", "order", pay.OrderID, "recorded", intent.PaymentID, "got", pay.ID)
		writeJSON(w, http.StatusOK, map[string]any{"status": "noop"})
		return
	}
	// Ensure the credit. Topup is idempotent on topup:<payment_id>, so this is a
	// no-op when an earlier delivery already credited and the real credit when
	// an earlier delivery marked paid but failed (or crashed) before crediting.
	// Returning noop here instead used to strand paid-but-uncredited money.
	if _, err := h.wallet.Topup(wctx, intent.AccountID, intent.Amount, pay.ID); err != nil {
		slog.Error("wallet topup from webhook", "err", err, "order", pay.OrderID)
		writeErr(w, http.StatusInternalServerError, "internal", "credit failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "credited", "amount": intent.Amount})
}

// ReconcileOnce credits any intent that was marked paid but whose wallet credit
// never landed (the webhook's second step failed and Razorpay's retries ran out).
// Safe to run repeatedly and concurrently with webhooks: the credit is idempotent
// on the payment id. Returns how many intents were credited.
func (h *Handler) ReconcileOnce(ctx context.Context) (int, error) {
	stale, err := h.repo.UncreditedPaid(ctx, 2*time.Minute, 100)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, it := range stale {
		if _, err := h.wallet.Topup(ctx, it.AccountID, it.Amount, it.PaymentID); err != nil {
			slog.Error("reconcile paid intent", "err", err, "payment", it.PaymentID)
			continue
		}
		slog.Warn("reconciled paid-but-uncredited intent", "payment", it.PaymentID, "amount", it.Amount)
		n++
	}
	return n, nil
}

// RunReconciler runs ReconcileOnce on a ticker until ctx is cancelled.
func (h *Handler) RunReconciler(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := h.ReconcileOnce(ctx); err != nil {
				slog.Warn("payment reconcile tick failed", "err", err)
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
