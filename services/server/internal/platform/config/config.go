// Package config loads service configuration from the environment (12-factor).
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime configuration for the server.
type Config struct {
	Env             string        // dev | staging | prod
	HTTPAddr        string        // e.g. ":8080"
	ShutdownTimeout time.Duration // graceful shutdown budget

	DatabaseURL string
	RedisAddr   string

	// Postgres pool sizing (pgxpool). DBMaxConns is per server process: keep
	// DBMaxConns x server replicas + other DB clients (notifier, migrate,
	// analysis) under Postgres max_connections (100 by default).
	DBMaxConns        int           // DB_MAX_CONNS, default 40
	DBMinConns        int           // DB_MIN_CONNS, default 2 (warm connections)
	DBMaxConnLifetime time.Duration // DB_MAX_CONN_LIFETIME, default 30m (recycle)
	DBMaxConnIdle     time.Duration // DB_MAX_CONN_IDLE, default 5m

	// PushMaxInFlight bounds concurrent push fan-outs (FCM/APNs HTTP work) in
	// the Pusher; excess pushes are shed (best-effort). PUSH_MAX_IN_FLIGHT, default 64.
	PushMaxInFlight int

	// Secrets (never logged).
	JWTSigningKey   string
	PhoneHMACSecret string

	// Realtime / media (used in later milestones).
	CentrifugoAPIURL    string
	CentrifugoAPIKey    string
	CentrifugoTokenHMAC string
	LiveKitURL          string
	LiveKitAPIKey       string
	LiveKitAPISecret    string
	TURNSharedSecret    string
	TURNHost            string
	SessionFeePaise     int
	GhostWindowSec      int
	PresenceTTLSec      int
	// Hybrid wave matcher: escalating fan-out sizes, per-wave window, and the
	// softmax temperature for weighted-random candidate sampling.
	MatchWaveSizes     []int
	MatchWaveWindowSec int
	MatchTemperature   float64
	// MaxConcurrentChats caps how many active CHAT threads a listener can hold
	// while staying matchable (they can be on only one call at a time).
	MaxConcurrentChats int
	// ModerationWorkers is the worker count for EACH async moderation pool (chat
	// and transcript). Each worker scans one message at a time, so a pool
	// sustains about ModerationWorkers / scan_latency scans per second. Size it as
	// workers >= peak_msgs_per_sec x p95_scan_latency_sec, with headroom:
	// e.g. 4 msgs/s peak x ~1.5s LLM scan = 6, so the default is 8 (about 5 scans/s
	// at 1.5s). Workers are cheap goroutines blocked on I/O; the real limit is
	// the moderation provider's rate/concurrency, so raise via MODERATION_WORKERS
	// only as far as the provider allows. A self-hosted CPU LLM (tens of seconds
	// per scan) needs a proportionally larger value or a faster provider.
	ModerationWorkers   int
	RateLimitPerMin     int
	RateLimitAuthPerMin int
	TrustProxy          bool
	MetricsToken        string
	AIEnabled           bool
	AIRatePaisePerMin   int
	AIMinStartPaise     int // wallet floor required to START an AI session (Rs 50 default)
	AIModel             string
	AgentInternalToken  string // shared bearer for the AI agent's context/memory calls
	WaitlistEnabled     bool
	DevEndpoints        bool
	// TestEmails are provider emails granted a demo wallet balance on login, so QA
	// can exercise paid calling/AI without real payments. Empty = disabled (prod
	// default). Safe by construction: only these exact emails are ever credited.
	TestEmails      []string
	TestWalletPaise int // seed amount in paise (default ₹5000)

	// Social sign-in (Google / Apple) — the identity providers.
	GoogleWebClientID  string // OAuth Web client id; the ID-token audience for all platforms
	AppleBundleID      string // app bundle id; the Sign in with Apple token audience
	PhoneRegion        string // default region for phone parsing (e.g. "IN")
	DevLoginEnabled    bool   // email-only login backdoor for demos/QA; MUST be off for public launch
	ListenerAutoVerify bool   // auto-approve listener identity submissions (QA); MUST be off for public launch

	// Welcome email (Resend). Empty API key => mock/log mailer.
	ResendAPIKey       string
	EmailFrom          string // e.g. `HearMeOut <hello@hearmeout.me>`
	RazorpayKeyID      string
	RazorpayKeySecret  string
	RazorpayWebhookSec string
	RazorpayBaseURL    string

	// Push (FCM). Provider mock until credentials are supplied.
	PushProvider       string // mock | fcm
	FCMProjectID       string
	FCMCredentialsJSON string // service-account JSON (inline) or...
	FCMCredentialsFile string // ...path to the service-account JSON file

	// Push (APNs, iOS). Token-based .p8 auth. When APNSKeyFile + APNSKeyID +
	// APNSTeamID are all set alongside FCM, both platforms send. Absent => FCM only.
	APNSKeyFile    string // path to the .p8 signing key (e.g. /secrets/apns-key.p8)
	APNSKeyID      string // the key's Key ID
	APNSTeamID     string // Apple Developer Team ID
	APNSTopic      string // APNs topic = app bundle id (default me.hearmeout.app)
	APNSProduction bool   // true => api.push.apple.com, false => sandbox host

	// Admin plane (monitoring dashboard).
	AdminJWTKey            string // signing key for admin tokens (falls back to JWTSigningKey)
	AdminBootstrapUser     string // if set with password, upserts this admin on boot
	AdminBootstrapPassword string
	// AdminEmails is the allowlist of Google accounts permitted to sign in to the
	// operator console via POST /v1/admin/auth/google. Empty = Google admin login
	// is closed (never fails open).
	AdminEmails []string

	// Analysis plane (call transcription ingest + self-hosted moderation).
	AnalysisIngestToken string
	AnalysisURL         string // base URL of the analysis service (moderation)
	AnalysisTimeoutSec  int    // HTTP timeout for /moderate (LLM is slow on CPU)

	// Safety / AI moderation provider: "local" (self-hosted analysis service),
	// "openai", or "" (auto: openai if key set, else rule fallback).
	SafetyProvider string
	OpenAIAPIKey   string
	OpenAIModel    string // default gpt-5-nano (cheapest current classification model)

	// Conversation encryption at rest. Base64-encoded 32-byte key. Empty stores
	// plaintext (dev only); required in non-dev environments.
	ConversationEncryptionKey string
	ConversationKeyID         string

	// Object storage (MinIO/S3) for identity-verification selfies. Empty
	// S3Endpoint disables the verification upload path (dev without MinIO).
	S3Endpoint       string // server -> MinIO (e.g. minio:9000)
	S3PublicEndpoint string // operator browser -> MinIO (e.g. localhost:9000)
	S3AccessKey      string
	S3SecretKey      string
	S3Bucket         string
	S3UseSSL         bool
}

