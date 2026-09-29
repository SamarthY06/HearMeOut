package push

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/devices"
)

// blockingNotifier parks every Notify until release is closed, so the test can
// hold all pusher slots busy deterministically.
type blockingNotifier struct {
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int64
}

func (b *blockingNotifier) Send(context.Context, devices.Device, CallPush) error { return nil }

func (b *blockingNotifier) Notify(context.Context, devices.Device, Notification) error {
	b.calls.Add(1)
	b.entered <- struct{}{}
	<-b.release
	return nil
}

func TestPusher_NotifyAccountShedsWhenFull(t *testing.T) {
	const slots = 3
	bn := &blockingNotifier{entered: make(chan struct{}, 16), release: make(chan struct{})}
	p := NewPusher(fakeLister{devices: []devices.Device{{Platform: "android", FCMToken: "t"}}}, bn, nil)
	p.SetMaxInFlight(slots)

	var wg sync.WaitGroup
	for i := 0; i < slots; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.NotifyAccount(context.Background(), uuid.New(), Notification{Title: "x"})
		}()
	}
	// Wait until every slot is held by an in-flight Notify.
	for i := 0; i < slots; i++ {
		select {
		case <-bn.entered:
		case <-time.After(2 * time.Second):
			t.Fatal("in-flight notifications never started")
		}
	}

	// Pusher is full: extra calls must return immediately without sending.
	done := make(chan struct{})
	go func() {
		for i := 0; i < 5; i++ {
			p.NotifyAccount(context.Background(), uuid.New(), Notification{Title: "x"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("NotifyAccount blocked while full; want non-blocking shed")
	}
	if got := p.Shed(); got != 5 {
		t.Fatalf("shed = %d, want 5", got)
	}
	if got := bn.calls.Load(); got != slots {
		t.Fatalf("notify calls = %d, want %d (shed pushes must not send)", got, slots)
	}

	// Releasing the slots makes capacity available again.
	close(bn.release)
	wg.Wait()
	p.NotifyAccount(context.Background(), uuid.New(), Notification{Title: "x"})
	if got := bn.calls.Load(); got != slots+1 {
		t.Fatalf("notify calls after release = %d, want %d", got, slots+1)
	}
	if got := p.Shed(); got != 5 {
		t.Fatalf("shed after release = %d, want 5", got)
	}
}

func TestPusher_DefaultMaxInFlight(t *testing.T) {
	p := NewPusher(fakeLister{}, NewMockSender(nil), nil)
	if cap(p.slots) != DefaultMaxInFlight {
		t.Fatalf("slots = %d, want %d", cap(p.slots), DefaultMaxInFlight)
	}
	p.SetMaxInFlight(0)
	if cap(p.slots) != DefaultMaxInFlight {
		t.Fatalf("SetMaxInFlight(0) slots = %d, want default", cap(p.slots))
	}
}
