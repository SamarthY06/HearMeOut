// Package email sends transactional email. The primary use today is a one-time
// welcome message after social sign-in (Google/Apple already verify the address,
// so there is no email OTP). A Mailer interface keeps the provider swappable:
// a logging mock in dev, Resend in production.
package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// Mailer sends a single email. Implementations must be safe for concurrent use.
type Mailer interface {
	Send(ctx context.Context, to, subject, htmlBody, textBody string) error
}

// LogMailer logs the message instead of sending it. Dev/test only.
type LogMailer struct{ Log *slog.Logger }

// Send records the email at info level.
func (m LogMailer) Send(_ context.Context, to, subject, _ /*html*/, _ /*text*/ string) error {
	if m.Log != nil {
		m.Log.Info("email (mock)", "to", to, "subject", subject)
	}
	return nil
}

const resendEndpoint = "https://api.resend.com/emails"

// ResendMailer sends via Resend's HTTP API (https://resend.com).
type ResendMailer struct {
	apiKey   string
	from     string // e.g. `HearMeOut <hello@hearmeout.me>`
	endpoint string
	client   *http.Client
}

// NewResendMailer builds a Resend-backed mailer. from must be a verified sender
// on the Resend account's domain.
func NewResendMailer(apiKey, from string) *ResendMailer {
	return &ResendMailer{
		apiKey:   apiKey,
		from:     from,
		endpoint: resendEndpoint,
		client:   &http.Client{Timeout: 10 * time.Second},
	}
}

type resendRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	HTML    string   `json:"html,omitempty"`
	Text    string   `json:"text,omitempty"`
}

// Send posts the message to Resend.
func (m *ResendMailer) Send(ctx context.Context, to, subject, htmlBody, textBody string) error {
	body, err := json.Marshal(resendRequest{
		From: m.from, To: []string{to}, Subject: subject, HTML: htmlBody, Text: textBody,
	})
	if err != nil {
		return fmt.Errorf("email: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("email: request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+m.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.client.Do(req)
	if err != nil {
		return fmt.Errorf("email: send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<12))
		return fmt.Errorf("email: resend status %d: %s", resp.StatusCode, string(b))
	}
	return nil
}
