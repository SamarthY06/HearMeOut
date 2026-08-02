package session

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
)

// These cover the derived pool-membership model:
//   - a listener holds up to MaxConcurrentChats active CHAT threads and stays
//     matchable until full, then drops out of the pool; ending a chat re-adds them.
//   - a listener is on at most ONE call: a second concurrent call (from a
//     different seeker) is refused with ErrListenerOnCall BEFORE any escrow hold,
//     so it moves no money; ending the first call frees the slot.

// topupSeeker funds a seeker above the Rs 50 call floor so chat requests (which
// are balance-gated at the same fee) and calls pass.
func topupSeeker(t *testing.T, ctx context.Context, w *wallet.Repo, seeker uuid.UUID) {
	t.Helper()
	if _, err := w.Topup(ctx, seeker, 5000, "pay_"+seeker.String()); err != nil {
		t.Fatalf("topup: %v", err)
	}
}

// A listener stays in the pool after accepting a chat while under the cap, drops
// out once at the cap, and is re-added when a chat ends and frees a slot.
func TestPool_ChatCapKeepsListenerMatchableUntilFull(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	svc.SetMaxConcurrentChats(2)
	ctx := context.Background()
	listener := makeAccount(t, pool, "listener", "Cap Listener")
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}
	now := svc.now().Unix()

	if ok, _ := svc.matcher.IsAvailable(ctx, listener, now); !ok {
		t.Fatal("listener should be available right after going online (0 chats)")
	}

	// First chat: still under the cap of 2 -> stays matchable.
	s1 := makeAccount(t, pool, "seeker", "Cap S1")
	topupSeeker(t, ctx, w, s1)
	res1 := requestAndAccept(t, svc, ctx, s1, listener, "chat", nil)
	if ok, _ := svc.matcher.IsAvailable(ctx, listener, now); !ok {
		t.Fatal("listener should STILL be in the pool with 1 chat under a cap of 2")
	}

	// Second chat: now at the cap -> removed from the pool.
	s2 := makeAccount(t, pool, "seeker", "Cap S2")
	topupSeeker(t, ctx, w, s2)
	res2 := requestAndAccept(t, svc, ctx, s2, listener, "chat", nil)
	if ok, _ := svc.matcher.IsAvailable(ctx, listener, now); ok {
		t.Fatal("listener should be OUT of the pool at the concurrent-chat cap (2)")
	}
	_ = res2

	// End one chat: a slot frees -> the listener is re-added.
	if _, err := svc.End(ctx, s1, res1.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if ok, _ := svc.matcher.IsAvailable(ctx, listener, now); !ok {
		t.Fatal("listener should be re-added to the pool after a chat ends (1 < cap 2)")
	}
}

// A listener on a call cannot be pulled into a second call from a different
// session: StartCall returns ErrListenerOnCall and holds NO money for that
// seeker. Ending the first call frees the slot so the second call then succeeds.
func TestOneCallAtATime_SecondCallRejectedNoMoney(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	svc.SetMaxConcurrentChats(3)
	ctx := context.Background()
	listener := makeAccount(t, pool, "listener", "OneCall Listener")
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}

	// Two seekers each open a chat thread with the same listener and are granted
	// standing call permission.
	seekerA := makeAccount(t, pool, "seeker", "OneCall A")
	seekerB := makeAccount(t, pool, "seeker", "OneCall B")
	topupSeeker(t, ctx, w, seekerA)
	topupSeeker(t, ctx, w, seekerB)
	resA := requestAndAccept(t, svc, ctx, seekerA, listener, "chat", nil)
	resB := requestAndAccept(t, svc, ctx, seekerB, listener, "chat", nil)
	if _, err := svc.GrantCall(ctx, listener, resA.Session.ID, true); err != nil {
		t.Fatalf("grant A: %v", err)
	}
	if _, err := svc.GrantCall(ctx, listener, resB.Session.ID, true); err != nil {
		t.Fatalf("grant B: %v", err)
	}

	// Seeker A starts a call: the Rs 50 is held and the listener's call slot is
	// claimed.
	if err := svc.StartCall(ctx, seekerA, resA.Session.ID); err != nil {
		t.Fatalf("startcall A: %v", err)
	}
	if bal, _ := w.Balance(ctx, seekerA); bal != 0 {
		t.Errorf("seeker A balance after call hold = %d, want 0", bal)
	}

	// Seeker B tries to start a call on their own thread while the listener is on
	// A's call: rejected, and no money is held for B.
	if err := svc.StartCall(ctx, seekerB, resB.Session.ID); !errors.Is(err, ErrListenerOnCall) {
		t.Fatalf("startcall B = %v, want ErrListenerOnCall", err)
	}
	if bal, _ := w.Balance(ctx, seekerB); bal != 5000 {
		t.Errorf("seeker B balance after rejected call = %d, want 5000 (no hold)", bal)
	}

	// End A's call: the slot frees.
	if _, err := svc.EndCall(ctx, seekerA, resA.Session.ID); err != nil {
		t.Fatalf("endcall A: %v", err)
	}

	// Now B can start a call: the hold goes through.
	if err := svc.StartCall(ctx, seekerB, resB.Session.ID); err != nil {
		t.Fatalf("startcall B (after A ended) = %v, want success", err)
	}
	if bal, _ := w.Balance(ctx, seekerB); bal != 0 {
		t.Errorf("seeker B balance after successful call hold = %d, want 0", bal)
	}
}

// A CALL accept (a direct call request) marks the listener busy: they are out of
// the pool while on the call and back in once the call ends.
func TestOneCallAtATime_DirectCallAcceptMarksBusy(t *testing.T) {
	svc, w, pool := escrowSvc(t)
	ctx := context.Background()
	listener := makeAccount(t, pool, "listener", "Direct Listener")
	if err := svc.SetAvailability(ctx, listener, true); err != nil {
		t.Fatalf("availability: %v", err)
	}
	seeker := makeAccount(t, pool, "seeker", "Direct Seeker")
	topupSeeker(t, ctx, w, seeker)

	res := requestAndAccept(t, svc, ctx, seeker, listener, "call", nil)
	now := svc.now().Unix()
	if ok, _ := svc.matcher.IsAvailable(ctx, listener, now); ok {
		t.Fatal("listener should be OUT of the pool while on a direct call")
	}
	if !svc.reqs.listenerOnCall(ctx, listener.String()) {
		t.Fatal("listener_call lock should be held during a direct call")
	}

	// The listener engages, then the session ends: slot frees, back in the pool.
	svc.MarkEngaged(ctx, res.Session.ID, listener)
	if _, err := svc.End(ctx, seeker, res.Session.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if svc.reqs.listenerOnCall(ctx, listener.String()) {
		t.Fatal("listener_call lock should be released after the call session ends")
	}
	if ok, _ := svc.matcher.IsAvailable(ctx, listener, now); !ok {
		t.Fatal("listener should be back in the pool after the call ends")
	}
}
