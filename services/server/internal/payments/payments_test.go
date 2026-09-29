package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCreateOrder drives the client against a mock shaped like the real Razorpay
// Orders API: it asserts the request (POST /v1/orders, basic auth, amount/currency)
// and parses a real-shaped order response.
func TestCreateOrder(t *testing.T) {
	var sawUser, sawPass, sawPath, sawMethod string
	var sawAmount float64
	var sawCurrency string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawMethod, sawPath = r.Method, r.URL.Path
		sawUser, sawPass, _ = r.BasicAuth()
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sawAmount, _ = body["amount"].(float64)
		sawCurrency, _ = body["currency"].(string)
		_, _ = io.WriteString(w, `{
			"id":"order_DESlLckIVRkHWj","entity":"order","amount":5000,
			"amount_paid":0,"amount_due":5000,"currency":"INR","receipt":"wallet_x",
			"status":"created","attempts":0,"notes":[],"created_at":1572502745}`)
	}))
	defer srv.Close()

	c := NewClient("rzp_test_key", "secretpass", srv.URL)
	o, err := c.CreateOrder(context.Background(), 5000, "wallet_x", map[string]string{"account_id": "abc"})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if sawMethod != "POST" || sawPath != "/v1/orders" {
		t.Errorf("request = %s %s, want POST /v1/orders", sawMethod, sawPath)
	}
	if sawUser != "rzp_test_key" || sawPass != "secretpass" {
		t.Errorf("basic auth = %s/%s, want rzp_test_key/secretpass", sawUser, sawPass)
	}
	if sawAmount != 5000 || sawCurrency != "INR" {
		t.Errorf("body amount/currency = %v/%s, want 5000/INR", sawAmount, sawCurrency)
	}
	if o.ID != "order_DESlLckIVRkHWj" || o.Amount != 5000 || o.Status != "created" {
		t.Errorf("parsed order = %+v", o)
	}
}

func sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// TestWebhookSignature_CanonicalVector proves our HMAC-SHA256/hex matches the
// world byte-for-byte, using the widely-published RFC-style vector
// (key="key", msg="The quick brown fox jumps over the lazy dog").
func TestWebhookSignature_CanonicalVector(t *testing.T) {
	body := []byte("The quick brown fox jumps over the lazy dog")
	const knownSig = "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8"
	if !VerifyWebhookSignature(body, knownSig, "key") {
		t.Fatal("known HMAC-SHA256 vector rejected — our signature algorithm is wrong")
	}
	if VerifyWebhookSignature(append(body, '!'), knownSig, "key") {
		t.Fatal("tampered body accepted")
	}
	if VerifyWebhookSignature(body, knownSig, "wrong-secret") {
		t.Fatal("wrong secret accepted")
	}
}

func TestVerifyPaymentSignature(t *testing.T) {
	const secret = "EnLs21M47BllR3X8PSFtjtbd"
	order, pay := "order_DESlLckIVRkHWj", "pay_DESlfW9H8K9uqM"
	good := sign([]byte(order+"|"+pay), secret)
	if !VerifyPaymentSignature(order, pay, good, secret) {
		t.Fatal("valid checkout signature rejected")
	}
	if VerifyPaymentSignature(order, "pay_TAMPERED", good, secret) {
		t.Fatal("tampered payment id accepted")
	}
}

// realCapturedPayload is the exact Razorpay payment.captured webhook body shape
// from the official docs (amount in paise = 100). The handler verifies the
// signature over THESE bytes, so we sign them verbatim.
const realCapturedPayload = `{
  "entity": "event",
  "account_id": "acc_BFQ7uQEaa7j2z7",
  "event": "payment.captured",
  "contains": ["payment"],
  "payload": {
    "payment": {
      "entity": {
        "id": "pay_DESlfW9H8K9uqM",
        "entity": "payment",
        "amount": 100,
        "currency": "INR",
        "status": "captured",
        "order_id": "order_DESlLckIVRkHWj",
        "method": "netbanking",
        "captured": true,
        "email": "gaurav.kumar@example.com",
        "contact": "+919876543210",
        "created_at": 1567674599
      }
    }
  },
  "created_at": 1567674606
}`

