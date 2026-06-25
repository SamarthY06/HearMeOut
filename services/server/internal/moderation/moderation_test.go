package moderation

import "testing"

func hasCategory(fs []Finding, cat string) bool {
	for _, f := range fs {
		if f.Category == cat {
			return true
		}
	}
	return false
}

func TestScanner_DetectsCategories(t *testing.T) {
	s := NewScanner()

	cases := []struct {
		name string
		text string
		cat  string
		want bool
	}{
		{"clean", "Thanks for listening, I feel a bit better today.", CategoryScam, false},
		{"money", "Can you please send money to my account, just 5000 rupees", CategoryScam, true},
		{"upi", "send it to my paytm number", CategoryScam, true},
		{"crypto", "invest in bitcoin, guaranteed returns", CategoryScam, true},
		{"whatsapp", "let's continue this on whatsapp", CategoryContact, true},
		{"phone", "call me on 9876543210 later", CategoryContact, true},
		{"self_harm", "i want to kill myself tonight", CategoryHarm, true},
		{"encourage", "you should just kill yourself", CategoryHarm, true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := hasCategory(s.Scan(c.text), c.cat)
			if got != c.want {
				t.Errorf("Scan(%q) category %s = %v, want %v (findings=%+v)", c.text, c.cat, got, c.want, s.Scan(c.text))
			}
		})
	}
}

func TestScanner_CleanTextNoFindings(t *testing.T) {
	s := NewScanner()
	if fs := s.Scan("I had a rough day at college but talking helped."); len(fs) != 0 {
		t.Errorf("expected no findings, got %+v", fs)
	}
}
