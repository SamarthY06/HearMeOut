package safety

import (
	"context"
	"regexp"
)

// Tier-1 PII redaction: deterministic, dependency-free, sub-millisecond. Runs
// SYNCHRONOUSLY on the hot path so contact/identity details are masked BEFORE a
// message is persisted or delivered (privacy-first). All nuanced/abusive content
// is left to the async Tier-2 semantic scanner (we deliberately do NOT keyword-
// match abuse here).
//
// India-aware recognizers, applied longest/most-specific first so they don't
// clobber each other (email before UPI; Aadhaar's 12 digits before a 10-digit
// phone).
var piiPatterns = []struct {
	name string
	re   *regexp.Regexp
}{
	// Email: local@domain.tld
	{"email", regexp.MustCompile(`(?i)\b[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}\b`)},
	// UPI VPA: handle@bank (no dot in the handle part -> distinguishes from email)
	{"upi", regexp.MustCompile(`(?i)\b[a-z0-9.\-]{2,}@[a-z]{2,}\b`)},
	// PAN: 5 letters, 4 digits, 1 letter
	{"pan", regexp.MustCompile(`(?i)\b[a-z]{5}[0-9]{4}[a-z]\b`)},
	// Aadhaar: 12 digits (first 2-9), optionally grouped 4-4-4
	{"aadhaar", regexp.MustCompile(`\b[2-9][0-9]{3}\s?[0-9]{4}\s?[0-9]{4}\b`)},
	// Indian mobile: optional +91/91/0 country prefix (the separator only inside
	// the prefix, so a bare leading space isn't swallowed), then 10 digits
	// starting 6-9 (one optional internal separator).
	{"phone", regexp.MustCompile(`(?:(?:\+?91|0)[\s\-]?)?\b[6-9][0-9]{4}[\s\-]?[0-9]{5}\b`)},
}

const piiMask = "[hidden]"

// RedactPII masks any PII in text. It returns the redacted text and the distinct
// recognizer names that fired (empty if none).
func RedactPII(text string) (string, []string) {
	found := map[string]bool{}
	out := text
	for _, p := range piiPatterns {
		if p.re.MatchString(out) {
			found[p.name] = true
			out = p.re.ReplaceAllString(out, piiMask)
		}
	}
	if len(found) == 0 {
		return text, nil
	}
	names := make([]string, 0, len(found))
	for _, p := range piiPatterns { // stable order
		if found[p.name] {
			names = append(names, p.name)
		}
	}
	return out, names
}

// PIIScanner is the Tier-1 Scanner: it redacts PII and never blocks (PII is a
// redact, not a terminate). Safe for concurrent use; never errors.
type PIIScanner struct{}

// NewPIIScanner builds the Tier-1 PII redactor.
func NewPIIScanner() *PIIScanner { return &PIIScanner{} }

// Scan masks PII and returns a redact verdict when any is found.
func (PIIScanner) Scan(_ context.Context, text string, _ []string) (Verdict, error) {
	redacted, kinds := RedactPII(text)
	if len(kinds) == 0 {
		return Allowed(), nil
	}
	return Verdict{
		Flagged:    true,
		Categories: []string{CatPII},
		Severity:   1,
		Action:     ActionRedact,
		Redacted:   redacted,
		Rationale:  "contact/identity details masked",
		Model:      "pii-tier1",
	}, nil
}
