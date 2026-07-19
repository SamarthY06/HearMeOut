package session

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/hearmeout/hearmeout/services/server/internal/profile"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
	"github.com/jackc/pgx/v5/pgxpool"
)

// These exercise the escrow wiring through the real matching flow. Skipped
// unless HMO_TEST_DATABASE_URL + HMO_TEST_REDIS_ADDR are set AND the 0011_wallet
// migration is applied.
//
// Money model under test:
//   - CHAT is free: it is balance-gated at the Rs 50 fee (a seeker must be able to
//     afford a call) but nothing is ever held/settled for a chat.
//   - CALL is Rs 50 flat: held at request, settled to the listener on end, released
//     on ghost / no-listener / cancel.
//   - A chat escalated to a call holds the Rs 50 at escalation (StartCall).

func escrowSvc(t *testing.T) (*Service, *wallet.Repo, *pgxpool.Pool) {
	t.Helper()
	pool, rdb := testDeps(t)
	w := wallet.NewRepo(pool)
	svc := NewService(NewRepo(pool), NewMatcher(rdb), profile.NewRepo(pool), nil)
	svc.SetEscrow(w, 5000) // ₹50
	return svc, w, pool
}

// (c) A CALL holds Rs 50 at request and settles it to the listener on end.
func TestEscrow_CallHoldThenSettle(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 1")
	listener := makeAccount(t, pool, "listener", "List Ener 1")
	if _, err := w.Topup(ctx, seeker, 5000, "pay_seek"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}

	rr, err := svc.Request(ctx, seeker, "call", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance after hold = %d, want 0", bal)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	// The listener shows up (engages) — required for settlement.
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	if _, err := svc.End(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 5000 {
		t.Errorf("listener balance after settle = %d, want 5000", bal)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance should remain 0, got %d", bal)
	}
}

// A report during a live paid CALL routes through TerminateForSafety. The held
// fee must NOT be stranded until its Redis TTL: it settles to the listener when
// they engaged (showed up), exactly like a normal call end, and the activeCall
// key is cleared so a later EndCall is a clean no-op.
func TestEscrow_TerminateForSafetySettlesEngaged(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er Term")
	listener := makeAccount(t, pool, "listener", "List Ener Term")
	if _, err := w.Topup(ctx, seeker, 5000, "pay_term"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "call", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	// Seeker reports mid-call -> TerminateForSafety.
	if err := svc.TerminateForSafety(ctx, res.Session.ID, listener, "reported", []string{"abuse"}); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 5000 {
		t.Errorf("listener balance after terminate-settle = %d, want 5000 (fee not stranded)", bal)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance should remain 0, got %d", bal)
	}
	if _, ok := svc.reqs.getActiveCall(ctx, res.Session.ID.String()); ok {
		t.Error("activeCall key should be cleared after terminate")
	}
}

// If the listener never engaged (no-show) when the session is terminated by a
// report, the held fee is REFUNDED to the seeker and never paid to the listener.
func TestEscrow_TerminateForSafetyRefundsUnengaged(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er TermR")
	listener := makeAccount(t, pool, "listener", "List Ener TermR")
	if _, err := w.Topup(ctx, seeker, 5000, "pay_termr"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "call", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	// No MarkEngaged: the listener never showed up.
	if err := svc.TerminateForSafety(ctx, res.Session.ID, listener, "reported", []string{"abuse"}); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after terminate-refund = %d, want 5000 (fee returned)", bal)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 0 {
		t.Errorf("listener must not be paid on terminate without engagement, got %d", bal)
	}
}

// (a) CHAT is free: with >= Rs 50 balance the request succeeds and holds/settles
// NOTHING — the seeker's balance is unchanged after the session ends, and the
// listener earns nothing from a chat.
func TestEscrow_ChatIsFree(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er Chat")
	listener := makeAccount(t, pool, "listener", "List Ener Chat")
	if _, err := w.Topup(ctx, seeker, 5000, "pay_chat"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}

	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	// Nothing held: chat is free.
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after chat request = %d, want 5000 (nothing held)", bal)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	if _, err := svc.End(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after chat ended = %d, want 5000 (nothing charged)", bal)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 0 {
		t.Errorf("listener balance after chat = %d, want 0 (chat pays nothing)", bal)
	}
}

// A chat escalated to a call via StartCall holds the Rs 50 at escalation and
// settles it to the listener on end.
func TestEscrow_ChatEscalatedToCallSettles(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er Esc")
	listener := makeAccount(t, pool, "listener", "List Ener Esc")
	_, _ = w.Topup(ctx, seeker, 5000, "pay_esc")
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	// Free chat so far.
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Fatalf("seeker balance during chat = %d, want 5000", bal)
	}
	// The listener grants the seeker standing call permission (the "call anytime"
	// toggle); a seeker may only start a call once granted.
	if _, err := svc.GrantCall(ctx, listener, res.Session.ID, true); err != nil {
		t.Fatalf("grant: %v", err)
	}
	// Escalate to a call: the Rs 50 is held now.
	if err := svc.StartCall(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("startcall: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Errorf("seeker balance after escalation hold = %d, want 0", bal)
	}
	if _, err := svc.End(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 5000 {
		t.Errorf("listener balance after escalated-call settle = %d, want 5000", bal)
	}
}

// A double-tap (or any concurrent StartCall) on the same thread must hold the
// fee exactly ONCE: without the per-session claim, each racing call held its own
// escrow ref and setActiveCall kept only the last, stranding the earlier hold
// forever. Guards the money fix for that race.
func TestEscrow_ConcurrentStartCallHoldsOnce(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er Race")
	listener := makeAccount(t, pool, "listener", "List Ener Race")
	_, _ = w.Topup(ctx, seeker, 10000, "pay_race") // ₹100: enough for TWO holds if the race leaked
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	if _, err := svc.GrantCall(ctx, listener, res.Session.ID, true); err != nil {
		t.Fatalf("grant: %v", err)
	}

	// Fire several StartCalls at once; exactly one should escalate + hold.
	const n = 6
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			_ = svc.StartCall(ctx, seeker, res.Session.ID)
		}()
	}
	wg.Wait()

	// Exactly one Rs 50 hold: balance is 10000 - 5000, not 10000 - 2*5000.
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Fatalf("seeker balance after concurrent StartCall = %d, want 5000 (one hold)", bal)
	}
	// End settles that single hold to the listener and nothing is stranded: the
	// seeker keeps the untouched ₹50, the listener gets exactly one ₹50.
	if _, err := svc.End(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after settle = %d, want 5000", bal)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 5000 {
		t.Errorf("listener balance after settle = %d, want 5000 (exactly one fee)", bal)
	}
}

