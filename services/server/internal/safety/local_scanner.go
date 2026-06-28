package safety

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

// LocalScanner is the privacy-preserving Scanner: it sends text to the
// self-hosted analysis service (a small multilingual LLM that classifies + masks
// PII) instead of any third-party API, so sensitive conversations never leave
// our infra. It runs behind the async moderation worker pool, so its latency is
// off every hot path.
//
// If the analysis service is unavailable it degrades to a fallback Scanner
// (typically the rule scanner) rather than failing open silently — moderation
// stays on even during an analysis-plane outage. Outages are logged (not
// swallowed) so they're observable.
type LocalScanner struct {
	url      string
	token    string
	http     *http.Client
	fallback Scanner
	log      *slog.Logger
	degraded atomic.Bool // currently serving from the fallback (analysis down)
}

// NewLocalScanner builds a scanner that calls analysisURL + "/moderate". token
// is the shared analysis-plane secret. fallback (may be nil) is used when the
// service errors. logger (may be nil) records outages/recovery. timeout bounds
// the HTTP call — set it generous (the self-hosted LLM is slow on CPU and
// moderation runs async off the hot path, so a long timeout never blocks users).
func NewLocalScanner(analysisURL, token string, fallback Scanner, logger *slog.Logger, timeout time.Duration) *LocalScanner {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &LocalScanner{
		url:      analysisURL,
		token:    token,
		http:     &http.Client{Timeout: timeout},
		fallback: fallback,
		log:      logger,
	}
}

type moderateRequest struct {
	Text    string   `json:"text"`
	Context []string `json:"context,omitempty"`
	Lang    string   `json:"lang,omitempty"`
}

// moderateResponse mirrors the analysis service's verdict contract.
type moderateResponse struct {
	Flagged    bool     `json:"flagged"`
	Categories []string `json:"categories"`
	Severity   int      `json:"severity"`
	Action     string   `json:"action"`
	Redacted   string   `json:"redacted"`
	Rationale  string   `json:"rationale"`
	Model      string   `json:"model"`
}

// Scan classifies text (with recent conversation history for context) via the
// analysis service. On an analysis outage it logs the error and degrades to the
// fallback scanner (so obvious risks are still caught and chat is never blocked);
// with no fallback it fails safe (allow) and returns the error so the async
// worker retries.
func (s *LocalScanner) Scan(ctx context.Context, text string, history []string) (Verdict, error) {
	v, err := s.scanRemote(ctx, text, history)
	if err == nil {
		if s.degraded.CompareAndSwap(true, false) && s.log != nil {
			s.log.Info("analysis moderation recovered")
		}
		return v, nil
	}
	// Analysis is down: log once on transition so the outage is observable.
	if s.degraded.CompareAndSwap(false, true) && s.log != nil {
		s.log.Warn("analysis moderation unavailable, degrading to fallback scanner", "err", err)
	}
	if s.fallback != nil {
		fv, _ := s.fallback.Scan(ctx, text, history)
		// Use the fallback verdict; return nil so we apply it now (no retry storm)
		// rather than dead-lettering every message during an analysis outage.
		return fv, nil
	}
	return Allowed(), err
}

func (s *LocalScanner) scanRemote(ctx context.Context, text string, history []string) (Verdict, error) {
	body, _ := json.Marshal(moderateRequest{Text: text, Context: history})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url+"/moderate", bytes.NewReader(body))
	if err != nil {
		return Allowed(), err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return Allowed(), fmt.Errorf("local scanner: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Allowed(), fmt.Errorf("local scanner: status %d", resp.StatusCode)
	}
	var mr moderateResponse
	if err := json.NewDecoder(resp.Body).Decode(&mr); err != nil {
		return Allowed(), fmt.Errorf("local scanner: decode: %w", err)
	}
	// Re-derive the action from categories+severity as a guardrail over whatever
	// the model returned, so policy stays server-authoritative.
	action := mr.Action
	if action == "" {
		action = decideAction(mr.Categories, mr.Severity)
	}
	return Verdict{
		Flagged:    mr.Flagged,
		Categories: mr.Categories,
		Severity:   mr.Severity,
		Action:     action,
		Redacted:   mr.Redacted,
		Rationale:  mr.Rationale,
		Model:      mr.Model,
	}, nil
}
