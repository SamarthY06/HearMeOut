package safety

import (
	"context"
	"strings"
	"testing"
)

func TestRedactPII_IndianFormats(t *testing.T) {
	cases := []struct {
		name string
		in   string
		kind string // expected recognizer
	}{
		{"mobile plain", "call me on 9876543210", "phone"},
		{"mobile +91", "my number is +91 98765 43210", "phone"},
		{"mobile dashed", "reach me 98765-43210", "phone"},
		{"aadhaar grouped", "aadhaar 2345 6789 0123", "aadhaar"},
		{"aadhaar plain", "234567890123 is my id", "aadhaar"},
		{"pan", "PAN ABCDE1234F", "pan"},
		{"upi vpa", "pay me at ramesh@oksbi", "upi"},
		{"upi numeric", "9876543210@paytm", "upi"},
		{"email", "email me test.user@example.com", "email"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, kinds := RedactPII(c.in)
			if len(kinds) == 0 {
				t.Fatalf("no PII detected in %q", c.in)
			}
			if strings.Contains(out, piiMask) == false {
				t.Errorf("redacted text has no mask: %q", out)
			}
			// The masked value must not leak the raw secret.
			raw := strings.TrimSpace(strings.SplitN(c.in, " ", 100)[len(strings.Fields(c.in))-1])
			if raw != "" && strings.Contains(out, raw) && len(raw) > 6 {
				t.Errorf("raw PII %q still present in %q", raw, out)
			}
			found := false
			for _, k := range kinds {
				if k == c.kind {
					found = true
				}
			}
			if !found {
				t.Errorf("expected recognizer %q, got %v (out=%q)", c.kind, kinds, out)
			}
		})
	}
}

func TestRedactPII_PreservesSurroundingSpacing(t *testing.T) {
	// The mask must not eat the spaces around the number (cosmetic polish).
	cases := map[string]string{
		"you can reach me on 9876543210 anytime": "you can reach me on [hidden] anytime",
		"call +91 98765 43210 please":            "call [hidden] please",
	}
	for in, want := range cases {
		if out, _ := RedactPII(in); out != want {
			t.Errorf("RedactPII(%q) = %q, want %q", in, out, want)
		}
	}
}

func TestRedactPII_NoFalsePositives(t *testing.T) {
	clean := []string{
		"I feel really anxious about work today",
		"I have 3 cats and 2 dogs",
		"we talked for 45 minutes yesterday",
		"room 101 at 9 am",
	}
	for _, s := range clean {
		out, kinds := RedactPII(s)
		if len(kinds) != 0 {
			t.Errorf("false positive on %q: detected %v -> %q", s, kinds, out)
		}
		if out != s {
			t.Errorf("clean text altered: %q -> %q", s, out)
		}
	}
}

func TestRedactPII_MultipleInOneMessage(t *testing.T) {
	in := "I'm Ramesh, call 9876543210 or email r@x.com, upi ramesh@okhdfc"
	out, kinds := RedactPII(in)
	if len(kinds) < 3 {
		t.Errorf("expected phone+email+upi, got %v", kinds)
	}
	for _, secret := range []string{"9876543210", "r@x.com", "ramesh@okhdfc"} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q leaked in %q", secret, out)
		}
	}
}

func TestPIIScanner_VerdictRedacts(t *testing.T) {
	v, err := PIIScanner{}.Scan(context.Background(), "ping me 9876543210", nil)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if v.Action != ActionRedact || !v.Flagged {
		t.Errorf("verdict = %+v, want flagged redact", v)
	}
	if !strings.Contains(v.Redacted, piiMask) {
		t.Errorf("redacted body missing mask: %q", v.Redacted)
	}

	clean, _ := PIIScanner{}.Scan(context.Background(), "I just need someone to talk to", nil)
	if clean.Action != ActionAllow {
		t.Errorf("clean verdict = %+v, want allow", clean)
	}
}
