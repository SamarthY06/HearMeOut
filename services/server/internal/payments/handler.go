package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Crediter credits a confirmed payment into a wallet (implemented by *wallet.Repo).
type Crediter interface {
	Topup(ctx context.Context, accountID uuid.UUID, amount int64, paymentID string) (int64, error)
}

// PayoutFinalizer settles a RazorpayX payout webhook result (implemented by
// *wallet.Repo).
type PayoutFinalizer interface {
	FinalizePayout(ctx context.Context, payoutID, status string) error
}

// Handler exposes the order-creation endpoint and the Razorpay webhook.
type Handler struct {
	repo          *Repo
	client        *Client // nil when Razorpay isn't configured
	wallet        Crediter
	webhookSecret string
	authMW        func(http.Handler) http.Handler
	// Payout (money-out) webhook. Both nil/empty when RazorpayX isn't configured,
	// in which case the /razorpayx webhook rejects everything.
	payouts     PayoutFinalizer
	xWebhookSec string
}

// NewHandler builds the payments handler. client/webhookSecret may be empty
// (then only dev-topup funds wallets and the webhook rejects everything).
func NewHandler(repo *Repo, client *Client, wallet Crediter, webhookSecret string, authMW func(http.Handler) http.Handler) *Handler {
	return &Handler{repo: repo, client: client, wallet: wallet, webhookSecret: webhookSecret, authMW: authMW}
}

// SetPayoutWebhook wires the RazorpayX payout webhook: it verifies against
// webhookSecret and settles results via finalizer. Called at startup only when
// RazorpayX is configured.
func (h *Handler) SetPayoutWebhook(finalizer PayoutFinalizer, webhookSecret string) {
	h.payouts = finalizer
	h.xWebhookSec = webhookSecret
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
	mux.HandleFunc("POST /v1/webhooks/razorpayx", h.payoutWebhook)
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
	if !found || intent.Status != "created" {
		// Unknown order or already processed — ack without crediting.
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

	ok, err := h.repo.MarkPaid(r.Context(), pay.OrderID, pay.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not mark paid")
		return
	}
	if !ok {
		// A concurrent webhook already claimed it.
		writeJSON(w, http.StatusOK, map[string]any{"status": "noop"})
		return
	}
	if _, err := h.wallet.Topup(r.Context(), intent.AccountID, intent.Amount, pay.ID); err != nil {
		slog.Error("wallet topup from webhook", "err", err, "order", pay.OrderID)
		writeErr(w, http.StatusInternalServerError, "internal", "credit failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "credited", "amount": intent.Amount})
}

// payoutWebhook handles RazorpayX payout webhooks (money-out). It verifies the
// signature over the RAW body, then settles the matching payout: payout.processed
// marks it paid, a terminal failure marks it failed and refunds the listener's
// wallet. All other events are acknowledged so RazorpayX stops retrying.
func (h *Handler) payoutWebhook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_body", "could not read body")
		return
	}
	sig := r.Header.Get("X-Razorpay-Signature")
	if h.payouts == nil || h.xWebhookSec == "" || !VerifyWebhookSignature(raw, sig, h.xWebhookSec) {
		writeErr(w, http.StatusUnauthorized, "bad_signature", "signature mismatch")
		return
	}
	var ev PayoutWebhookEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", "could not parse event")
		return
	}
	// Only payout lifecycle events carry a payout entity we act on.
	if !strings.HasPrefix(ev.Event, "payout.") || ev.Payload.Payout.Entity.ID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": ev.Event})
		return
	}
	pe := ev.Payload.Payout.Entity
	if err := h.payouts.FinalizePayout(r.Context(), pe.ID, pe.Status); err != nil {
		slog.Error("finalize payout from webhook", "err", err, "payout", pe.ID)
		writeErr(w, http.StatusInternalServerError, "internal", "could not settle payout")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "payout": pe.ID, "state": pe.Status})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
