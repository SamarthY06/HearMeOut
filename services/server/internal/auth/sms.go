package auth

import (
	"context"
	"log/slog"
)

// SMSSender delivers OTP codes. Implementations: mock (dev), MSG91/Twilio (prod).
type SMSSender interface {
	SendOTP(ctx context.Context, phone, code string) error
}

// MockSMSSender logs the OTP instead of sending it. Dev/test only.
type MockSMSSender struct {
	Logger *slog.Logger
	// LastCode records the most recently "sent" code for assertions in tests.
	LastCode map[string]string
}

// NewMockSMSSender builds a mock sender.
func NewMockSMSSender(logger *slog.Logger) *MockSMSSender {
	return &MockSMSSender{Logger: logger, LastCode: make(map[string]string)}
}

// SendOTP records and logs the code.
func (m *MockSMSSender) SendOTP(_ context.Context, phone, code string) error {
	m.LastCode[phone] = code
	if m.Logger != nil {
		m.Logger.Info("mock OTP sent", "phone", phone, "code", code)
	}
	return nil
}
