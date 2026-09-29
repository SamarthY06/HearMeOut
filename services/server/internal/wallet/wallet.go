// Package wallet is the server-authoritative money layer: an atomic, idempotent,
// append-only ledger with escrow (hold → settle/release). All balance math runs
// inside Postgres transactions with row locks; clients never compute balances.
package wallet

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Errors.
var (
	ErrInsufficient = errors.New("wallet: insufficient balance")
	ErrNoEscrow     = errors.New("wallet: escrow not found")
)

// Ledger kinds (mirror the ledger_kind enum).
const (
	kindTopup    = "topup"
	kindHold     = "escrow_hold"
	kindRelease  = "escrow_release"
	kindSettleIn = "settle_in"
	kindAdjust   = "adjust"
	kindAICharge = "ai_charge"
	kindPayout   = "payout"
)

const uniqueViolation = "23505"

// Repo is the wallet data layer.
type Repo struct{ pool *pgxpool.Pool }

// NewRepo builds a wallet Repo.
func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Balance returns an account's spendable balance in paise (0 if no wallet yet).
func (r *Repo) Balance(ctx context.Context, accountID uuid.UUID) (int64, error) {
	var bal int64
	err := r.pool.QueryRow(ctx, `SELECT balance_paise FROM wallets WHERE account_id=$1`, accountID).Scan(&bal)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("wallet: balance: %w", err)
	}
	return bal, nil
}

// WithdrawableBalance is the amount an account may cash out to a bank/UPI: money
// it actually EARNED (settle_in) net of prior payouts, capped at the real wallet
// balance. This deliberately excludes seeker top-ups — a seeker (or any non-earner)
// has zero settle_in and therefore cannot withdraw funds they merely deposited.
func (r *Repo) WithdrawableBalance(ctx context.Context, accountID uuid.UUID) (int64, error) {
	var earned, paidOut, bal int64
	err := r.pool.QueryRow(ctx, `
		SELECT
		  COALESCE((SELECT SUM(amount_paise) FROM wallet_ledger WHERE account_id=$1 AND kind='settle_in'), 0),
		  COALESCE((SELECT -SUM(amount_paise) FROM wallet_ledger WHERE account_id=$1 AND kind='payout'), 0),
		  COALESCE((SELECT balance_paise FROM wallets WHERE account_id=$1), 0)`,
		accountID).Scan(&earned, &paidOut, &bal)
	if err != nil {
		return 0, fmt.Errorf("wallet: withdrawable: %w", err)
	}
	net := earned - paidOut
	if net < 0 {
		net = 0
	}
	if net > bal { // never pay out more cash than actually exists
		net = bal
	}
	return net, nil
}

