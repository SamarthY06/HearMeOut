// Package safety classifies conversation text (chat + call transcripts) for
// risks - PII/contact sharing, threats, scams, abuse, sexual content, and
// self-harm - and decides what action the platform should take (allow, redact,
// warn, terminate, or surface crisis resources).
//
// The primary implementation is OpenAI-backed (see openai.go): the free
// moderation endpoint plus a gpt-4o-mini structured classifier. A rule-based
// Scanner is kept ONLY as an offline fallback for local dev / CI / tests when
// no OPENAI_API_KEY is configured - production must run the OpenAI scanner.
package safety

import (
	"context"
	"strings"

	"github.com/hearmeout/hearmeout/services/server/internal/moderation"
)

// Categories a verdict may carry.
const (
	CatPII        = "pii_leak"
	CatThreat     = "threat"
	CatScam       = "scam"
	CatAbuse      = "abuse"
	CatSexual     = "sexual"
	CatSelfHarm   = "self_harm"
	CatOffMission = "off_mission"
)

// Actions the platform takes in response to a verdict, in increasing severity.
const (
	ActionAllow     = "allow"
	ActionRedact    = "redact"    // mask PII, deliver the masked message, warn sender
	ActionWarn      = "warn"      // deliver, but warn the sender
	ActionTerminate = "terminate" // end the session and report the sender
	ActionCrisis    = "crisis"    // self-harm: never punitive; surface helpline
)

// Verdict is the safety decision for one piece of text.
type Verdict struct {
	Flagged    bool     `json:"flagged"`
	Categories []string `json:"categories"`
	Severity   int      `json:"severity"` // 1 low .. 3 high
	Action     string   `json:"action"`
	Redacted   string   `json:"redacted"` // body with PII masked, when Action==redact
	Rationale  string   `json:"rationale"`
	Model      string   `json:"model"`
}

// Allowed is the no-op verdict.
func Allowed() Verdict { return Verdict{Action: ActionAllow} }

// Terminates reports whether this verdict should end the session.
func (v Verdict) Terminates() bool { return v.Action == ActionTerminate }

// Findings maps a verdict to moderation_flags rows for the admin flags view.
// Snippets are intentionally omitted (we store category + rationale only, not
// raw user text, in the flags table).
func (v Verdict) Findings() []moderation.Finding {
	if !v.Flagged {
		return nil
	}
	out := make([]moderation.Finding, 0, len(v.Categories))
	for _, c := range v.Categories {
		out = append(out, moderation.Finding{
			Category: c,
			Severity: v.Severity,
			Rule:     v.Model,
			Snippet:  "", // never persist raw text in the operator-visible flag
		})
	}
	return out
}

// Scanner classifies text and returns a Verdict. `history` is the recent
// conversation window (oldest first; may be nil) so the classifier can catch
// intent/PII that spans multiple messages. Implementations must be safe for
// concurrent use and should fail safe (return Allowed + error) so a classifier
// outage never blocks the conversation.
type Scanner interface {
	Scan(ctx context.Context, text string, history []string) (Verdict, error)
}

// RuleScanner is the offline fallback. It wraps the legacy regex moderation
// scanner and folds its findings into a Verdict. Used only when OpenAI is not
// configured (local dev / CI / tests).
type RuleScanner struct {
	inner *moderation.Scanner
}

// NewRuleScanner builds the fallback scanner.
func NewRuleScanner() *RuleScanner { return &RuleScanner{inner: moderation.NewScanner()} }

// Scan implements Scanner using the legacy regex rules. History is ignored (the
// rule fallback is single-message only).
func (s *RuleScanner) Scan(_ context.Context, text string, _ []string) (Verdict, error) {
	findings := s.inner.Scan(text)
	if len(findings) == 0 {
		return Allowed(), nil
	}
	v := Verdict{Flagged: true, Model: "rules"}
	cats := map[string]bool{}
	for _, f := range findings {
		if f.Severity > v.Severity {
			v.Severity = f.Severity
		}
		cats[mapLegacyCategory(f.Category)] = true
	}
	for c := range cats {
		v.Categories = append(v.Categories, c)
	}
	v.Action = decideAction(v.Categories, v.Severity)
	if v.Action == ActionRedact {
		v.Redacted = redactContacts(text)
	}
	return v, nil
}

// mapLegacyCategory translates the regex scanner's categories to safety ones.
func mapLegacyCategory(c string) string {
	switch c {
	case moderation.CategoryScam:
		return CatScam
	case moderation.CategoryContact:
		return CatPII
	case moderation.CategoryHarm:
		return CatSelfHarm
	case moderation.CategoryAbuse:
		return CatAbuse
	default:
		return CatOffMission
	}
}

// decideAction is the shared policy mapping categories+severity to an action.
// Used by both the rule fallback and as a guardrail over the LLM output.
func decideAction(categories []string, severity int) string {
	has := func(c string) bool {
		for _, x := range categories {
			if x == c {
				return true
			}
		}
		return false
	}
	switch {
	case has(CatSelfHarm):
		return ActionCrisis // never punitive
	case (has(CatThreat) || has(CatAbuse) || has(CatSexual)) && severity >= 3:
		return ActionTerminate
	case has(CatScam) && severity >= 3:
		return ActionTerminate
	case has(CatPII):
		return ActionRedact
	case severity >= 2:
		return ActionWarn
	default:
		return ActionAllow
	}
}

// redactContacts masks phone-like digit runs. Used only by the fallback path;
// the OpenAI path returns its own redaction.
func redactContacts(text string) string {
	return maskRunsOfDigits(text)
}

// maskRunsOfDigits replaces long digit runs (phone-like) with bullets.
func maskRunsOfDigits(text string) string {
	var b strings.Builder
	run := 0
	flush := func(masked bool, s string) {
		if masked {
			for i := 0; i < len(s); i++ {
				b.WriteRune('\u25cf')
			}
		} else {
			b.WriteString(s)
		}
	}
	start := 0
	for i := 0; i <= len(text); i++ {
		isDigit := i < len(text) && text[i] >= '0' && text[i] <= '9'
		if isDigit {
			if run == 0 {
				flush(false, text[start:i])
				start = i
			}
			run++
			continue
		}
		if run > 0 {
			flush(run >= 5, text[start:i])
			start = i
			run = 0
		}
	}
	if run > 0 {
		flush(run >= 5, text[start:])
	} else {
		flush(false, text[start:])
	}
	return b.String()
}
