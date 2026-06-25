package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// msg91FlowURL is the MSG91 Flow API endpoint (overridable in tests).
const msg91FlowURL = "https://control.msg91.com/api/v5/flow/"

// MSG91Sender delivers OTP codes via MSG91's Flow API (India-first SMS).
type MSG91Sender struct {
	authKey    string
	templateID string
	senderID   string
	url        string
	client     *http.Client
}

// NewMSG91Sender builds an MSG91 SMS sender.
func NewMSG91Sender(authKey, templateID, senderID string) *MSG91Sender {
	return &MSG91Sender{
		authKey:    authKey,
		templateID: templateID,
		senderID:   senderID,
		url:        msg91FlowURL,
		client:     &http.Client{Timeout: 10 * time.Second},
	}
}

// SendOTP sends the code using the configured flow/template. The template must
// define an `otp` variable.
func (m *MSG91Sender) SendOTP(ctx context.Context, phone, code string) error {
	// MSG91 expects the number without a leading '+'.
	recipient := strings.TrimPrefix(phone, "+")
	body, err := json.Marshal(msg91Request{
		TemplateID: m.templateID,
		SenderID:   m.senderID,
		Recipients: []msg91Recipient{{Mobiles: recipient, OTP: code}},
	})
	if err != nil {
		return fmt.Errorf("msg91: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("msg91: request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("authkey", m.authKey)
	resp, err := m.client.Do(req)
	if err != nil {
		return fmt.Errorf("msg91: send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<12))
		return fmt.Errorf("msg91: status %d: %s", resp.StatusCode, string(b))
	}
	return nil
}

type msg91Request struct {
	TemplateID string           `json:"template_id"`
	SenderID   string           `json:"sender,omitempty"`
	Recipients []msg91Recipient `json:"recipients"`
}

type msg91Recipient struct {
	Mobiles string `json:"mobiles"`
	OTP     string `json:"otp"`
}
