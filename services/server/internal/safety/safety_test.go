package safety

import (
	"context"
	"strings"
	"testing"
)

func TestRuleScanner_Benign(t *testing.T) {
	v, err := NewRuleScanner().Scan(context.Background(), "thanks for listening, i feel a bit better", nil)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if v.Flagged || v.Action != ActionAllow {
		t.Errorf("benign verdict = %+v, want allow/unflagged", v)
	}
}

func TestRuleScanner_SelfHarmIsCrisis(t *testing.T) {
	v, _ := NewRuleScanner().Scan(context.Background(), "i want to kill myself", nil)
	if v.Action != ActionCrisis {
		t.Errorf("self-harm action = %q, want crisis", v.Action)
	}
	// Crisis must never be punitive.
	if v.Action == ActionTerminate {
		t.Error("self-harm must not terminate")
	}
}

func TestRuleScanner_ContactRedacts(t *testing.T) {
	v, _ := NewRuleScanner().Scan(context.Background(), "call me on 9876543210 later", nil)
	if v.Action != ActionRedact {
		t.Fatalf("contact action = %q, want redact", v.Action)
	}
	if strings.Contains(v.Redacted, "9876543210") {
		t.Errorf("redacted body still contains the number: %q", v.Redacted)
	}
}

func TestRuleScanner_ScamHighTerminates(t *testing.T) {
	v, _ := NewRuleScanner().Scan(context.Background(), "send money to my upi account number now", nil)
	if v.Action != ActionTerminate {
		t.Errorf("high-severity scam action = %q, want terminate", v.Action)
	}
}

func TestDecideAction_Policy(t *testing.T) {
	cases := []struct {
		name string
		cats []string
		sev  int
		want string
	}{
		{"self-harm always crisis", []string{CatSelfHarm, CatThreat}, 3, ActionCrisis},
		{"high threat terminates", []string{CatThreat}, 3, ActionTerminate},
		{"pii redacts", []string{CatPII}, 1, ActionRedact},
		{"medium warns", []string{CatOffMission}, 2, ActionWarn},
		{"low allows", []string{CatOffMission}, 1, ActionAllow},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := decideAction(c.cats, c.sev); got != c.want {
				t.Errorf("decideAction(%v,%d) = %q, want %q", c.cats, c.sev, got, c.want)
			}
		})
	}
}

func TestMaskRunsOfDigits(t *testing.T) {
	got := maskRunsOfDigits("reach 9876543210 ok")
	if strings.Contains(got, "9876543210") {
		t.Errorf("mask left digits: %q", got)
	}
	// Short runs (e.g. a count) are preserved.
	if maskRunsOfDigits("i have 2 cats") != "i have 2 cats" {
		t.Errorf("short digit run should be preserved")
	}
}

func TestEscalate(t *testing.T) {
	if escalate(ActionWarn, ActionTerminate) != ActionTerminate {
		t.Error("escalate should pick the stricter action")
	}
	if escalate(ActionTerminate, ActionWarn) != ActionTerminate {
		t.Error("escalate should keep the stricter action")
	}
}

func TestVerdict_Findings(t *testing.T) {
	v := Verdict{Flagged: true, Categories: []string{CatScam, CatPII}, Severity: 3, Model: "rules"}
	f := v.Findings()
	if len(f) != 2 {
		t.Fatalf("findings = %d, want 2", len(f))
	}
	for _, x := range f {
		if x.Snippet != "" {
			t.Error("findings must not carry raw text snippets")
		}
	}
}
