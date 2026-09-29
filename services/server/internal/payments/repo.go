package payments

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repo persists payment intents (the bridge between a Razorpay order and a
// wallet credit).
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a payments Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// CreateIntent records a created order awaiting payment confirmation.
func (r *Repo) CreateIntent(ctx context.Context, accountID uuid.UUID, amountPaise int64, orderID string) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO payment_intents (account_id, amount_paise, status, razorpay_order_id)
		 VALUES ($1,$2,'created',$3)`, accountID, amountPaise, orderID)
	return err
}

// Intent is a stored payment intent. PaymentID is the captured Razorpay payment
// recorded by MarkPaid ("" until then).
type Intent struct {
	AccountID uuid.UUID
	Amount    int64
	Status    string
	PaymentID string
}

// ByOrder returns the intent for a Razorpay order id (found=false if unknown).
func (r *Repo) ByOrder(ctx context.Context, orderID string) (Intent, bool, error) {
	var it Intent
	err := r.pool.QueryRow(ctx,
		`SELECT account_id, amount_paise, status, COALESCE(razorpay_payment_id,'')
		   FROM payment_intents WHERE razorpay_order_id=$1`, orderID).
		Scan(&it.AccountID, &it.Amount, &it.Status, &it.PaymentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Intent{}, false, nil
	}
	if err != nil {
		return Intent{}, false, err
	}
	return it, true, nil
}

// MarkPaid transitions an intent created -> paid exactly once. ok=false means a
// concurrent webhook already claimed it (so the caller must not credit again).
func (r *Repo) MarkPaid(ctx context.Context, orderID, paymentID string) (ok bool, err error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE payment_intents SET status='paid', razorpay_payment_id=$2, updated_at=now()
		 WHERE razorpay_order_id=$1 AND status='created'`, orderID, paymentID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// UncreditedPaid returns intents marked paid more than olderThan ago that have no
// matching wallet credit (no ledger row keyed topup:<payment_id>). That state
// means the webhook flipped the intent but the credit never landed (crash or DB
// fault between the two steps, and Razorpay's retries were exhausted). The
// reconciler re-drives the idempotent credit for each.
func (r *Repo) UncreditedPaid(ctx context.Context, olderThan time.Duration, limit int) ([]Intent, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT pi.account_id, pi.amount_paise, pi.status, pi.razorpay_payment_id
		   FROM payment_intents pi
		  WHERE pi.status = 'paid'
		    AND pi.razorpay_payment_id IS NOT NULL
		    AND pi.updated_at < now() - make_interval(secs => $1)
		    AND NOT EXISTS (
		          SELECT 1 FROM wallet_ledger wl
		           WHERE wl.idempotency_key = 'topup:' || pi.razorpay_payment_id)
		  ORDER BY pi.updated_at
		  LIMIT $2`, olderThan.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Intent
	for rows.Next() {
		var it Intent
		if err := rows.Scan(&it.AccountID, &it.Amount, &it.Status, &it.PaymentID); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
