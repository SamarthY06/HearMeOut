package wallet

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// earnerWithAlias creates a listener with a profile alias, `amount` withdrawable
// earnings, and a UPI, then withdraws — leaving exactly one pending payout.
func earnerWithAlias(t *testing.T, r *Repo, pool *pgxpool.Pool, alias string, amount int64) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	listener := acct(t, pool, "listener")
	if _, err := pool.Exec(ctx,
		`INSERT INTO profiles (account_id, alias) VALUES ($1,$2)`, listener, alias); err != nil {
		t.Fatalf("profile: %v", err)
	}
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

// TestPendingPayouts_Lists surfaces a queued cash-out with the operator-facing
// details (unmasked UPI, alias, amount).
func TestPendingPayouts_Lists(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()

	listener := earnerWithAlias(t, r, pool, "Meera", 20000)
	rows, err := r.PendingPayouts(ctx, 50)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("pending count = %d, want 1", len(rows))
	}
	p := rows[0]
	if p.ListenerID != listener.String() || p.ListenerAlias != "Meera" ||
		p.AmountPaise != 20000 || p.UPIID != "listener@okbank" {
		t.Fatalf("payout row = %+v, want listener=%s alias=Meera amount=20000 upi=listener@okbank", p, listener)
	}
}

// TestMarkPayoutPaid settles a pending payout and is idempotent (a second mark
// returns ErrPayoutNotPending and does not move money).
func TestMarkPayoutPaid(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()

	listener := earnerWithAlias(t, r, pool, "Ravi", 15000)
	rows, _ := r.PendingPayouts(ctx, 10)
	id := uuid.MustParse(rows[0].ID)

	if err := r.MarkPayoutPaid(ctx, id, "UTR123456"); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	// No pending left; wallet stays debited (money was sent out of band).
	if left, _ := r.PendingPayouts(ctx, 10); len(left) != 0 {
		t.Fatalf("pending after paid = %d, want 0", len(left))
	}
	if bal, _ := r.Balance(ctx, listener); bal != 0 {
		t.Fatalf("balance after paid = %d, want 0", bal)
	}
	// Reference stored + status terminal.
	var status, ref string
	_ = pool.QueryRow(ctx, `SELECT status, COALESCE(razorpay_payout_id,'') FROM listener_payouts WHERE id=$1`, id).Scan(&status, &ref)
	if status != "paid" || ref != "UTR123456" {
		t.Fatalf("row = (%s,%s), want (paid,UTR123456)", status, ref)
	}
	// Idempotent: a second mark is rejected.
	if err := r.MarkPayoutPaid(ctx, id, "again"); err != ErrPayoutNotPending {
		t.Fatalf("second mark = %v, want ErrPayoutNotPending", err)
	}
}

