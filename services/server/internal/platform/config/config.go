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

	SMSProvider     string // mock | msg91
	MSG91AuthKey    string
	MSG91TemplateID string
	MSG91SenderID   string

	// Push (FCM). Provider mock until credentials are supplied.
	PushProvider       string // mock | fcm
	FCMProjectID       string
	FCMCredentialsJSON string // service-account JSON (inline) or...
	FCMCredentialsFile string // ...path to the service-account JSON file

	// Admin plane (monitoring dashboard).
	AdminJWTKey            string // signing key for admin tokens (falls back to JWTSigningKey)
	AdminBootstrapUser     string // if set with password, upserts this admin on boot
	AdminBootstrapPassword string

	// Analysis plane (call transcription ingest). Empty disables the ingest API.
	AnalysisIngestToken string

	// Safety / AI moderation. When OpenAIAPIKey is set the OpenAI scanner runs;
	// otherwise a rule-based fallback is used (dev/CI only).
	OpenAIAPIKey string
	OpenAIModel  string // default gpt-5-nano (cheapest current classification model)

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
		SMSProvider:         getEnv("SMS_PROVIDER", "mock"),
		MSG91AuthKey:        getEnv("MSG91_AUTH_KEY", ""),
		MSG91TemplateID:     getEnv("MSG91_TEMPLATE_ID", ""),
		MSG91SenderID:       getEnv("MSG91_SENDER_ID", ""),
		PushProvider:        getEnv("PUSH_PROVIDER", "mock"),
		FCMProjectID:        getEnv("FCM_PROJECT_ID", ""),
		FCMCredentialsJSON:  getEnv("FCM_CREDENTIALS_JSON", ""),
		FCMCredentialsFile:  getEnv("FCM_CREDENTIALS_FILE", ""),

		AdminJWTKey:            getEnv("ADMIN_JWT_KEY", ""),
		AdminBootstrapUser:     getEnv("ADMIN_BOOTSTRAP_USER", ""),
		AdminBootstrapPassword: getEnv("ADMIN_BOOTSTRAP_PASSWORD", ""),

		AnalysisIngestToken: getEnv("ANALYSIS_INGEST_TOKEN", ""),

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
