package aicompanion

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
)

// fakeWallet is an in-memory metered wallet with idempotent Charge.
type fakeWallet struct {
	bal     int64
	applied map[string]int64 // idem -> balance_after
}

func newWallet(bal int64) *fakeWallet { return &fakeWallet{bal: bal, applied: map[string]int64{}} }

func (f *fakeWallet) Balance(_ context.Context, _ uuid.UUID) (int64, error) { return f.bal, nil }

func (f *fakeWallet) Charge(_ context.Context, _ uuid.UUID, amount int64, _, _, idem string) (int64, error) {
	if ba, ok := f.applied[idem]; ok {
		return ba, nil // idempotent replay
	}
	if f.bal-amount < 0 {
		return 0, wallet.ErrInsufficient
	}
	f.bal -= amount
	f.applied[idem] = f.bal
	return f.bal, nil
}

// fakeSessions records created/ended AI sessions and maps conversations to owners.
type fakeSessions struct {
	created uuid.UUID
	convID  uuid.UUID
	owner   uuid.UUID
	ended   bool
	paused  bool
	// convOwners lets a test seed an existing conversation -> owner for resume.
	convOwners map[uuid.UUID]uuid.UUID
}

func (f *fakeSessions) CreateAISession(_ context.Context, seeker, conversationID uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	f.created = uuid.New()
	f.owner = seeker
	if conversationID == uuid.Nil {
		f.convID = uuid.New() // fresh conversation
	} else {
		f.convID = conversationID // resume
	}
	return f.created, f.convID, nil
}
func (f *fakeSessions) EndAISession(_ context.Context, _ uuid.UUID) error { f.ended = true; return nil }
func (f *fakeSessions) AISessionOwner(_ context.Context, _ uuid.UUID) (uuid.UUID, error) {
	return f.owner, nil
}
func (f *fakeSessions) ConversationOwner(_ context.Context, conversationID uuid.UUID) (uuid.UUID, error) {
	if f.convOwners == nil {
		return uuid.Nil, nil
	}
	return f.convOwners[conversationID], nil // uuid.Nil when unknown
}
func (f *fakeSessions) PauseAISession(_ context.Context, _ uuid.UUID) (uuid.UUID, error) {
	f.paused = true
	if f.convID == uuid.Nil {
		f.convID = uuid.New()
	}
	return f.convID, nil
}

// fakeAgreement is a stub seeker-agreement gate.
type fakeAgreement struct{ accepted bool }

func (f fakeAgreement) SeekerAgreementAccepted(_ context.Context, _ uuid.UUID) (bool, error) {
	return f.accepted, nil
}

// A seeker who hasn't accepted the seeker agreement can't start an AI session,
// even with a funded wallet. Accepting clears the gate.
func TestStart_SeekerAgreementGate(t *testing.T) {
	ctx := context.Background()
	seeker := uuid.New()

	blocked := NewService(newWallet(100000), &fakeSessions{}, true, 1500, 1500)
	blocked.SetAgreementGate(fakeAgreement{accepted: false})
	if _, err := blocked.Start(ctx, seeker, "", "", uuid.Nil); !errors.Is(err, ErrSeekerAgreementRequired) {
		t.Errorf("start without agreement = %v, want ErrSeekerAgreementRequired", err)
	}

	ok := NewService(newWallet(100000), &fakeSessions{}, true, 1500, 1500)
	ok.SetAgreementGate(fakeAgreement{accepted: true})
	if _, err := ok.Start(ctx, seeker, "", "", uuid.Nil); err != nil {
		t.Errorf("start with accepted agreement: %v", err)
	}
}

func TestStart_RequiresStartFloor(t *testing.T) {
	ctx := context.Background()
	seeker := uuid.New()
	// Start floor == rate 1500; balance 1000 < floor -> can't start.
	svc := NewService(newWallet(1000), &fakeSessions{}, true, 1500, 1500)
	if _, err := svc.Start(ctx, seeker, "", "", uuid.Nil); !errors.Is(err, ErrInsufficient) {
		t.Errorf("start below floor = %v, want ErrInsufficient", err)
	}
	// Exactly the floor -> starts.
	svc2 := NewService(newWallet(1500), &fakeSessions{}, true, 1500, 1500)
	if _, err := svc2.Start(ctx, seeker, "", "", uuid.Nil); err != nil {
		t.Errorf("start at floor: %v", err)
	}
}

// The Rs 50 start floor (5000) is independent of the Rs 10/min rate (1000): a
// balance that covers several minutes but not the floor cannot start.
func TestStart_FloorAboveRate(t *testing.T) {
	ctx := context.Background()
	seeker := uuid.New()
	// (d) rate 1000, floor 5000. Balances in [1000, 4999] used to start; now rejected.
	for _, bal := range []int64{1000, 4999} {
		svc := NewService(newWallet(bal), &fakeSessions{}, true, 1000, 5000)
		_, err := svc.Start(ctx, seeker, "", "", uuid.Nil)
		var insuff *InsufficientError
		if !errors.As(err, &insuff) {
			t.Fatalf("start with bal %d = %v, want InsufficientError", bal, err)
		}
		if insuff.RequiredPaise != 5000 || insuff.BalancePaise != bal {
			t.Errorf("bal %d: required=%d balance=%d, want required 5000 balance %d",
				bal, insuff.RequiredPaise, insuff.BalancePaise, bal)
		}
	}
	// (e) balance >= floor -> starts, and still charges the 1000/min rate.
	w := newWallet(5000)
	sess := &fakeSessions{}
	svc := NewService(w, sess, true, 1000, 5000)
	res, err := svc.Start(ctx, seeker, "", "", uuid.Nil)
	if err != nil {
		t.Fatalf("start at floor 5000: %v", err)
	}
	r0, err := svc.Tick(ctx, seeker, res.SessionID, 0)
	if err != nil || r0.ChargedPaise != 1000 || r0.BalancePaise != 4000 {
		t.Fatalf("tick0 = %+v err=%v, want charged 1000 bal 4000", r0, err)
	}
}