// Load reads configuration from the environment, applying defaults, and
// validates required fields for the given environment.
func Load() (*Config, error) {
	c := &Config{
		Env:                 getEnv("ENV", "dev"),
		HTTPAddr:            getEnv("HTTP_ADDR", ":8080"),
		ShutdownTimeout:     getDuration("SHUTDOWN_TIMEOUT", 15*time.Second),
		DatabaseURL:         getEnv("DATABASE_URL", ""),
		RedisAddr:           getEnv("REDIS_ADDR", "localhost:6379"),
		JWTSigningKey:       getEnv("JWT_SIGNING_KEY", ""),
		PhoneHMACSecret:     getEnv("PHONE_HMAC_SECRET", ""),
		CentrifugoAPIURL:    getEnv("CENTRIFUGO_API_URL", ""),
		CentrifugoAPIKey:    getEnv("CENTRIFUGO_API_KEY", ""),
		CentrifugoTokenHMAC: getEnv("CENTRIFUGO_TOKEN_HMAC", ""),
		LiveKitURL:          getEnv("LIVEKIT_URL", ""),
		LiveKitAPIKey:       getEnv("LIVEKIT_API_KEY", ""),
		LiveKitAPISecret:    getEnv("LIVEKIT_API_SECRET", ""),
		TURNSharedSecret:    getEnv("TURN_SHARED_SECRET", ""),
		TURNHost:            getEnv("TURN_HOST", ""),
		SessionFeePaise:     getInt("SESSION_FEE_PAISE", 5000),
		GhostWindowSec:      getInt("SESSION_GHOST_WINDOW_SEC", 45),
		PresenceTTLSec:      getInt("PRESENCE_TTL_SEC", 45),
		MatchWaveSizes:      getIntCSV("MATCH_WAVE_SIZES", []int{5, 10, 20}),
		MatchWaveWindowSec:  getInt("MATCH_WAVE_WINDOW_SEC", 3),
		MatchTemperature:    getFloat("MATCH_TEMPERATURE", 0.15),
		MaxConcurrentChats:  getInt("MAX_CONCURRENT_CHATS", 3),
		ModerationWorkers:   getInt("MODERATION_WORKERS", 8),
		DBMaxConns:          getInt("DB_MAX_CONNS", 40),
		DBMinConns:          getInt("DB_MIN_CONNS", 2),
		DBMaxConnLifetime:   getDuration("DB_MAX_CONN_LIFETIME", 30*time.Minute),
		DBMaxConnIdle:       getDuration("DB_MAX_CONN_IDLE", 5*time.Minute),
		PushMaxInFlight:     getInt("PUSH_MAX_IN_FLIGHT", 64),
		RateLimitPerMin:     getInt("RATE_LIMIT_PER_MIN", 120),
		RateLimitAuthPerMin: getInt("RATE_LIMIT_AUTH_PER_MIN", 20),
		TrustProxy:          getEnv("TRUST_PROXY", "false") == "true",
		MetricsToken:        getEnv("METRICS_TOKEN", ""),
		AIEnabled:           getEnv("AI_ENABLED", "false") == "true",
		AIRatePaisePerMin:   getInt("AI_RATE_PAISE_PER_MIN", 1000),
		AIMinStartPaise:     getInt("AI_MIN_START_PAISE", 5000),
		AIModel:             getEnv("AI_MODEL", "gpt-realtime-mini"),
		AgentInternalToken:  getEnv("AGENT_INTERNAL_TOKEN", ""),
		WaitlistEnabled:     getEnv("WAITLIST_ENABLED", "false") == "true",
		DevEndpoints:        getEnv("DEV_ENDPOINTS_ENABLED", "false") == "true",
		TestEmails:          getCSV("TEST_EMAILS"),
		TestWalletPaise:     getInt("TEST_WALLET_PAISE", 500000),
		GoogleWebClientID:   getEnv("GOOGLE_WEB_CLIENT_ID", ""),
		AppleBundleID:       getEnv("APPLE_BUNDLE_ID", "me.hearmeout.app"),
		PhoneRegion:         getEnv("PHONE_REGION", "IN"),
		DevLoginEnabled:     getEnv("DEV_LOGIN_ENABLED", "false") == "true",
		ListenerAutoVerify:  getEnv("LISTENER_AUTO_VERIFY", "false") == "true",
		ResendAPIKey:        getEnv("RESEND_API_KEY", ""),
		EmailFrom:           getEnv("EMAIL_FROM", "HearMeOut <hello@hearmeout.me>"),
		RazorpayKeyID:       getEnv("RAZORPAY_KEY_ID", ""),
		RazorpayKeySecret:   getEnv("RAZORPAY_KEY_SECRET", ""),
		RazorpayWebhookSec:  getEnv("RAZORPAY_WEBHOOK_SECRET", ""),
		RazorpayBaseURL:     getEnv("RAZORPAY_BASE_URL", ""),
		PushProvider:        getEnv("PUSH_PROVIDER", "mock"),
		FCMProjectID:        getEnv("FCM_PROJECT_ID", ""),
		FCMCredentialsJSON:  getEnv("FCM_CREDENTIALS_JSON", ""),
		FCMCredentialsFile:  getEnv("FCM_CREDENTIALS_FILE", ""),
		APNSKeyFile:         getEnv("APNS_KEY_FILE", ""),
		APNSKeyID:           getEnv("APNS_KEY_ID", ""),
		APNSTeamID:          getEnv("APNS_TEAM_ID", ""),
		APNSTopic:           getEnv("APNS_TOPIC", "me.hearmeout.app"),
		APNSProduction:      getEnv("APNS_PRODUCTION", "true") == "true",

		AdminJWTKey:            getEnv("ADMIN_JWT_KEY", ""),
		AdminBootstrapUser:     getEnv("ADMIN_BOOTSTRAP_USER", ""),
		AdminBootstrapPassword: getEnv("ADMIN_BOOTSTRAP_PASSWORD", ""),
		AdminEmails:            getCSV("ADMIN_EMAILS"),

		AnalysisIngestToken: getEnv("ANALYSIS_INGEST_TOKEN", ""),
		AnalysisURL:         getEnv("ANALYSIS_URL", "http://analysis:8090"),
		AnalysisTimeoutSec:  getInt("ANALYSIS_TIMEOUT_SEC", 30),
		SafetyProvider:      getEnv("SAFETY_PROVIDER", ""),

		OpenAIAPIKey: getEnv("OPENAI_API_KEY", ""),
		OpenAIModel:  getEnv("OPENAI_MODEL", "gpt-5-nano"),

		ConversationEncryptionKey: getEnv("CONVERSATION_ENCRYPTION_KEY", ""),
		ConversationKeyID:         getEnv("CONVERSATION_KEY_ID", "k1"),

		S3Endpoint:       getEnv("S3_ENDPOINT", ""),
		S3PublicEndpoint: getEnv("S3_PUBLIC_ENDPOINT", ""),
		S3AccessKey:      getEnv("S3_ACCESS_KEY", ""),
		S3SecretKey:      getEnv("S3_SECRET_KEY", ""),
		S3Bucket:         getEnv("S3_BUCKET", "hmo-verifications"),
		S3UseSSL:         getEnv("S3_USE_SSL", "false") == "true",
	}
	if c.AdminJWTKey == "" {
		c.AdminJWTKey = c.JWTSigningKey
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// IsProd reports whether the service runs in the production environment.
func (c *Config) IsProd() bool { return c.Env == "prod" }

func (c *Config) validate() error {
	var missing []string
	// In non-dev environments, secrets are mandatory.
	if c.Env != "dev" {
		if c.JWTSigningKey == "" {
			missing = append(missing, "JWT_SIGNING_KEY")
		}
		if c.PhoneHMACSecret == "" {
			missing = append(missing, "PHONE_HMAC_SECRET")
		}
		if c.DatabaseURL == "" {
			missing = append(missing, "DATABASE_URL")
		}
		if c.ConversationEncryptionKey == "" {
			missing = append(missing, "CONVERSATION_ENCRYPTION_KEY")
		}
		if c.OpenAIAPIKey == "" {
			missing = append(missing, "OPENAI_API_KEY")
		}
	}
	if c.HTTPAddr == "" {
		missing = append(missing, "HTTP_ADDR")
	}
	if len(missing) > 0 {
		return fmt.Errorf("config: missing required env vars: %s", strings.Join(missing, ", "))
	}
	return nil
}

func getEnv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getDuration(key string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

// getInt is retained for later numeric config; keep it tested-by-use.
func getInt(key string, def int) int { //nolint:unused
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// getFloat parses a float env var, falling back to def on absence/parse error.
func getFloat(key string, def float64) float64 {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

// getIntCSV parses a comma-separated list of ints (e.g. "5,10,20"), falling back
// to def when unset or when no valid positive integer is present.
func getIntCSV(key string, def []int) []int {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	var out []int
	for _, part := range strings.Split(v, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return def
	}
	return out
}

// getCSV parses a comma-separated env var into a trimmed, non-empty slice.
func getCSV(key string) []string {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}
