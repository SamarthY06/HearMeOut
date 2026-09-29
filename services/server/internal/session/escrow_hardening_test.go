package session

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tests for the money-safety fixes from the backend hardening audit: every
// teardown resolves the seeker's fee exactly once, and nothing can strand it.

func totalSessions(t *testing.T, pool *pgxpool.Pool, listener uuid.UUID) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT total_sessions FROM listeners WHERE account_id=$1`, listener).Scan(&n); err != nil {
		t.Fatalf("total_sessions: %v", err)
	}
	return n
}

func escrowState(t *testing.T, pool *pgxpool.Pool, refType, refID string) string {
	t.Helper()
	var st string
	err := pool.QueryRow(context.Background(),
		`SELECT state FROM escrows WHERE ref_type=$1 AND ref_id=$2`, refType, refID).Scan(&st)
	if err != nil {
		return "none"
	}
	return st
}

// ageEscrows pushes every held fee past the reconciler's grace window.
func ageEscrows(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE escrows SET created_at = now() - interval '30 minutes' WHERE state='held'`); err != nil {
		t.Fatalf("age escrows: %v", err)
	}
}

// fundedCallRequest tops up a fresh seeker, puts a fresh listener online (and
// takes the previous round's listener out so the wave only offers this one), and
// starts a CALL search, which holds the fee under the request.
func fundedCallRequest(t *testing.T, svc *Service, w *wallet.Repo, pool *pgxpool.Pool, tag string) (seeker, listener uuid.UUID, requestID string) {
	t.Helper()
	ctx := context.Background()
	seeker = makeAccount(t, pool, "seeker", "Seek "+tag)
	listener = makeAccount(t, pool, "listener", "List "+tag)
	if _, err := w.Topup(ctx, seeker, 5000, "pay_"+tag); err != nil {
		t.Fatalf("topup: %v", err)
	}
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}
	rr, err := svc.Request(ctx, seeker, "call", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	return seeker, listener, rr.RequestID
}

// Audit #6: a seeker's Cancel racing a listener's Accept must yield exactly one
// outcome. Either the call runs funded (fee held under the session, cancel told
// "already matched") or the search is cancelled and refunded (accept told the
// offer is gone). Never both: that was a refunded seeker on a paid call.
func TestEscrow_CancelAcceptRaceExactlyOneOutcome(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()

	for round := 0; round < 12; round++ {
		seeker, listener, reqID := fundedCallRequest(t, svc, w, pool, fmt.Sprintf("race%d", round))

		var wg sync.WaitGroup
		var acceptErr, cancelErr error
		var res Result
		wg.Add(2)
		go func() { defer wg.Done(); res, acceptErr = svc.Accept(ctx, listener, reqID) }()
		go func() { defer wg.Done(); cancelErr = svc.Cancel(ctx, seeker, reqID) }()
		wg.Wait()

		seekerBal, _ := w.Balance(ctx, seeker)
		switch {
		case acceptErr == nil:
			if !errors.Is(cancelErr, ErrAlreadyMatched) {
				t.Fatalf("round %d: accept won but cancel err=%v, want ErrAlreadyMatched", round, cancelErr)
			}
			if seekerBal != 0 {
				t.Fatalf("round %d: accept won but seeker refunded (bal=%d): free paid call", round, seekerBal)
			}
			if st := escrowState(t, pool, "session", res.Session.ID.String()); st != "held" {
				t.Fatalf("round %d: accept won but session fee state=%s, want held", round, st)
			}
			// Tidy: end it (unengaged) so the listener frees up.
			_, _ = svc.End(ctx, seeker, res.Session.ID)
		case cancelErr == nil:
			if !errors.Is(acceptErr, ErrOfferGone) {
				t.Fatalf("round %d: cancel won but accept err=%v, want ErrOfferGone", round, acceptErr)
			}
			if seekerBal != 5000 {
				t.Fatalf("round %d: cancel won but seeker bal=%d, want 5000 refunded", round, seekerBal)
			}
		default:
			t.Fatalf("round %d: neither won: accept=%v cancel=%v", round, acceptErr, cancelErr)
		}
		_ = svc.SetAvailability(ctx, listener, false)
	}
}

