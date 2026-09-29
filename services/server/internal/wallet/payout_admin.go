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

// EarningOwed is a listener's unpaid, un-requested earnings for the admin
// "earnings owed" view. UPIID is "" when they haven't set one (can't be paid
// yet). WithdrawablePaise already nets settle_in earnings against prior payouts
// and never exceeds the wallet balance, so it excludes anything already moved
// into a pending payout.
type EarningOwed struct {
	ListenerID        string `json:"listener_id"`
	Alias             string `json:"alias"`
	UPIID             string `json:"upi_id"`
	WithdrawablePaise int64  `json:"withdrawable_paise"`
}

// earningsOwedSQL lists listeners with positive withdrawable earnings. Shared by
// the admin view and the bulk-queue action.
const earningsOwedSQL = `
	SELECT a.id, COALESCE(pr.alias,''), COALESCE(pm.upi_id,''),
	       GREATEST(0, LEAST(
	         COALESCE(w.balance_paise,0),
	         COALESCE(earn.total,0) - COALESCE(pay.total,0)
	       )) AS withdrawable
	  FROM accounts a
	  JOIN wallets w ON w.account_id = a.id
	  LEFT JOIN profiles pr ON pr.account_id = a.id
	  LEFT JOIN listener_payout_methods pm ON pm.account_id = a.id
	  LEFT JOIN (SELECT account_id, SUM(amount_paise) total FROM wallet_ledger WHERE kind='settle_in' GROUP BY account_id) earn ON earn.account_id = a.id
	  LEFT JOIN (SELECT account_id, -SUM(amount_paise) total FROM wallet_ledger WHERE kind='payout' GROUP BY account_id) pay ON pay.account_id = a.id
	 WHERE COALESCE(earn.total,0) > 0
	   AND GREATEST(0, LEAST(COALESCE(w.balance_paise,0), COALESCE(earn.total,0) - COALESCE(pay.total,0))) > 0
	 ORDER BY withdrawable DESC`

// EarningsOwed lists listeners with unpaid, un-requested earnings (newest-owed
// first). Listeners without a UPI are included with UPIID="" so the operator can
// see they are owed money but can't be paid until they add one.
func (r *Repo) EarningsOwed(ctx context.Context, limit int) ([]EarningOwed, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	rows, err := r.pool.Query(ctx, earningsOwedSQL+` LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EarningOwed
	for rows.Next() {
		var e EarningOwed
		if err := rows.Scan(&e.ListenerID, &e.Alias, &e.UPIID, &e.WithdrawablePaise); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PayEarnings records that the operator paid a listener their current
// withdrawable earnings by hand (UPI/bank). Atomic: it debits the earnings via a
// 'payout' ledger entry and records a listener_payouts row already marked paid.
// reference is an optional UTR. Returns the amount paid. The wallet is locked for
// the computation so a concurrent listener Withdraw can't cause a double-pay
// (withdrawable already nets prior payouts, including pending ones).
func (r *Repo) PayEarnings(ctx context.Context, listenerID uuid.UUID, reference string) (int64, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	net, err := withdrawableTx(ctx, tx, listenerID)
	if err != nil {
		return 0, err
	}
	if net <= 0 {
		return 0, ErrNothingToPayout
	}

	var upi *string
	err = tx.QueryRow(ctx, `SELECT upi_id FROM listener_payout_methods WHERE account_id=$1`, listenerID).Scan(&upi)
	if errors.Is(err, pgx.ErrNoRows) || upi == nil || *upi == "" {
		return 0, ErrNoPayoutMethod
	}
	if err != nil {
		return 0, err
	}

	idem := "manual_payout:" + listenerID.String() + ":" + uuid.NewString()
	if _, err := moveTx(ctx, tx, listenerID, kindPayout, -net, "payout", idem, idem); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO listener_payouts (listener_id, amount_paise, status, upi_id, kind, razorpay_payout_id, processed_at)
		 VALUES ($1,$2,'paid',$3,'manual',NULLIF($4,''),now())`,
		listenerID, net, *upi, reference); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return net, nil
}

// withdrawableTx locks the account's wallet row (FOR UPDATE) and returns its
// withdrawable earnings computed under that lock: settle_in earnings net of all
// payout debits (pending ones included), capped at the actual balance. Every
// money-out path calls this first inside its transaction, so concurrent
// withdraw / admin-pay / refund on one account serialize on the row lock and
// can never pay the same earnings twice. No wallet row means nothing to pay.
func withdrawableTx(ctx context.Context, tx pgx.Tx, accountID uuid.UUID) (int64, error) {
	var bal, earned, paidOut int64
	err := tx.QueryRow(ctx, `SELECT balance_paise FROM wallets WHERE account_id=$1 FOR UPDATE`, accountID).Scan(&bal)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount_paise),0) FROM wallet_ledger WHERE account_id=$1 AND kind='settle_in'`,
		accountID).Scan(&earned); err != nil {
		return 0, err
	}
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(-SUM(amount_paise),0) FROM wallet_ledger WHERE account_id=$1 AND kind='payout'`,
		accountID).Scan(&paidOut); err != nil {
		return 0, err
	}
	net := earned - paidOut
	if net < 0 {
		net = 0
	}
	if net > bal {
		net = bal
	}
	return net, nil
}
