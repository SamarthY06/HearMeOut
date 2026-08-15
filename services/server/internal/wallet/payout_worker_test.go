package wallet

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeGateway stands in for the RazorpayX payout gateway. It records calls and
// returns a scripted status/error so the worker's money logic can be exercised
// without hitting the network.
type fakeGateway struct {
	mu           sync.Mutex
	ensureCalls  int
	payoutCalls  int
	lastIdem     string
	ensureErr    error
	payoutErr    error
	payoutStatus string // status CreatePayout reports (queued|processed|reversed|...)
}

func (f *fakeGateway) EnsureFundAccount(_ context.Context, ref, _, _, contactID, faID string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensureCalls++
	if f.ensureErr != nil {
		return contactID, faID, f.ensureErr
	}
	if contactID == "" {
		contactID = "cont_" + ref[:8]
	}
	if faID == "" {
		faID = "fa_" + ref[:8]
	}
	return contactID, faID, nil
}

func (f *fakeGateway) CreatePayout(_ context.Context, idem, _ string, _ int64, ref, _ string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.payoutCalls++
	f.lastIdem = idem
	if f.payoutErr != nil {
		return "", "", f.payoutErr
	}
	return "pout_" + ref[:8], f.payoutStatus, nil
}

// earner creates a verified-style listener with `amount` withdrawable earnings
// and a UPI set, then withdraws — leaving exactly one pending payout to fulfil.
func earner(t *testing.T, r *Repo, pool *pgxpool.Pool, amount int64) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	listener := acct(t, pool, "listener")
	if _, err := r.Topup(ctx, seeker, amount, "pay_"+uuid.NewString()); err != nil {
		t.Fatalf("topup: %v", err)
	}
	sess := "sess_" + uuid.NewString()
	if err := r.Hold(ctx, seeker, amount, "session", sess); err != nil {
		t.Fatalf("hold: %v", err)
	}
	if err := r.Settle(ctx, "session", sess, listener); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if err := r.SetUPI(ctx, listener, "listener@okbank"); err != nil {
		t.Fatalf("setUPI: %v", err)
	}
	if _, err := r.Withdraw(ctx, listener, "instant"); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	return listener
}

func payoutRow(t *testing.T, pool *pgxpool.Pool, listener uuid.UUID) (id uuid.UUID, status, rzpID string, attempts int) {
	t.Helper()
	var rzp *string
	err := pool.QueryRow(context.Background(),
		`SELECT id, status, razorpay_payout_id, attempts FROM listener_payouts WHERE listener_id=$1`,
		listener).Scan(&id, &status, &rzp, &attempts)
	if err != nil {
		t.Fatalf("read payout: %v", err)
	}
	if rzp != nil {
		rzpID = *rzp
	}
	return
}

