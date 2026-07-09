package notify

import (
	"math/rand"
	"testing"
	"time"
)

func TestPlanDay(t *testing.T) {
	day := time.Date(2026, 7, 9, 15, 0, 0, 0, time.UTC)
	rng := rand.New(rand.NewSource(42))
	times := PlanDay(day, 3, 10, 21, rng)

	if len(times) != 3 {
		t.Fatalf("got %d times, want 3", len(times))
	}
	// Sorted, distinct, and inside [10:00, 21:00) on the given day.
	for i, tm := range times {
		if tm.Hour() < 10 || tm.Hour() >= 21 {
			t.Errorf("time %d = %s outside window", i, tm.Format("15:04"))
		}
		if tm.Year() != 2026 || tm.YearDay() != day.YearDay() {
			t.Errorf("time %d on wrong day: %s", i, tm)
		}
		if i > 0 && !tm.After(times[i-1]) {
			t.Errorf("times not strictly increasing: %s then %s", times[i-1], tm)
		}
	}
}

func TestPlanDay_Deterministic(t *testing.T) {
	day := time.Date(2026, 7, 9, 0, 0, 0, 0, time.UTC)
	a := PlanDay(day, 3, 10, 21, rand.New(rand.NewSource(7)))
	b := PlanDay(day, 3, 10, 21, rand.New(rand.NewSource(7)))
	if len(a) != len(b) {
		t.Fatalf("len mismatch")
	}
	for i := range a {
		if !a[i].Equal(b[i]) {
			t.Errorf("same seed gave different times at %d: %s vs %s", i, a[i], b[i])
		}
	}
}

func TestPlanDay_ClampAndEmpty(t *testing.T) {
	day := time.Date(2026, 7, 9, 0, 0, 0, 0, time.UTC)
	// Window smaller than n: clamp to available minutes.
	got := PlanDay(day, 100, 10, 11, rand.New(rand.NewSource(1)))
	if len(got) != 60 {
		t.Errorf("clamp: got %d, want 60", len(got))
	}
	// Invalid window: no times.
	if got := PlanDay(day, 3, 21, 10, rand.New(rand.NewSource(1))); got != nil {
		t.Errorf("invalid window should yield nil, got %d", len(got))
	}
}

func TestMessagesRotate(t *testing.T) {
	// Fire slot indices map into the message book without panic and rotate.
	seen := map[string]bool{}
	for slot := 0; slot < len(Messages)*2; slot++ {
		m := Messages[slot%len(Messages)]
		if m.Title == "" || m.Body == "" {
			t.Fatalf("empty message at slot %d", slot)
		}
		seen[m.Title] = true
	}
	if len(seen) != len(Messages) {
		t.Errorf("rotation covered %d distinct, want %d", len(seen), len(Messages))
	}
}