// TestRefundPayout returns the earnings to the wallet and is idempotent.
func TestRefundPayout(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()

	listener := earnerWithAlias(t, r, pool, "Sana", 18000)
	rows, _ := r.PendingPayouts(ctx, 10)
	id := uuid.MustParse(rows[0].ID)

	if err := r.RefundPayout(ctx, id, "wrong upi"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 18000 {
		t.Fatalf("balance after refund = %d, want 18000", bal)
	}
	// The refunded earnings are withdrawable again.
	if wd, _ := r.WithdrawableBalance(ctx, listener); wd != 18000 {
		t.Fatalf("withdrawable after refund = %d, want 18000", wd)
	}
	if left, _ := r.PendingPayouts(ctx, 10); len(left) != 0 {
		t.Fatalf("pending after refund = %d, want 0", len(left))
	}
	var status string
	_ = pool.QueryRow(ctx, `SELECT status FROM listener_payouts WHERE id=$1`, id).Scan(&status)
	if status != "failed" {
		t.Fatalf("status after refund = %s, want failed", status)
	}
	// Idempotent: a second refund is rejected (no double credit).
	if err := r.RefundPayout(ctx, id, "again"); err != ErrPayoutNotPending {
		t.Fatalf("second refund = %v, want ErrPayoutNotPending", err)
	}
	if bal, _ := r.Balance(ctx, listener); bal != 18000 {
		t.Fatalf("balance after second refund = %d, want 18000 (no double credit)", bal)
	}
}

// listenerWithEarnings creates a listener with `amount` withdrawable earnings and
// (optionally) a UPI, WITHOUT withdrawing — so it shows up in EarningsOwed.
func listenerWithEarnings(t *testing.T, r *Repo, pool *pgxpool.Pool, alias string, amount int64, upi string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	seeker := acct(t, pool, "seeker")
	listener := acct(t, pool, "listener")
	if _, err := pool.Exec(ctx, `INSERT INTO profiles (account_id, alias) VALUES ($1,$2)`, listener, alias); err != nil {
		t.Fatalf("profile: %v", err)
	}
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
	if upi != "" {
		if err := r.SetUPI(ctx, listener, upi); err != nil {
			t.Fatalf("setUPI: %v", err)
		}
	}
	return listener
}

func TestEarningsOwed_ListsUnrequested(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()

	l1 := listenerWithEarnings(t, r, pool, "Asha", 12000, "asha@okbank")
	_ = listenerWithEarnings(t, r, pool, "NoUpi", 8000, "") // owed but can't be paid

	rows, err := r.EarningsOwed(ctx, 50)
	if err != nil {
		t.Fatalf("earnings owed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("owed count = %d, want 2", len(rows))
	}
	// Sorted by amount desc: Asha (12000) first.
	if rows[0].ListenerID != l1.String() || rows[0].Alias != "Asha" || rows[0].WithdrawablePaise != 12000 || rows[0].UPIID != "asha@okbank" {
		t.Fatalf("row0 = %+v", rows[0])
	}
	if rows[1].UPIID != "" || rows[1].WithdrawablePaise != 8000 {
		t.Fatalf("row1 (no upi) = %+v, want empty upi + 8000", rows[1])
	}
}

func TestPayEarnings_DebitsAndRecords(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()

	l := listenerWithEarnings(t, r, pool, "Dev", 15000, "dev@okbank")
	amt, err := r.PayEarnings(ctx, l, "UTR-XYZ")
	if err != nil {
		t.Fatalf("pay earnings: %v", err)
	}
	if amt != 15000 {
		t.Fatalf("paid = %d, want 15000", amt)
	}
	// Earnings drained; wallet debited; a paid payout recorded with the reference.
	if wd, _ := r.WithdrawableBalance(ctx, l); wd != 0 {
		t.Fatalf("withdrawable after pay = %d, want 0", wd)
	}
	if bal, _ := r.Balance(ctx, l); bal != 0 {
		t.Fatalf("balance after pay = %d, want 0", bal)
	}
	if owed, _ := r.EarningsOwed(ctx, 10); len(owed) != 0 {
		t.Fatalf("owed after pay = %d, want 0", len(owed))
	}
	var status, ref string
	_ = pool.QueryRow(ctx, `SELECT status, COALESCE(razorpay_payout_id,'') FROM listener_payouts WHERE listener_id=$1`, l).Scan(&status, &ref)
	if status != "paid" || ref != "UTR-XYZ" {
		t.Fatalf("payout row = (%s,%s), want (paid,UTR-XYZ)", status, ref)
	}
	// Nothing left to pay.
	if _, err := r.PayEarnings(ctx, l, ""); err != ErrNothingToPayout {
		t.Fatalf("second pay = %v, want ErrNothingToPayout", err)
	}
}

func TestPayEarnings_NoUPI(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	l := listenerWithEarnings(t, r, pool, "NoPay", 12000, "")
	if _, err := r.PayEarnings(ctx, l, ""); err != ErrNoPayoutMethod {
		t.Fatalf("pay without upi = %v, want ErrNoPayoutMethod", err)
	}
}

// A listener-initiated Withdraw removes the amount from EarningsOwed (it's now a
// pending request, not un-requested earnings) — no double counting.
func TestEarningsOwed_ExcludesPending(t *testing.T) {
	pool := deps(t)
	r := NewRepo(pool)
	ctx := context.Background()
	l := listenerWithEarnings(t, r, pool, "Req", 20000, "req@okbank")
	if _, err := r.Withdraw(ctx, l, "instant"); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	owed, _ := r.EarningsOwed(ctx, 10)
	if len(owed) != 0 {
		t.Fatalf("owed after withdraw = %d, want 0 (now pending)", len(owed))
	}
}