// TestPayout_InFlight_ThenWebhookPaid: gateway queues the payout (async), so the
// row goes 'processing' with the payout id stored and the wallet stays debited;
// the processed webhook then settles it to 'paid'.
func TestPayout_InFlight_ThenWebhookPaid(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	fg := &fakeGateway{payoutStatus: "queued"}
	r.SetPayoutGateway(fg)

	listener := earner(t, r, pool, 20000)
	if n, err := r.RunPayoutFulfillment(ctx, 10); err != nil || n != 1 {
		t.Fatalf("fulfil = %d err=%v, want 1", n, err)
	}
	id, status, rzp, _ := payoutRow(t, pool, listener)
	if status != "processing" || rzp == "" {
		t.Fatalf("after submit: status=%s rzp=%s, want processing + payout id", status, rzp)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 0 {
		t.Fatalf("balance while processing = %d, want 0 (still debited)", bal)
	}
	// A second pass must NOT re-submit an already-processing payout.
	if n, _ := r.RunPayoutFulfillment(ctx, 10); n != 0 {
		t.Fatalf("second pass advanced %d, want 0 (nothing pending)", n)
	}
	if fg.payoutCalls != 1 {
		t.Fatalf("CreatePayout called %d times, want 1", fg.payoutCalls)
	}
	// Webhook settles it.
	if err := r.FinalizePayout(ctx, rzp, "processed"); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if _, status, _, _ = payoutRow(t, pool, listener); status != "paid" {
		t.Fatalf("after webhook: status=%s, want paid", status)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 0 {
		t.Fatalf("balance after paid = %d, want 0", bal)
	}
	// Idempotent redelivery.
	if err := r.FinalizePayout(ctx, rzp, "processed"); err != nil {
		t.Fatalf("finalize redelivery: %v", err)
	}
	_ = id
}

// TestPayout_ImmediateProcessed: a synchronous 'processed' status settles to paid
// in the same pass without needing a webhook.
func TestPayout_ImmediateProcessed(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	r.SetPayoutGateway(&fakeGateway{payoutStatus: "processed"})

	listener := earner(t, r, pool, 15000)
	if _, err := r.RunPayoutFulfillment(ctx, 10); err != nil {
		t.Fatalf("fulfil: %v", err)
	}
	if _, status, _, _ := payoutRow(t, pool, listener); status != "paid" {
		t.Fatalf("status=%s, want paid", status)
	}
}

// TestPayout_RetriesThenFailsAndRefunds: a gateway that always errors is retried
// until the attempt cap, then the payout is failed AND the debited earnings are
// refunded to the wallet (so the listener never loses money to a broken payout).
func TestPayout_RetriesThenFailsAndRefunds(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	fg := &fakeGateway{payoutErr: errors.New("gateway down")}
	r.SetPayoutGateway(fg)

	listener := earner(t, r, pool, 20000)
	// Before the cap, each pass returns the payout to pending.
	for i := 1; i < maxPayoutAttempts; i++ {
		if _, err := r.RunPayoutFulfillment(ctx, 10); err != nil {
			t.Fatalf("fulfil pass %d: %v", i, err)
		}
		if _, status, _, attempts := payoutRow(t, pool, listener); status != "pending" || attempts != i {
			t.Fatalf("pass %d: status=%s attempts=%d, want pending + attempts=%d", i, status, attempts, i)
		}
		if bal, _ := r.Balance(ctx, listener); bal != 0 {
			t.Fatalf("pass %d: balance=%d, want 0 (not yet refunded)", i, bal)
		}
	}
	// The capped pass fails and refunds.
	if _, err := r.RunPayoutFulfillment(ctx, 10); err != nil {
		t.Fatalf("final fulfil: %v", err)
	}
	if _, status, _, _ := payoutRow(t, pool, listener); status != "failed" {
		t.Fatalf("status=%s, want failed", status)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 20000 {
		t.Fatalf("balance after refund = %d, want 20000 (earnings returned)", bal)
	}
	if wd, _ := r.WithdrawableBalance(ctx, listener); wd != 20000 {
		t.Fatalf("withdrawable after refund = %d, want 20000", wd)
	}
}

// TestPayout_WebhookReversalRefunds: an in-flight payout later reversed by the
// bank is failed and refunded via the webhook path.
func TestPayout_WebhookReversalRefunds(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	r.SetPayoutGateway(&fakeGateway{payoutStatus: "processing"})

	listener := earner(t, r, pool, 12000)
	if _, err := r.RunPayoutFulfillment(ctx, 10); err != nil {
		t.Fatalf("fulfil: %v", err)
	}
	_, _, rzp, _ := payoutRow(t, pool, listener)
	if rzp == "" {
		t.Fatal("no payout id stored")
	}
	if err := r.FinalizePayout(ctx, rzp, "reversed"); err != nil {
		t.Fatalf("finalize reversed: %v", err)
	}
	if _, status, _, _ := payoutRow(t, pool, listener); status != "failed" {
		t.Fatalf("status=%s, want failed", status)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 12000 {
		t.Fatalf("balance after reversal = %d, want 12000 (refunded)", bal)
	}
	// A processed webhook arriving after a terminal failure must NOT flip it back
	// or double-credit.
	if err := r.FinalizePayout(ctx, rzp, "processed"); err != nil {
		t.Fatalf("late processed: %v", err)
	}
	if _, status, _, _ := payoutRow(t, pool, listener); status != "failed" {
		t.Fatalf("status flipped to %s after terminal failure, want failed", status)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 12000 {
		t.Fatalf("balance after late processed = %d, want 12000 (no double credit)", bal)
	}
}

// TestPayout_FundAccountCached: the RazorpayX contact/fund-account ids are
// created once and reused across a listener's subsequent payouts.
func TestPayout_FundAccountCached(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	fg := &fakeGateway{payoutStatus: "processed"}
	r.SetPayoutGateway(fg)

	listener := earner(t, r, pool, 15000)
	if _, err := r.RunPayoutFulfillment(ctx, 10); err != nil {
		t.Fatalf("fulfil 1: %v", err)
	}
	// Cached ids are persisted on the payout method.
	var contactID, faID *string
	if err := pool.QueryRow(ctx,
		`SELECT razorpay_contact_id, razorpay_fund_account_id FROM listener_payout_methods WHERE account_id=$1`,
		listener).Scan(&contactID, &faID); err != nil {
		t.Fatalf("read cache: %v", err)
	}
	if contactID == nil || faID == nil {
		t.Fatalf("fund account not cached: contact=%v fa=%v", contactID, faID)
	}

	// A second earning + withdrawal reuses the cached ids (EnsureFundAccount is
	// still called, but returns the cached pair without creating anything new —
	// asserted by the ids staying identical).
	seeker2 := acct(t, pool, "seeker")
	if _, err := r.Topup(ctx, seeker2, 11000, "pay_second"); err != nil {
		t.Fatalf("topup2: %v", err)
	}
	if err := r.Hold(ctx, seeker2, 11000, "session", "sess_second"); err != nil {
		t.Fatalf("hold2: %v", err)
	}
	if err := r.Settle(ctx, "session", "sess_second", listener); err != nil {
		t.Fatalf("settle2: %v", err)
	}
	if _, err := r.Withdraw(ctx, listener, "instant"); err != nil {
		t.Fatalf("withdraw2: %v", err)
	}
	if _, err := r.RunPayoutFulfillment(ctx, 10); err != nil {
		t.Fatalf("fulfil 2: %v", err)
	}
	var contactID2, faID2 *string
	if err := pool.QueryRow(ctx,
		`SELECT razorpay_contact_id, razorpay_fund_account_id FROM listener_payout_methods WHERE account_id=$1`,
		listener).Scan(&contactID2, &faID2); err != nil {
		t.Fatalf("read cache 2: %v", err)
	}
	if *contactID2 != *contactID || *faID2 != *faID {
		t.Fatalf("fund account ids changed on second payout: %s/%s -> %s/%s",
			*contactID, *faID, *contactID2, *faID2)
	}
}

// TestPayout_InertWithoutGateway: with no gateway wired, pending payouts are left
// untouched (money-out stays off).
func TestPayout_InertWithoutGateway(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()

	listener := earner(t, r, pool, 15000)
	if n, err := r.RunPayoutFulfillment(ctx, 10); err != nil || n != 0 {
		t.Fatalf("fulfil = %d err=%v, want 0 (inert)", n, err)
	}
	if _, status, _, _ := payoutRow(t, pool, listener); status != "pending" {
		t.Fatalf("status=%s, want pending (untouched)", status)
	}
}
