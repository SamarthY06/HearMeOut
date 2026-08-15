package wallet

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// maxPayoutAttempts caps fulfilment retries. After this many failed attempts the
// payout is marked failed and the debited earnings are refunded to the wallet,
// so money is never stuck "processing" forever.
const maxPayoutAttempts = 3

// PayoutGateway fulfils money-out via RazorpayX. Implemented by *payments.XClient.
// Kept as an interface so the wallet package never imports payments.
type PayoutGateway interface {
	// EnsureFundAccount returns a RazorpayX fund_account_id for the listener's UPI,
	// creating the contact/fund account when the cached ids are empty. Returns the
	// (contactID, fundAccountID) pair to persist.
	EnsureFundAccount(ctx context.Context, contactRef, name, upi, contactID, fundAccountID string) (string, string, error)
	// CreatePayout initiates a payout. idemKey dedupes retries. Returns the payout
	// id and its current status.
	CreatePayout(ctx context.Context, idemKey, fundAccountID string, amountPaise int64, refID, narration string) (payoutID, status string, err error)
}

// pendingPayout is one queued payout the worker is about to fulfil.
type pendingPayout struct {
	id         uuid.UUID
	listenerID uuid.UUID
	amount     int64
	upi        string
	attempts   int
}

// RunPayoutFulfillment fulfils up to batch pending payouts via RazorpayX. It is
// a no-op when no gateway is configured (money-out stays inert). Safe to call on
// a ticker; each payout is claimed atomically so overlapping runs never
// double-pay. Returns the number of payouts advanced (submitted, paid, or
// failed) this pass.
func (r *Repo) RunPayoutFulfillment(ctx context.Context, batch int) (int, error) {
	if r.payoutGW == nil {
		return 0, nil
	}
	if batch <= 0 {
		batch = 20
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, listener_id, amount_paise, COALESCE(upi_id,''), attempts
		   FROM listener_payouts
		  WHERE status='pending'
		  ORDER BY created_at
		  LIMIT $1`, batch)
	if err != nil {
		return 0, err
	}
	var pending []pendingPayout
	for rows.Next() {
		var p pendingPayout
		if err := rows.Scan(&p.id, &p.listenerID, &p.amount, &p.upi, &p.attempts); err != nil {
			rows.Close()
			return 0, err
		}
		pending = append(pending, p)
	}
	rows.Close()

	n := 0
	for _, p := range pending {
		advanced, err := r.fulfilOne(ctx, p)
		if err != nil {
			// Log-and-continue at the caller; one bad payout must not stall the batch.
			return n, err
		}
		if advanced {
			n++
		}
	}
	return n, nil
}

// fulfilOne claims a single pending payout and drives it through RazorpayX.
// Returns advanced=true if this call moved the payout forward.
func (r *Repo) fulfilOne(ctx context.Context, p pendingPayout) (bool, error) {
	// Atomically claim: pending -> processing, bump attempts. If another worker
	// already took it, RowsAffected is 0 and we skip.
	ct, err := r.pool.Exec(ctx,
		`UPDATE listener_payouts SET status='processing', attempts=attempts+1, updated_at=now()
		  WHERE id=$1 AND status='pending'`, p.id)
	if err != nil {
		return false, err
	}
	if ct.RowsAffected() == 0 {
		return false, nil
	}
	attempt := p.attempts + 1

	if p.upi == "" {
		return true, r.failPayout(ctx, p.id, p.listenerID, p.amount, "no upi on payout")
	}

	// Load the cached RazorpayX ids + the listener's alias (contact display name).
	var contactID, fundAccountID, name string
	err = r.pool.QueryRow(ctx,
		`SELECT COALESCE(pm.razorpay_contact_id,''), COALESCE(pm.razorpay_fund_account_id,''), COALESCE(pr.alias,'')
		   FROM accounts a
		   LEFT JOIN listener_payout_methods pm ON pm.account_id = a.id
		   LEFT JOIN profiles pr ON pr.account_id = a.id
		  WHERE a.id=$1`, p.listenerID).Scan(&contactID, &fundAccountID, &name)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return true, r.retryOrFail(ctx, p.id, p.listenerID, p.amount, attempt, "load payout method: "+err.Error())
	}

	newContact, newFA, err := r.payoutGW.EnsureFundAccount(ctx, p.listenerID.String(), name, p.upi, contactID, fundAccountID)
	// Persist any newly created ids even on partial success (e.g. contact created
	// but fund account failed) so we don't recreate them next attempt.
	if newContact != contactID || newFA != fundAccountID {
		_, _ = r.pool.Exec(ctx,
			`UPDATE listener_payout_methods
			    SET razorpay_contact_id=NULLIF($2,''), razorpay_fund_account_id=NULLIF($3,''), updated_at=now()
			  WHERE account_id=$1`, p.listenerID, newContact, newFA)
	}
	if err != nil {
		return true, r.retryOrFail(ctx, p.id, p.listenerID, p.amount, attempt, "fund account: "+err.Error())
	}

	// Idempotency key is stable per payout row, so a retry after a network timeout
	// reuses the same RazorpayX payout instead of creating a second one.
	payoutID, status, err := r.payoutGW.CreatePayout(ctx,
		"payout_"+p.id.String(), newFA, p.amount, p.id.String(), "HearMeOut earnings")
	if err != nil {
		return true, r.retryOrFail(ctx, p.id, p.listenerID, p.amount, attempt, "create payout: "+err.Error())
	}
	if payoutID != "" {
		_, _ = r.pool.Exec(ctx,
			`UPDATE listener_payouts SET razorpay_payout_id=$2, updated_at=now() WHERE id=$1`, p.id, payoutID)
	}

	switch status {
	case "processed":
		return true, r.markPaid(ctx, p.id)
	case "reversed", "failed", "rejected", "cancelled":
		return true, r.failPayout(ctx, p.id, p.listenerID, p.amount, "payout "+status)
	default:
		// queued | pending | processing — the payout is in flight; the webhook
		// (FinalizePayout) settles it to paid or failed. Leave it 'processing'.
		return true, nil
	}
}

// retryOrFail returns a payout to the pending queue for another attempt, unless
// the attempt cap is reached, in which case it fails (and refunds).
func (r *Repo) retryOrFail(ctx context.Context, id, listenerID uuid.UUID, amount int64, attempt int, reason string) error {
	if attempt >= maxPayoutAttempts {
		return r.failPayout(ctx, id, listenerID, amount, reason)
	}
	_, err := r.pool.Exec(ctx,
		`UPDATE listener_payouts SET status='pending', failure_reason=$2, updated_at=now() WHERE id=$1`,
		id, reason)
	return err
}

// markPaid settles a payout as successfully paid.
func (r *Repo) markPaid(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE listener_payouts SET status='paid', processed_at=now(), updated_at=now()
		  WHERE id=$1 AND status <> 'paid'`, id)
	return err
}