// move applies a signed amount to a wallet atomically and idempotently. A repeat
// with the same idempotencyKey is a no-op that returns the original result.
// requireFunds rejects the move if it would drive the balance negative.
func (r *Repo) move(ctx context.Context, accountID uuid.UUID, kind string, amount int64, refType, refID, idem string, requireFunds bool) (int64, error) {
	for attempt := 0; attempt < 2; attempt++ {
		tx, err := r.pool.Begin(ctx)
		if err != nil {
			return 0, err
		}
		// Idempotency: already applied?
		if idem != "" {
			var ba int64
			e := tx.QueryRow(ctx, `SELECT balance_after FROM wallet_ledger WHERE idempotency_key=$1`, idem).Scan(&ba)
			if e == nil {
				_ = tx.Rollback(ctx)
				return ba, nil
			}
			if !errors.Is(e, pgx.ErrNoRows) {
				_ = tx.Rollback(ctx)
				return 0, e
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO wallets(account_id) VALUES($1) ON CONFLICT DO NOTHING`, accountID); err != nil {
			_ = tx.Rollback(ctx)
			return 0, err
		}
		var bal int64
		if err = tx.QueryRow(ctx, `SELECT balance_paise FROM wallets WHERE account_id=$1 FOR UPDATE`, accountID).Scan(&bal); err != nil {
			_ = tx.Rollback(ctx)
			return 0, err
		}
		newBal := bal + amount
		if requireFunds && newBal < 0 {
			_ = tx.Rollback(ctx)
			return 0, ErrInsufficient
		}
		if _, err = tx.Exec(ctx, `UPDATE wallets SET balance_paise=$2, updated_at=now() WHERE account_id=$1`, accountID, newBal); err != nil {
			_ = tx.Rollback(ctx)
			return 0, err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO wallet_ledger(account_id, kind, amount_paise, balance_after, ref_type, ref_id, idempotency_key)
			 VALUES ($1,$2::ledger_kind,$3,$4,$5,$6,$7)`,
			accountID, kind, amount, newBal, nullable(refType), nullable(refID), nullable(idem))
		if err != nil {
			_ = tx.Rollback(ctx)
			// Concurrent identical move won the race — loop to read its result.
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && idem != "" {
				continue
			}
			return 0, err
		}
		if err = tx.Commit(ctx); err != nil {
			return 0, err
		}
		return newBal, nil
	}
	return 0, fmt.Errorf("wallet: move: idempotency race not resolved")
}

// moveTx applies a signed amount to a wallet within an EXISTING transaction,
// idempotently, so the money movement commits atomically with whatever state
// change the caller is making in the same tx (e.g. an escrow settle/release).
// The caller must already hold a serializing lock on the resource that gates the
// move (the escrow row via FOR UPDATE), which guarantees no concurrent identical
// move — so there's no unique-violation retry loop here, unlike move().
func moveTx(ctx context.Context, tx pgx.Tx, accountID uuid.UUID, kind string, amount int64, refType, refID, idem string) (int64, error) {
	if idem != "" {
		var ba int64
		e := tx.QueryRow(ctx, `SELECT balance_after FROM wallet_ledger WHERE idempotency_key=$1`, idem).Scan(&ba)
		if e == nil {
			return ba, nil // already applied
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return 0, e
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO wallets(account_id) VALUES($1) ON CONFLICT DO NOTHING`, accountID); err != nil {
		return 0, err
	}
	var bal int64
	if err := tx.QueryRow(ctx, `SELECT balance_paise FROM wallets WHERE account_id=$1 FOR UPDATE`, accountID).Scan(&bal); err != nil {
		return 0, err
	}
	newBal := bal + amount
	if _, err := tx.Exec(ctx, `UPDATE wallets SET balance_paise=$2, updated_at=now() WHERE account_id=$1`, accountID, newBal); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO wallet_ledger(account_id, kind, amount_paise, balance_after, ref_type, ref_id, idempotency_key)
		 VALUES ($1,$2::ledger_kind,$3,$4,$5,$6,$7)`,
		accountID, kind, amount, newBal, nullable(refType), nullable(refID), nullable(idem)); err != nil {
		return 0, err
	}
	return newBal, nil
}

// Charge debits the wallet (metered usage, e.g. per-minute AI). Idempotent on
// `idem` so a retried/duplicated tick never double-charges. Fails with
// ErrInsufficient if funds can't cover it. Returns the new balance.
func (r *Repo) Charge(ctx context.Context, accountID uuid.UUID, amount int64, refType, refID, idem string) (int64, error) {
	if amount <= 0 {
		return r.Balance(ctx, accountID)
	}
	return r.move(ctx, accountID, kindAICharge, -amount, refType, refID, idem, true)
}

// Topup credits a confirmed payment into the wallet (idempotent per payment).
func (r *Repo) Topup(ctx context.Context, accountID uuid.UUID, amount int64, paymentID string) (int64, error) {
	return r.move(ctx, accountID, kindTopup, amount, "payment_intent", paymentID, "topup:"+paymentID, false)
}

// Hold debits a seeker's fee into escrow for a session/request. Fails with
// ErrInsufficient if the balance can't cover it. Idempotent per ref.
func (r *Repo) Hold(ctx context.Context, seeker uuid.UUID, amount int64, refType, refID string) error {
	if _, err := r.move(ctx, seeker, kindHold, -amount, refType, refID, "hold:"+refType+":"+refID, true); err != nil {
		return err
	}
	_, err := r.pool.Exec(ctx,
		`INSERT INTO escrows(ref_type, ref_id, seeker_id, amount_paise, state)
		 VALUES ($1,$2,$3,$4,'held') ON CONFLICT (ref_type, ref_id) DO NOTHING`,
		refType, refID, seeker, amount)
	if err != nil {
		return fmt.Errorf("wallet: hold escrow: %w", err)
	}
	return nil
}

// Settle moves a held escrow to the listener (a real connection happened).
// Idempotent: settling an already-settled/released escrow is a no-op.
//
// State transition and ledger write happen in ONE transaction that first takes a
// `SELECT ... FOR UPDATE` row lock on the escrow. That lock makes Settle and
// Release mutually exclusive per escrow: whichever wins locks the row, sees
// state='held', flips it and pays out atomically; the loser blocks, then re-reads
// the now-final state and returns a no-op — closing the race where the listener
// got paid AND the seeker got refunded for the same escrow.
func (r *Repo) Settle(ctx context.Context, refType, refID string, listener uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var id, state string
	var amount int64
	err = tx.QueryRow(ctx,
		`SELECT id::text, amount_paise, state FROM escrows WHERE ref_type=$1 AND ref_id=$2 FOR UPDATE`,
		refType, refID).Scan(&id, &amount, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoEscrow
	}
	if err != nil {
		return err
	}
	if state != "held" {
		return nil // already settled/released — idempotent no-op
	}
	if _, err := tx.Exec(ctx,
		`UPDATE escrows SET state='settled', listener_id=$2, updated_at=now() WHERE id=$1`, id, listener); err != nil {
		return err
	}
	if _, err := moveTx(ctx, tx, listener, kindSettleIn, amount, refType, refID, "settle:"+id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Release returns a held escrow to the seeker's wallet (listener failed to
// deliver). Idempotent. Uses the same lock-then-transition-then-pay flow as
// Settle inside a single transaction, so the two can never both act on one escrow.
func (r *Repo) Release(ctx context.Context, refType, refID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var id, state string
	var amount int64
	var seeker uuid.UUID
	err = tx.QueryRow(ctx,
		`SELECT id::text, amount_paise, state, seeker_id FROM escrows WHERE ref_type=$1 AND ref_id=$2 FOR UPDATE`,
		refType, refID).Scan(&id, &amount, &state, &seeker)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoEscrow
	}
	if err != nil {
		return err
	}
	if state != "held" {
		return nil // already settled/released — idempotent no-op
	}
	if _, err := tx.Exec(ctx,
		`UPDATE escrows SET state='released', updated_at=now() WHERE id=$1`, id); err != nil {
		return err
	}
	if _, err := moveTx(ctx, tx, seeker, kindRelease, amount, refType, refID, "release:"+id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Rekey moves an escrow from one ref to another (e.g. request -> session on
// accept) so settlement can later find it by the session id.

// Earnings is a listener's money + reliability summary.
type Earnings struct {
	BalancePaise  int64   `json:"balance_paise"`         // available now
	LifetimePaise int64   `json:"lifetime_earned_paise"` // total ever settled in
	TotalSessions int     `json:"total_sessions"`
	GhostCount    int     `json:"ghost_count"`
	Rating        float64 `json:"rating"`
}

// ListenerEarnings aggregates a listener's available balance, lifetime settled
// earnings, and reliability stats in a single round trip.
func (r *Repo) ListenerEarnings(ctx context.Context, listenerID uuid.UUID) (Earnings, error) {
	var e Earnings
	err := r.pool.QueryRow(ctx, `
		SELECT
		  COALESCE((SELECT balance_paise FROM wallets WHERE account_id=$1), 0),
		  COALESCE((SELECT SUM(amount_paise) FROM wallet_ledger WHERE account_id=$1 AND kind='settle_in'), 0),
		  COALESCE((SELECT total_sessions FROM listeners WHERE account_id=$1), 0),
		  COALESCE((SELECT ghost_count FROM listeners WHERE account_id=$1), 0),
		  COALESCE((SELECT rating FROM listeners WHERE account_id=$1), 0)`,
		listenerID).Scan(&e.BalancePaise, &e.LifetimePaise, &e.TotalSessions, &e.GhostCount, &e.Rating)
	if err != nil {
		return Earnings{}, fmt.Errorf("wallet: earnings: %w", err)
	}
	return e, nil
}

func (r *Repo) Rekey(ctx context.Context, fromType, fromID, toType, toID string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE escrows SET ref_type=$3, ref_id=$4, updated_at=now()
		 WHERE ref_type=$1 AND ref_id=$2 AND state='held'`, fromType, fromID, toType, toID)
	if err != nil {
		return err
	}
	// Nothing moved means there is no held fee under the source ref (it was
	// released or never held). Callers funding a paid call must treat that as a
	// failure rather than proceed unfunded.
	if tag.RowsAffected() == 0 {
		return ErrNoEscrow
	}
	return nil
}

// HeldEscrow is a fee still held: neither settled to a listener nor refunded.
type HeldEscrow struct {
	RefType   string
	RefID     string
	SeekerID  uuid.UUID
	Amount    int64
	CreatedAt time.Time
}

// HeldEscrows lists fees held longer than olderThan, oldest first, for the
// session reconciler (backstop for teardowns whose money move failed).
func (r *Repo) HeldEscrows(ctx context.Context, olderThan time.Duration, limit int) ([]HeldEscrow, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT ref_type, ref_id, seeker_id, amount_paise, created_at
		   FROM escrows
		  WHERE state='held' AND created_at < now() - make_interval(secs => $1)
		  ORDER BY created_at
		  LIMIT $2`, olderThan.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HeldEscrow
	for rows.Next() {
		var e HeldEscrow
		if err := rows.Scan(&e.RefType, &e.RefID, &e.SeekerID, &e.Amount, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
