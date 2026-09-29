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

func TestLoad_DBPoolAndWorkerDefaults(t *testing.T) {
	t.Setenv("ENV", "dev")
	for _, k := range []string{"DB_MAX_CONNS", "DB_MIN_CONNS", "DB_MAX_CONN_LIFETIME", "DB_MAX_CONN_IDLE", "PUSH_MAX_IN_FLIGHT", "MODERATION_WORKERS"} {
		t.Setenv(k, "")
	}
	c, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if c.DBMaxConns != 40 || c.DBMinConns != 2 {
		t.Errorf("DB conns = %d/%d, want 40/2", c.DBMaxConns, c.DBMinConns)
	}
	if c.DBMaxConnLifetime != 30*time.Minute || c.DBMaxConnIdle != 5*time.Minute {
		t.Errorf("DB lifetimes = %v/%v, want 30m/5m", c.DBMaxConnLifetime, c.DBMaxConnIdle)
	}
	if c.PushMaxInFlight != 64 {
		t.Errorf("PushMaxInFlight = %d, want 64", c.PushMaxInFlight)
	}
	if c.ModerationWorkers != 8 {
		t.Errorf("ModerationWorkers = %d, want 8", c.ModerationWorkers)
	}
}

func TestLoad_DBPoolOverrides(t *testing.T) {
	t.Setenv("ENV", "dev")
	t.Setenv("DB_MAX_CONNS", "25")
	t.Setenv("DB_MIN_CONNS", "5")
	t.Setenv("DB_MAX_CONN_LIFETIME", "1h")
	t.Setenv("DB_MAX_CONN_IDLE", "90s")
	t.Setenv("PUSH_MAX_IN_FLIGHT", "16")
	t.Setenv("MODERATION_WORKERS", "12")
	c, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if c.DBMaxConns != 25 || c.DBMinConns != 5 {
		t.Errorf("DB conns = %d/%d, want 25/5", c.DBMaxConns, c.DBMinConns)
	}
	if c.DBMaxConnLifetime != time.Hour || c.DBMaxConnIdle != 90*time.Second {
		t.Errorf("DB lifetimes = %v/%v, want 1h/90s", c.DBMaxConnLifetime, c.DBMaxConnIdle)
	}
	if c.PushMaxInFlight != 16 || c.ModerationWorkers != 12 {
		t.Errorf("push/mod = %d/%d, want 16/12", c.PushMaxInFlight, c.ModerationWorkers)
	}

	// Malformed values fall back to defaults rather than failing boot.
	t.Setenv("DB_MAX_CONNS", "lots")
	t.Setenv("DB_MAX_CONN_LIFETIME", "forever")
	c, err = Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if c.DBMaxConns != 40 || c.DBMaxConnLifetime != 30*time.Minute {
		t.Errorf("malformed fallback = %d/%v, want 40/30m", c.DBMaxConns, c.DBMaxConnLifetime)
	}
}
