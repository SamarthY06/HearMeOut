package wallet

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Manual payouts: an operator settles listener cash-outs by hand (paying via UPI
// from their own app) and records the outcome here. Withdraw already debited the
// wallet into a pending listener_payouts row; the operator then either marks it
// paid (after sending the money) or refunds it (returns the earnings to the
// listener's wallet). No automated bank transfer is involved.

// ErrPayoutNotPending is returned when an operator acts on a payout that is no
// longer pending (already paid or refunded) — prevents double action.
var ErrPayoutNotPending = errors.New("wallet: payout is not pending")

// PendingPayout is one queued cash-out awaiting a manual UPI transfer. The UPI
// id is UNMASKED here: this is only ever returned to the trusted admin plane so
// the operator can actually pay it.
type PendingPayout struct {
	ID            string    `json:"id"`
	ListenerID    string    `json:"listener_id"`
	ListenerAlias string    `json:"listener_alias"`
	AmountPaise   int64     `json:"amount_paise"`
	UPIID         string    `json:"upi_id"`
	Kind          string    `json:"kind"` // instant | weekly
	CreatedAt     time.Time `json:"created_at"`
}

// PendingPayouts lists cash-outs awaiting a manual transfer, oldest first.
func (r *Repo) PendingPayouts(ctx context.Context, limit int) ([]PendingPayout, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := r.pool.Query(ctx,
		`SELECT p.id, p.listener_id, COALESCE(pr.alias,''), p.amount_paise,
		        COALESCE(p.upi_id,''), COALESCE(p.kind,'instant'), p.created_at
		   FROM listener_payouts p
		   LEFT JOIN profiles pr ON pr.account_id = p.listener_id
		  WHERE p.status='pending'
		  ORDER BY p.created_at
		  LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingPayout
	for rows.Next() {
		var p PendingPayout
		if err := rows.Scan(&p.ID, &p.ListenerID, &p.ListenerAlias, &p.AmountPaise,
			&p.UPIID, &p.Kind, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MarkPayoutPaid settles a pending payout as paid after the operator has sent the
// money manually. reference is an optional UTR/transaction id kept for the
// record. Idempotency-safe: acting on an already-settled payout returns
// ErrPayoutNotPending rather than changing anything.
func (r *Repo) MarkPayoutPaid(ctx context.Context, id uuid.UUID, reference string) error {
	ct, err := r.pool.Exec(ctx,
		`UPDATE listener_payouts
		    SET status='paid', razorpay_payout_id=NULLIF($2,''), processed_at=now(), updated_at=now()
		  WHERE id=$1 AND status='pending'`, id, reference)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrPayoutNotPending
	}
	return nil
}

// RefundPayout cancels a pending payout and returns the debited earnings to the
// listener's wallet (used when the operator cannot pay it — wrong UPI, listener
// left, etc.). Atomic: the wallet credit and the status change commit together.
// The refund is a 'payout' credit, which also restores the withdrawable-earnings
// figure (it nets settle_in against payout debits).
func (r *Repo) RefundPayout(ctx context.Context, id uuid.UUID, reason string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var listenerID uuid.UUID
	var amount int64
	var status string
	err = tx.QueryRow(ctx,
		`SELECT listener_id, amount_paise, status FROM listener_payouts WHERE id=$1 FOR UPDATE`,
		id).Scan(&listenerID, &amount, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPayoutNotPending
	}
	if err != nil {
		return err
	}
	if status != "pending" {
		return ErrPayoutNotPending
	}
	if amount > 0 {
		if _, err := moveTx(ctx, tx, listenerID, kindPayout, amount, "payout_refund", id.String(), "payout_refund:"+id.String()); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE listener_payouts
		    SET status='failed', failure_reason=$2, processed_at=now(), updated_at=now()
		  WHERE id=$1`, id, reason); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