// Audit #4: if the request's hold is already gone when Accept tries to move it
// onto the session, the accept must abort (no unfunded paid call) and leave no
// phantom session behind, and the request must stay acceptable.
func TestEscrow_AcceptAbortsWhenHoldGone(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker, listener, reqID := fundedCallRequest(t, svc, w, pool, "gone")

	// Something released the hold behind the service's back.
	if err := w.Release(ctx, "request", reqID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := svc.Accept(ctx, listener, reqID); !errors.Is(err, ErrOfferGone) {
		t.Fatalf("accept err = %v, want ErrOfferGone (must not run unfunded)", err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE seeker_id=$1`, seeker).Scan(&n)
	if n != 0 {
		t.Fatalf("sessions after aborted accept = %d, want 0 (no phantom thread)", n)
	}
	// The single-winner claim was released, so the request is not wedged.
	won, err := svc.reqs.claimForMatch(ctx, reqID)
	if err != nil || !won {
		t.Fatalf("claim after abort: won=%v err=%v, want the claim free again", won, err)
	}
}

// Audit #16: ending one session concurrently from both sides settles the fee and
// counts the session exactly once.
func TestEscrow_ConcurrentEndSettlesAndCountsOnce(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker, listener, reqID := fundedCallRequest(t, svc, w, pool, "end")
	res, err := svc.Accept(ctx, listener, reqID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	before := totalSessions(t, pool, listener)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			who := seeker
			if i%2 == 1 {
				who = listener
			}
			_, _ = svc.End(ctx, who, res.Session.ID)
		}(i)
	}
	wg.Wait()

	if bal, _ := w.Balance(ctx, listener); bal != 5000 {
		t.Fatalf("listener bal = %d, want 5000 (settled exactly once)", bal)
	}
	if got := totalSessions(t, pool, listener) - before; got != 1 {
		t.Fatalf("total_sessions delta = %d, want 1", got)
	}
}

// Both parties hanging up an escalated call at once settle it exactly once.
func TestEscrow_ConcurrentEndCallSettlesOnce(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek EC")
	listener := makeAccount(t, pool, "listener", "List EC")
	if _, err := w.Topup(ctx, seeker, 5000, "pay_ec"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}
	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := svc.StartCall(ctx, listener, res.Session.ID); err != nil {
		t.Fatalf("start call: %v", err)
	}
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	before := totalSessions(t, pool, listener)

	var wg sync.WaitGroup
	for _, who := range []uuid.UUID{seeker, listener, seeker, listener} {
		wg.Add(1)
		go func(who uuid.UUID) { defer wg.Done(); _, _ = svc.EndCall(ctx, who, res.Session.ID) }(who)
	}
	wg.Wait()

	if bal, _ := w.Balance(ctx, listener); bal != 5000 {
		t.Fatalf("listener bal = %d, want 5000", bal)
	}
	if got := totalSessions(t, pool, listener) - before; got != 1 {
		t.Fatalf("total_sessions delta = %d, want 1", got)
	}
}

// A chat that escalated to a call holds its fee under a ("call", ...) ref. If
// the listener then ghosts, that fee must be refunded (the old ghost path only
// released the ("session", id) ref and stranded it).
func TestEscrow_GhostRefundsEscalatedCall(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	seeker := makeAccount(t, pool, "seeker", "Seek GH")
	listener := makeAccount(t, pool, "listener", "List GH")
	if _, err := w.Topup(ctx, seeker, 5000, "pay_gh"); err != nil {
		t.Fatalf("topup: %v", err)
	}
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}
	rr, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	res, err := svc.Accept(ctx, listener, rr.RequestID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := svc.StartCall(ctx, listener, res.Session.ID); err != nil {
		t.Fatalf("start call: %v", err)
	}
	if bal, _ := w.Balance(ctx, seeker); bal != 0 {
		t.Fatalf("precondition: fee held, seeker bal = %d", bal)
	}
	sess, _ := svc.repo.Get(ctx, res.Session.ID)
	svc.ghostSession(ctx, sess)
	if bal, _ := w.Balance(ctx, seeker); bal != 5000 {
		t.Fatalf("seeker bal after ghost = %d, want 5000 refunded", bal)
	}
}

// Audit #3: the reconciler resolves fees stranded by a failed or skipped
// teardown with the same engaged rule the teardown uses, never touches a live
// call, refunds orphaned request holds, and is idempotent.
func TestReconcileEscrows_ResolvesStrandedHolds(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()

	// (a) Engaged call ended but its settle never ran.
	seekA, listA, reqA := fundedCallRequest(t, svc, w, pool, "recA")
	resA, err := svc.Accept(ctx, listA, reqA)
	if err != nil {
		t.Fatalf("accept A: %v", err)
	}
	svc.MarkEngaged(ctx, resA.Session.ID, listA)
	if _, _, err := svc.repo.End(ctx, resA.Session.ID); err != nil { // bypasses the fee move
		t.Fatalf("end A: %v", err)
	}
	svc.reqs.clearActiveCall(ctx, resA.Session.ID.String())
	_ = svc.SetAvailability(ctx, listA, false)

	// (b) Unengaged call ended but its refund never ran.
	seekB, listB, reqB := fundedCallRequest(t, svc, w, pool, "recB")
	resB, err := svc.Accept(ctx, listB, reqB)
	if err != nil {
		t.Fatalf("accept B: %v", err)
	}
	if _, _, err := svc.repo.End(ctx, resB.Session.ID); err != nil {
		t.Fatalf("end B: %v", err)
	}
	svc.reqs.clearActiveCall(ctx, resB.Session.ID.String())
	_ = svc.SetAvailability(ctx, listB, false)

	// (c) A live call: still running, must not be touched.
	_, listC, reqC := fundedCallRequest(t, svc, w, pool, "recC")
	resC, err := svc.Accept(ctx, listC, reqC)
	if err != nil {
		t.Fatalf("accept C: %v", err)
	}

	// (d) An orphaned request hold (its search is long gone).
	seekD := makeAccount(t, pool, "seeker", "Seek recD")
	if _, err := w.Topup(ctx, seekD, 5000, "pay_recD"); err != nil {
		t.Fatalf("topup D: %v", err)
	}
	if err := w.Hold(ctx, seekD, 5000, "request", "orphan-"+uuid.NewString()); err != nil {
		t.Fatalf("hold D: %v", err)
	}

	// Inside the grace window nothing is resolved.
	if n, err := svc.ReconcileEscrows(ctx); err != nil || n != 0 {
		t.Fatalf("fresh reconcile = %d err=%v, want 0", n, err)
	}
	ageEscrows(t, pool)
	n, err := svc.ReconcileEscrows(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if n != 3 {
		t.Fatalf("reconciled = %d, want 3 (a, b, d; not the live call c)", n)
	}
	if bal, _ := w.Balance(ctx, listA); bal != 5000 {
		t.Fatalf("(a) engaged listener bal = %d, want 5000 settled", bal)
	}
	if bal, _ := w.Balance(ctx, seekA); bal != 0 {
		t.Fatalf("(a) seeker bal = %d, want 0", bal)
	}
	if bal, _ := w.Balance(ctx, seekB); bal != 5000 {
		t.Fatalf("(b) unengaged seeker bal = %d, want 5000 refunded", bal)
	}
	if st := escrowState(t, pool, "session", resC.Session.ID.String()); st != "held" {
		t.Fatalf("(c) live call fee state = %s, want held (untouched)", st)
	}
	if bal, _ := w.Balance(ctx, seekD); bal != 5000 {
		t.Fatalf("(d) orphan seeker bal = %d, want 5000 refunded", bal)
	}
	if n, _ := svc.ReconcileEscrows(ctx); n != 0 {
		t.Fatalf("second reconcile = %d, want 0 (idempotent)", n)
	}
}
