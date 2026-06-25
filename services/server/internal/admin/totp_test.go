package admin

import (
	"testing"
	"time"
)

func TestTOTP_RoundTrip(t *testing.T) {
	secret, err := newTOTPSecret()
	if err != nil {
		t.Fatalf("newTOTPSecret: %v", err)
	}
	code, err := totpCode(secret, time.Now())
	if err != nil {
		t.Fatalf("totpCode: %v", err)
	}
	if len(code) != totpDigits {
		t.Fatalf("code len = %d, want %d", len(code), totpDigits)
	}
	if !verifyTOTP(secret, code) {
		t.Errorf("verifyTOTP rejected a freshly generated code")
	}
	if verifyTOTP(secret, "000000") && code != "000000" {
		t.Errorf("verifyTOTP accepted an obviously wrong code")
	}
	if verifyTOTP(secret, "12345") {
		t.Errorf("verifyTOTP accepted a malformed (short) code")
	}
}

func TestTOTP_SkewWindow(t *testing.T) {
	secret, _ := newTOTPSecret()
	// A code generated one step in the past must still verify.
	past, err := totpCode(secret, time.Now().Add(-totpPeriod))
	if err != nil {
		t.Fatalf("totpCode: %v", err)
	}
	if !verifyTOTP(secret, past) {
		t.Errorf("verifyTOTP rejected a code from the previous 30s step")
	}
}

func TestRateLimiter(t *testing.T) {
	l := &rateLimiter{hits: map[string][]time.Time{}, max: 3, window: time.Minute}
	for i := 0; i < 3; i++ {
		if !l.allow("1.2.3.4") {
			t.Fatalf("attempt %d should be allowed", i)
		}
	}
	if l.allow("1.2.3.4") {
		t.Errorf("4th attempt should be rate-limited")
	}
	if !l.allow("5.6.7.8") {
		t.Errorf("a different IP should not be limited")
	}
}
