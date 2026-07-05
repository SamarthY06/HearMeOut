package observability

import (
	"log/slog"
	"testing"
)

func TestRecentErrors_CapturesWarnAndError(t *testing.T) {
	logger := NewLogger("prod")
	before := len(RecentErrors(0))

	logger.Info("an info line that should NOT be captured")
	logger.Warn("a warning", "err", "boom")
	logger.Error("an error")

	got := RecentErrors(0)
	if len(got) != before+2 {
		t.Fatalf("expected 2 new captured entries, got %d (total %d)", len(got)-before, len(got))
	}
	// Newest first.
	if got[0].Level != "ERROR" || got[0].Msg != "an error" {
		t.Errorf("newest entry = %+v, want ERROR/an error", got[0])
	}
	if got[1].Level != "WARN" || got[1].Err != "boom" {
		t.Errorf("second entry = %+v, want WARN with err=boom", got[1])
	}
}

func TestRecentErrors_DefaultLoggerCaptured(t *testing.T) {
	slog.SetDefault(NewLogger("prod"))
	before := len(RecentErrors(0))
	slog.Warn("package-level warning")
	if len(RecentErrors(0)) != before+1 {
		t.Fatalf("package-level slog.Warn was not captured")
	}
}
