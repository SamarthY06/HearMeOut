package config

import (
	"testing"
	"time"
)

func TestLoad_DevDefaults(t *testing.T) {
	t.Setenv("ENV", "dev")
	// ensure no leakage of required prod vars from the host
	t.Setenv("HTTP_ADDR", "")
	c, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if c.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr default = %q, want :8080", c.HTTPAddr)
	}
	if c.SMSProvider != "mock" {
		t.Errorf("SMSProvider default = %q, want mock", c.SMSProvider)
	}
	if c.IsProd() {
		t.Errorf("IsProd() = true, want false for dev")
	}
}

func TestLoad_ProdRequiresSecrets(t *testing.T) {
	t.Setenv("ENV", "prod")
	t.Setenv("JWT_SIGNING_KEY", "")
	t.Setenv("PHONE_HMAC_SECRET", "")
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("Load() in prod with no secrets: expected error, got nil")
	}
}

func TestLoad_ProdWithSecrets(t *testing.T) {
	t.Setenv("ENV", "prod")
	t.Setenv("JWT_SIGNING_KEY", "k")
	t.Setenv("PHONE_HMAC_SECRET", "s")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("CONVERSATION_ENCRYPTION_KEY", "ZGV2b25seS1jb252ZXJzYXRpb24ta2V5LTMyYnl0ZXM=")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	c, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if !c.IsProd() {
		t.Error("IsProd() = false, want true")
	}
}

func TestGetDuration(t *testing.T) {
	t.Setenv("SHUTDOWN_TIMEOUT", "5s")
	if got := getDuration("SHUTDOWN_TIMEOUT", time.Second); got != 5*time.Second {
		t.Errorf("getDuration = %v, want 5s", got)
	}
	if got := getDuration("MISSING_DUR", 3*time.Second); got != 3*time.Second {
		t.Errorf("getDuration default = %v, want 3s", got)
	}
}