// If the seeker's balance drops below the fee before escalation, StartCall is
// gated and returns insufficient_balance (the chat stays free, no hold).
func TestEscrow_ChatEscalationInsufficient(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er EscLow")
	listener := makeAccount(t, pool, "listener", "List Ener EscLow")
	_, _ = w.Topup(ctx, seeker, 5000, "pay_esclow")
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	// Granted, so the call gate passes and StartCall reaches the balance check.
	if _, err := svc.GrantCall(ctx, listener, res.Session.ID, true); err != nil {
		t.Fatalf("grant: %v", err)
	}
	// Drain the wallet below the fee (e.g. spent on AI meanwhile).
	if _, err := w.Charge(ctx, seeker, 200, "test", "drain", "drain:esc"); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if err := svc.StartCall(ctx, seeker, res.Session.ID); !errors.Is(err, ErrInsufficientBalance) {
		t.Fatalf("startcall = %v, want ErrInsufficientBalance", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 4800 {
		t.Errorf("seeker balance after gated escalation = %d, want 4800 (no hold)", bal)
	}
}

// A listener who accepts but never engages (ghost) on a CALL must NOT be paid:
// the fee is released to the seeker and the listener takes a ghost mark.
func TestEscrow_GhostReleasesAndPenalizes(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 5")
	listener := makeAccount(t, pool, "listener", "List Ener 5")
	_, _ = w.Topup(ctx, seeker, 5000, "pay_ghost")
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "call", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	// No engagement — end straight away (the listener ghosted).
	if _, err := svc.End(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if bal, _ := w.Balance(ctx, listener); bal != 0 {
		t.Errorf("ghost listener balance = %d, want 0 (not paid)", bal)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after ghost = %d, want 5000 (refunded)", bal)
	}
	var ghosts, sessions int
	_ = pool.QueryRow(ctx, `SELECT ghost_count, total_sessions FROM listeners WHERE account_id=$1`, listener).
		Scan(&ghosts, &sessions)
	if ghosts != 1 {
		t.Errorf("ghost_count = %d, want 1", ghosts)
	}
	if sessions != 0 {
		t.Errorf("total_sessions = %d, want 0 (a ghost is not a completed session)", sessions)
	}
}

func TestEscrow_NoListenerReleases(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 2")
	_, _ = w.Topup(ctx, seeker, 5000, "pay2")

	if _, err := svc.Request(ctx, seeker, "call", "", nil, nil, nil); err != ErrNoListeners {
		t.Fatalf("request = %v, want ErrNoListeners", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after no-listener = %d, want 5000 (released)", bal)
	}
}

// (b) A CHAT request still requires >= Rs 50 balance: below the fee it returns
// insufficient_balance even though the chat itself would be free.
func TestEscrow_ChatInsufficient(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 3")
	listener := makeAccount(t, pool, "listener", "List Ener 3")
	_, _ = w.Topup(ctx, seeker, 3000, "pay3") // ₹30 < ₹50 floor
	_ = svc.SetAvailability(ctx, listener, true)

	// Request returns the enriched *InsufficientBalanceError (carries the amounts
	// for the client's top-up flow); it unwraps to ErrInsufficientBalance, so
	// match on errors.Is rather than identity.
	if _, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil); !errors.Is(err, ErrInsufficientBalance) {
		t.Fatalf("chat request = %v, want ErrInsufficientBalance", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 3000 {
		t.Errorf("seeker balance after gated chat = %d, want 3000 (unchanged)", bal)
	}
}

func TestEscrow_CancelReleases(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek Er 4")
	listener := makeAccount(t, pool, "listener", "List Ener 4")
	_, _ = w.Topup(ctx, seeker, 5000, "pay4")
	_ = svc.SetAvailability(ctx, listener, true)

	rr, err := svc.Request(ctx, seeker, "call", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Fatalf("seeker balance after hold = %d, want 0", bal)
	}
	if err := svc.Cancel(ctx, seeker, rr.RequestID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Errorf("seeker balance after cancel = %d, want 5000 (released)", bal)
	}
}
