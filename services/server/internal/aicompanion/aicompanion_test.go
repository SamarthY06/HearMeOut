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

// fakeSessions records created/ended AI sessions.
type fakeSessions struct {
	created uuid.UUID
	owner   uuid.UUID
	ended   bool
}

func (f *fakeSessions) CreateAISession(_ context.Context, seeker uuid.UUID) (uuid.UUID, error) {
	f.created = uuid.New()
	f.owner = seeker
	return f.created, nil
}
func (f *fakeSessions) EndAISession(_ context.Context, _ uuid.UUID) error { f.ended = true; return nil }
func (f *fakeSessions) AISessionOwner(_ context.Context, _ uuid.UUID) (uuid.UUID, error) {
	return f.owner, nil
}

func TestStart_RequiresOneMinuteBalance(t *testing.T) {
	ctx := context.Background()
	seeker := uuid.New()
	// Rate 1500 paise/min; balance 1000 < rate -> can't start.
	svc := NewService(newWallet(1000), &fakeSessions{}, true, 1500)
	if _, err := svc.Start(ctx, seeker, "", ""); !errors.Is(err, ErrInsufficient) {
		t.Errorf("start with < 1 min balance = %v, want ErrInsufficient", err)
	}
	// Exactly one minute -> starts.
	svc2 := NewService(newWallet(1500), &fakeSessions{}, true, 1500)
	if _, err := svc2.Start(ctx, seeker, "", ""); err != nil {
		t.Errorf("start with 1 min balance: %v", err)
	}
}

func TestStart_Disabled(t *testing.T) {
	svc := NewService(newWallet(100000), &fakeSessions{}, false, 1500)
	if _, err := svc.Start(context.Background(), uuid.New(), "", ""); err != ErrDisabled {
		t.Errorf("disabled start = %v, want ErrDisabled", err)
	}
}

func TestTick_MetersAndWindsDown(t *testing.T) {
	ctx := context.Background()
	seeker := uuid.New()
	w := newWallet(3500) // enough for 2 full minutes, partial 3rd
	sess := &fakeSessions{}
	svc := NewService(w, sess, true, 1500)

	sid, err := svc.Start(ctx, seeker, "", "")
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	// Minute 0: charge 1500 -> 2000 left, can afford next.
	r0, err := svc.Tick(ctx, seeker, sid, 0)
	if err != nil || r0.BalancePaise != 2000 || !r0.Continue {
		t.Fatalf("tick0 = %+v err=%v, want bal 2000 continue true", r0, err)
	}
	// Minute 1: charge 1500 -> 500 left, can't afford the next minute.
	r1, err := svc.Tick(ctx, seeker, sid, 1)
	if err != nil || r1.BalancePaise != 500 || r1.Continue {
		t.Fatalf("tick1 = %+v err=%v, want bal 500 continue false", r1, err)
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
