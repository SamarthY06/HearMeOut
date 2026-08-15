package payments

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeFinalizer records FinalizePayout calls so the webhook wiring can be
// asserted without a database.
type fakeFinalizer struct {
	calls []struct{ id, status string }
	err   error
}

func (f *fakeFinalizer) FinalizePayout(_ context.Context, id, status string) error {
	f.calls = append(f.calls, struct{ id, status string }{id, status})
	return f.err
}

const processedPayout = `{
  "event": "payout.processed",
  "payload": { "payout": { "entity": {
    "id": "pout_ABC123",
    "status": "processed",
    "amount": 20000,
    "reference_id": "ref-1"
  } } }
}`

func postPayoutWebhook(h *Handler, body, sig string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/razorpayx", strings.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", sig)
	rec := httptest.NewRecorder()
	h.payoutWebhook(rec, req)
	return rec
}

// TestPayoutWebhook_SettlesOnValidSignature: a signed payout.processed event is
// routed to the finalizer with the payout id + status.
func TestPayoutWebhook_SettlesOnValidSignature(t *testing.T) {
	const secret = "whsec_payout_test"
	fin := &fakeFinalizer{}
	h := NewHandler(nil, nil, nil, "", nil)
	h.SetPayoutWebhook(fin, secret)

	sig := sign([]byte(processedPayout), secret)
	if rec := postPayoutWebhook(h, processedPayout, sig); rec.Code != http.StatusOK {
		t.Fatalf("webhook = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if len(fin.calls) != 1 || fin.calls[0].id != "pout_ABC123" || fin.calls[0].status != "processed" {
		t.Fatalf("finalizer calls = %+v, want one (pout_ABC123, processed)", fin.calls)
	}
}

// TestPayoutWebhook_RejectsBadSignature: an unsigned/forged event never reaches
// the finalizer (no money-out state change).
func TestPayoutWebhook_RejectsBadSignature(t *testing.T) {
	fin := &fakeFinalizer{}
	h := NewHandler(nil, nil, nil, "", nil)
	h.SetPayoutWebhook(fin, "whsec_payout_test")

	if rec := postPayoutWebhook(h, processedPayout, "deadbeef"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad sig = %d, want 401", rec.Code)
	}
	if len(fin.calls) != 0 {
		t.Fatalf("finalizer called on bad signature: %+v", fin.calls)
	}
}

// TestPayoutWebhook_IgnoresNonPayoutEvents: a signed but unrelated event is
// acknowledged (200) without touching the finalizer, so RazorpayX stops
// retrying.
func TestPayoutWebhook_IgnoresNonPayoutEvents(t *testing.T) {
	const secret = "whsec_payout_test"
	fin := &fakeFinalizer{}
	h := NewHandler(nil, nil, nil, "", nil)
	h.SetPayoutWebhook(fin, secret)

	body := `{"event":"transaction.created","payload":{}}`
	sig := sign([]byte(body), secret)
	if rec := postPayoutWebhook(h, body, sig); rec.Code != http.StatusOK {
		t.Fatalf("unrelated event = %d, want 200", rec.Code)
	}
	if len(fin.calls) != 0 {
		t.Fatalf("finalizer called on unrelated event: %+v", fin.calls)
	}
}