func payDeps(t *testing.T) (*Handler, *wallet.Repo, *pgxpool.Pool, string) {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`TRUNCATE wallet_ledger, escrows, payment_intents, listener_payouts, wallets RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	w := wallet.NewRepo(pool)
	const secret = "whsec_test_123"
	h := NewHandler(NewRepo(pool), nil, w, secret, nil)
	return h, w, pool, secret
}

func mkAccount(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	h := uuid.New()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO accounts (phone_hash, role) VALUES ($1,'seeker') RETURNING id`, h[:]).Scan(&id); err != nil {
		t.Fatalf("account: %v", err)
	}
	return id
}

func postWebhook(h *Handler, body, sig string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/razorpay", strings.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", sig)
	rec := httptest.NewRecorder()
	h.webhook(rec, req)
	return rec
}

func TestWebhook_CreditsWallet_Idempotent(t *testing.T) {
	h, w, pool, secret := payDeps(t)
	ctx := context.Background()
	acc := mkAccount(t, pool)
	if err := h.repo.CreateIntent(ctx, acc, 100, "order_DESlLckIVRkHWj"); err != nil {
		t.Fatalf("intent: %v", err)
	}

	sig := sign([]byte(realCapturedPayload), secret)
	if rec := postWebhook(h, realCapturedPayload, sig); rec.Code != http.StatusOK {
		t.Fatalf("webhook = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if bal, _ := w.Balance(ctx, acc); bal != 100 {
		t.Fatalf("balance after capture = %d, want 100", bal)
	}
	// Replay the identical webhook — must NOT double-credit.
	if rec := postWebhook(h, realCapturedPayload, sig); rec.Code != http.StatusOK {
		t.Fatalf("replay = %d, want 200", rec.Code)
	}
	if bal, _ := w.Balance(ctx, acc); bal != 100 {
		t.Errorf("balance after replay = %d, want 100 (idempotent)", bal)
	}
}

func TestWebhook_RejectsBadSignature(t *testing.T) {
	h, w, pool, _ := payDeps(t)
	ctx := context.Background()
	acc := mkAccount(t, pool)
	_ = h.repo.CreateIntent(ctx, acc, 100, "order_DESlLckIVRkHWj")

	rec := postWebhook(h, realCapturedPayload, "deadbeef")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad sig = %d, want 401", rec.Code)
	}
	if bal, _ := w.Balance(ctx, acc); bal != 0 {
		t.Errorf("balance after rejected webhook = %d, want 0", bal)
	}
}

func TestWebhook_RejectsAmountMismatch(t *testing.T) {
	h, w, pool, secret := payDeps(t)
	ctx := context.Background()
	acc := mkAccount(t, pool)
	// Intent says ₹2 (200 paise) but the captured payload says 100 → refuse.
	_ = h.repo.CreateIntent(ctx, acc, 200, "order_DESlLckIVRkHWj")

	sig := sign([]byte(realCapturedPayload), secret)
	rec := postWebhook(h, realCapturedPayload, sig)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("amount mismatch = %d, want 400", rec.Code)
	}
	if bal, _ := w.Balance(ctx, acc); bal != 0 {
		t.Errorf("balance after mismatch = %d, want 0 (not credited)", bal)
	}
}