// failPayout marks a payout failed AND refunds the debited earnings back to the
// listener's wallet (Withdraw already debited them). The refund is a 'payout'
// credit keyed by the payout id, so it is idempotent and also restores the
// withdrawable-earnings figure (which nets settle_in against payout debits).
func (r *Repo) failPayout(ctx context.Context, id, listenerID uuid.UUID, amount int64, reason string) error {
	if amount > 0 {
		if _, err := r.move(ctx, listenerID, kindPayout, amount, "payout_refund", id.String(), "payout_refund:"+id.String(), false); err != nil {
			return err
		}
	}
	_, err := r.pool.Exec(ctx,
		`UPDATE listener_payouts SET status='failed', failure_reason=$2, processed_at=now(), updated_at=now()
		  WHERE id=$1 AND status <> 'failed'`, id, reason)
	return err
}

// FinalizePayout applies a RazorpayX payout webhook result idempotently. It maps
// the payout id back to its row and settles it: 'processed' -> paid, a terminal
// failure -> failed + refund. Unknown ids and already-terminal rows are no-ops
// so webhook redelivery is safe.
func (r *Repo) FinalizePayout(ctx context.Context, payoutID, status string) error {
	if payoutID == "" {
		return nil
	}
	var id, listenerID uuid.UUID
	var amount int64
	var cur string
	err := r.pool.QueryRow(ctx,
		`SELECT id, listener_id, amount_paise, status FROM listener_payouts WHERE razorpay_payout_id=$1`,
		payoutID).Scan(&id, &listenerID, &amount, &cur)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // unknown payout — ignore
	}
	if err != nil {
		return err
	}
	if cur == "paid" || cur == "failed" {
		return nil // already terminal — idempotent
	}
	switch status {
	case "processed":
		return r.markPaid(ctx, id)
	case "reversed", "failed", "rejected", "cancelled":
		return r.failPayout(ctx, id, listenerID, amount, "payout "+status)
	default:
		return nil // non-terminal update — nothing to settle yet
	}
}