func TestStart_Disabled(t *testing.T) {
	svc := NewService(newWallet(100000), &fakeSessions{}, false, 1500, 5000)
	if _, err := svc.Start(context.Background(), uuid.New(), "", "", uuid.Nil); err != ErrDisabled {
		t.Errorf("disabled start = %v, want ErrDisabled", err)
	}
}

func TestTick_MetersAndWindsDown(t *testing.T) {
	ctx := context.Background()
	seeker := uuid.New()
	w := newWallet(3500) // enough for 2 full minutes, partial 3rd
	sess := &fakeSessions{}
	svc := NewService(w, sess, true, 1500, 1500)

	res, err := svc.Start(ctx, seeker, "", "", uuid.Nil)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	sid := res.SessionID
	if res.Resumed {
		t.Errorf("fresh start reported resumed=true")
	}

	// Minute 0: charge 1500 -> 2000 left, can afford next.
	r0, err := svc.Tick(ctx, seeker, sid, 0)
	if err != nil || r0.BalancePaise != 2000 || !r0.Continue {
		t.Fatalf("tick0 = %+v err=%v, want bal 2000 continue true", r0, err)
	}
	if r0.Paused {
		t.Errorf("tick0 paused=true while continuing")
	}
	// Minute 1: charge 1500 -> 500 left, can't afford the next minute -> paused.
	r1, err := svc.Tick(ctx, seeker, sid, 1)
	if err != nil || r1.BalancePaise != 500 || r1.Continue {
		t.Fatalf("tick1 = %+v err=%v, want bal 500 continue false", r1, err)
	}
	if !r1.Paused || r1.ConversationID == "" {
		t.Errorf("tick1 at zero balance: paused=%v conv=%q, want paused true + conversation_id", r1.Paused, r1.ConversationID)
	}
	// Idempotency: replaying minute 1 doesn't double-charge.
	r1again, _ := svc.Tick(ctx, seeker, sid, 1)
	if r1again.BalancePaise != 500 {
		t.Errorf("replayed tick1 bal = %d, want 500 (no double charge)", r1again.BalancePaise)
	}
	// Minute 2: only 500 left < 1500 -> insufficient.
	if _, err := svc.Tick(ctx, seeker, sid, 2); err != ErrInsufficient {
		t.Errorf("tick2 = %v, want ErrInsufficient", err)
	}

	// Owner can stop their own session.
	if err := svc.Stop(ctx, sid, seeker); err != nil || !sess.ended {
		t.Errorf("stop: err=%v ended=%v", err, sess.ended)
	}
	// A different account cannot stop someone else's session.
	sess.ended = false
	if err := svc.Stop(ctx, sid, uuid.New()); err != ErrNotOwner || sess.ended {
		t.Errorf("stop by non-owner = %v ended=%v, want ErrNotOwner and not ended", err, sess.ended)
	}
}

// Resume: a start that carries a conversation_id owned by the caller reuses that
// conversation and reports resumed=true; a stranger's id is rejected.
func TestStart_Resume(t *testing.T) {
	ctx := context.Background()
	seeker := uuid.New()
	conv := uuid.New()
	sess := &fakeSessions{convOwners: map[uuid.UUID]uuid.UUID{conv: seeker}}
	svc := NewService(newWallet(5000), sess, true, 1000, 5000)

	// Owner resumes: same conversation_id carried over, resumed=true.
	res, err := svc.Start(ctx, seeker, "", "", conv)
	if err != nil {
		t.Fatalf("resume start: %v", err)
	}
	if !res.Resumed {
		t.Errorf("resume reported resumed=false")
	}
	if res.ConversationID != conv {
		t.Errorf("resume conversation = %s, want %s (reused)", res.ConversationID, conv)
	}

	// A different account cannot resume someone else's conversation.
	if _, err := svc.Start(ctx, uuid.New(), "", "", conv); err != ErrNotOwner {
		t.Errorf("resume by non-owner = %v, want ErrNotOwner", err)
	}

	// An unknown conversation id is rejected the same way (no leak).
	if _, err := svc.Start(ctx, seeker, "", "", uuid.New()); err != ErrNotOwner {
		t.Errorf("resume unknown conversation = %v, want ErrNotOwner", err)
	}

	// The start floor still applies to a resume.
	poor := NewService(newWallet(100), &fakeSessions{convOwners: map[uuid.UUID]uuid.UUID{conv: seeker}}, true, 1000, 5000)
	if _, err := poor.Start(ctx, seeker, "", "", conv); !errors.Is(err, ErrInsufficient) {
		t.Errorf("resume below floor = %v, want ErrInsufficient", err)
	}
}