// TestWebhook_RetryAfterPaidButUncredited reproduces the under-credit bug: an
// earlier delivery flipped the intent to paid but the wallet credit never landed
// (DB fault / crash between the two steps). Razorpay retries; the retry must now
// credit instead of short-circuiting on status=paid.
func TestWebhook_RetryAfterPaidButUncredited(t *testing.T) {
	h, w, pool, secret := payDeps(t)
	ctx := context.Background()
	acc := mkAccount(t, pool)
	if err := h.repo.CreateIntent(ctx, acc, 100, "order_DESlLckIVRkHWj"); err != nil {
		t.Fatalf("intent: %v", err)
	}
	// Simulate the first delivery dying after MarkPaid, before Topup.
	if ok, err := h.repo.MarkPaid(ctx, "order_DESlLckIVRkHWj", "pay_DESlfW9H8K9uqM"); err != nil || !ok {
		t.Fatalf("markpaid: ok=%v err=%v", ok, err)
	}
	if bal, _ := w.Balance(ctx, acc); bal != 0 {
		t.Fatalf("precondition: balance = %d, want 0 (uncredited)", bal)
	}
	sig := sign([]byte(realCapturedPayload), secret)
	if rec := postWebhook(h, realCapturedPayload, sig); rec.Code != http.StatusOK {
		t.Fatalf("retry = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if bal, _ := w.Balance(ctx, acc); bal != 100 {
		t.Fatalf("balance after retry = %d, want 100 (retry must credit)", bal)
	}
	// A further replay stays idempotent.
	postWebhook(h, realCapturedPayload, sig)
	if bal, _ := w.Balance(ctx, acc); bal != 100 {
		t.Fatalf("balance after 2nd replay = %d, want 100", bal)
	}
}

// TestWebhook_OtherPaymentOnPaidOrderIgnored: once an order recorded payment A,
// a webhook for a different payment B on the same order must not credit.
func TestWebhook_OtherPaymentOnPaidOrderIgnored(t *testing.T) {
	h, w, pool, secret := payDeps(t)
	ctx := context.Background()
	acc := mkAccount(t, pool)
	_ = h.repo.CreateIntent(ctx, acc, 100, "order_DESlLckIVRkHWj")
	if ok, _ := h.repo.MarkPaid(ctx, "order_DESlLckIVRkHWj", "pay_OTHER000000001"); !ok {
		t.Fatal("markpaid failed")
	}
	sig := sign([]byte(realCapturedPayload), secret) // payload is pay_DESlfW9H8K9uqM
	if rec := postWebhook(h, realCapturedPayload, sig); rec.Code != http.StatusOK {
		t.Fatalf("webhook = %d, want 200", rec.Code)
	}
	if bal, _ := w.Balance(ctx, acc); bal != 0 {
		t.Fatalf("balance = %d, want 0 (foreign payment must not credit)", bal)
	}
}

// TestReconcile_CreditsStrandedPaidIntent: the reconciler credits a paid intent
// with no credit once it is past the grace window, exactly once.
func TestReconcile_CreditsStrandedPaidIntent(t *testing.T) {
	h, w, pool, _ := payDeps(t)
	ctx := context.Background()
	acc := mkAccount(t, pool)
	_ = h.repo.CreateIntent(ctx, acc, 250, "order_STRANDED00001")
	if ok, _ := h.repo.MarkPaid(ctx, "order_STRANDED00001", "pay_STRANDED00001"); !ok {
		t.Fatal("markpaid failed")
	}
	// Inside the grace window: untouched.
	if n, err := h.ReconcileOnce(ctx); err != nil || n != 0 {
		t.Fatalf("fresh reconcile = %d err=%v, want 0", n, err)
	}
	// Age it past the grace window.
	if _, err := pool.Exec(ctx, `UPDATE payment_intents SET updated_at = now() - interval '10 minutes' WHERE razorpay_order_id='order_STRANDED00001'`); err != nil {
		t.Fatalf("age: %v", err)
	}
	if n, err := h.ReconcileOnce(ctx); err != nil || n != 1 {
		t.Fatalf("reconcile = %d err=%v, want 1", n, err)
	}
	if bal, _ := w.Balance(ctx, acc); bal != 250 {
		t.Fatalf("balance = %d, want 250", bal)
	}
	if n, _ := h.ReconcileOnce(ctx); n != 0 {
		t.Fatalf("second reconcile = %d, want 0 (already credited)", n)
	}
	if bal, _ := w.Balance(ctx, acc); bal != 250 {
		t.Fatalf("balance after 2nd reconcile = %d, want 250", bal)
	}
}
