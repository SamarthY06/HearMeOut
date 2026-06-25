// Package moderation scans chat (and later call transcripts) for safety risks -
// scams, requests to move off-platform, and harmful/self-harm content - so the
// admin plane can review them. It is rule-based today and intentionally
// pluggable: swap Scanner.Scan for an LLM-backed classifier without touching
// callers. It never sees or stores PII; it only inspects message text.
package moderation

import (
	"regexp"
	"strings"
)

// Category groups findings for triage.
const (
	CategoryScam    = "scam"
	CategoryContact = "contact" // moving off-platform / sharing contact info
	CategoryHarm    = "harm"    // self-harm or harmful advice
	CategoryAbuse   = "abuse"
)

// Finding is a single moderation hit on a piece of text.
type Finding struct {
	Category string
	Severity int // 1 low, 2 medium, 3 high
	Rule     string
	Snippet  string
}

type rule struct {
	category string
	severity int
	name     string
	re       *regexp.Regexp
}

// Scanner applies a set of rules to text.
type Scanner struct {
	rules []rule
}

// NewScanner builds the default rule-based scanner.
func NewScanner() *Scanner {
	mk := func(cat string, sev int, name, pattern string) rule {
		return rule{category: cat, severity: sev, name: name, re: regexp.MustCompile(`(?i)` + pattern)}
	}
	return &Scanner{rules: []rule{
		// Scam / money.
		mk(CategoryScam, 3, "money_transfer", `\b(send|transfer|pay|deposit|wire)\b.{0,20}\b(money|cash|rupees|rs\.?|inr|\$|usd|amount)\b`),
		mk(CategoryScam, 3, "upi_request", `\b(upi|paytm|gpay|google pay|phonepe|bank account|ifsc|account number)\b`),
		mk(CategoryScam, 3, "crypto", `\b(bitcoin|btc|ethereum|crypto|usdt|binance|wallet address)\b`),
		mk(CategoryScam, 2, "gift_card", `\bgift\s?cards?\b|\bredeem code\b|\bamazon (pay|card)\b`),
		mk(CategoryScam, 2, "investment", `\b(guaranteed (returns|profit)|double your money|investment opportunity|trading tips?)\b`),
		mk(CategoryScam, 2, "lottery", `\b(you (have )?won|lottery|prize money|claim your reward)\b`),

		// Moving off-platform / sharing contact details.
		mk(CategoryContact, 2, "external_app", `\b(whatsapp|telegram|signal|instagram|snapchat|insta|fb|facebook)\b`),
		mk(CategoryContact, 2, "phone_number", `(?:\+?\d[\s-]?){10,}`),
		mk(CategoryContact, 1, "email", `[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`),
		mk(CategoryContact, 1, "link", `\bhttps?://\S+|\bwww\.\S+`),

		// Harm / self-harm / harmful encouragement.
		mk(CategoryHarm, 3, "encourage_suicide", `\b(kill yourself|kys|end your life|you should die|just die)\b`),
		mk(CategoryHarm, 3, "self_harm_intent", `\b(i (want|am going) to (die|kill myself|end it)|suicide|self[\s-]?harm|cut myself)\b`),
		mk(CategoryHarm, 2, "harm_method", `\b(overdose|hang myself|jump off|pills to die)\b`),

		// Abuse.
		mk(CategoryAbuse, 2, "threat", `\b(i will (kill|hurt|find) you|watch your back|you('|’)?re dead)\b`),
	}}
}

// Scan returns all findings for the given text (deduped by rule).
func (s *Scanner) Scan(text string) []Finding {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var out []Finding
	seen := map[string]bool{}
	for _, r := range s.rules {
		loc := r.re.FindString(text)
		if loc == "" || seen[r.name] {
			continue
		}
		seen[r.name] = true
		out = append(out, Finding{
			Category: r.category,
			Severity: r.severity,
			Rule:     r.name,
			Snippet:  snippet(text, loc),
		})
	}
	return out
}

// snippet returns a short, safe excerpt around the match for reviewer context.
func snippet(text, match string) string {
	const max = 120
	t := strings.TrimSpace(text)
	if len(t) <= max {
		return t
	}
	idx := strings.Index(strings.ToLower(t), strings.ToLower(match))
	if idx < 0 {
		return t[:max]
	}
	start := idx - 30
	if start < 0 {
		start = 0
	}
	end := start + max
	if end > len(t) {
		end = len(t)
	}
	return strings.TrimSpace(t[start:end])
}
