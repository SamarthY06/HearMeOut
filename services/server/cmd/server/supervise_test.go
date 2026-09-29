package main

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSuperviseLoopRecoversPanicAndRestarts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var runs atomic.Int64
	healthy := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		superviseLoopBackoff(ctx, "test-loop", nil, func(ctx context.Context) {
			n := runs.Add(1)
			if n <= 2 {
				panic("boom") // first two runs crash
			}
			close(healthy)
			<-ctx.Done() // third run behaves like a real loop
		}, time.Millisecond, 10*time.Millisecond)
	}()

	select {
	case <-healthy:
	case <-time.After(2 * time.Second):
		t.Fatalf("loop was not restarted after panics (runs=%d)", runs.Load())
	}
	if got := runs.Load(); got != 3 {
		t.Fatalf("runs = %d, want 3 (2 panics + 1 healthy)", got)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("supervisor did not exit after ctx cancel")
	}
}

func TestSuperviseLoopRestartsEarlyReturnAndStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var runs atomic.Int64
	var wg sync.WaitGroup
	wg.Go(func() {
		superviseLoopBackoff(ctx, "early", nil, func(context.Context) {
			if runs.Add(1) == 3 {
				cancel()
			}
		}, time.Millisecond, 5*time.Millisecond)
	})
	if !waitTimeout(&wg, 2*time.Second) {
		t.Fatal("supervisor did not exit after cancel")
	}
	if got := runs.Load(); got != 3 {
		t.Fatalf("runs = %d, want 3", got)
	}
}

func TestSuperviseLoopNotStartedWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	superviseLoop(ctx, "never", nil, func(context.Context) { called = true })
	if called {
		t.Fatal("fn ran on an already-cancelled ctx")
	}
}

func TestClampInt32(t *testing.T) {
	cases := map[int]int32{-5: 0, 0: 0, 40: 40, math.MaxInt32 + 10: math.MaxInt32}
	for in, want := range cases {
		if got := clampInt32(in); got != want {
			t.Errorf("clampInt32(%d) = %d, want %d", in, got, want)
		}
	}
}
