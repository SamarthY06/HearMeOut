// Command server is the Hear Me Out modular-monolith backend entrypoint.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/admin"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/hearmeout/hearmeout/services/server/internal/calls"
	"github.com/hearmeout/hearmeout/services/server/internal/chatlog"
	hmocrypto "github.com/hearmeout/hearmeout/services/server/internal/crypto"
	"github.com/hearmeout/hearmeout/services/server/internal/devices"
	"github.com/hearmeout/hearmeout/services/server/internal/discovery"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/cache"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/config"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/db"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/events"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/httpserver"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/objectstore"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/observability"
	"github.com/hearmeout/hearmeout/services/server/internal/profile"
	"github.com/hearmeout/hearmeout/services/server/internal/push"
	"github.com/hearmeout/hearmeout/services/server/internal/realtime"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
	"github.com/hearmeout/hearmeout/services/server/internal/session"
	"github.com/hearmeout/hearmeout/services/server/internal/transcript"
	"github.com/hearmeout/hearmeout/services/server/internal/verification"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	logger := observability.NewLogger(cfg.Env)
	metrics := observability.NewMetrics()
	logger.Info("starting hearmeout server", "env", cfg.Env, "addr", cfg.HTTPAddr)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.New(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database connection failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	rdb, err := cache.New(ctx, cfg.RedisAddr)
	if err != nil {
		logger.Error("redis connection failed", "err", err)
		os.Exit(1)
	}
	defer rdb.Close()

	// --- modules ---
	var smsSender auth.SMSSender = auth.NewMockSMSSender(logger)
	if cfg.SMSProvider == "msg91" && cfg.MSG91AuthKey != "" {
		smsSender = auth.NewMSG91Sender(cfg.MSG91AuthKey, cfg.MSG91TemplateID, cfg.MSG91SenderID)
		logger.Info("sms provider", "provider", "msg91")
	}
	authSvc := auth.NewService(
		auth.NewRepo(pool.Pool),
		auth.NewOTPService(rdb.Client, smsSender),
		auth.NewTokenIssuer(cfg.JWTSigningKey),
		cfg.PhoneHMACSecret,
	)
	authHandler := auth.NewHandler(authSvc)
	authMW := authSvc.Middleware()

	ev := events.New(cfg.CentrifugoAPIURL, cfg.CentrifugoAPIKey)
	profileRepo := profile.NewRepo(pool.Pool)

	// Object storage for identity-verification selfies (optional in dev).
	var selfieStore *objectstore.Store
	if cfg.S3Endpoint != "" {
		selfieStore, err = objectstore.New(ctx, objectstore.Config{
			Endpoint:       cfg.S3Endpoint,
			PublicEndpoint: cfg.S3PublicEndpoint,
			AccessKey:      cfg.S3AccessKey,
			SecretKey:      cfg.S3SecretKey,
			Bucket:         cfg.S3Bucket,
			UseSSL:         cfg.S3UseSSL,
		})
		if err != nil {
			logger.Error("object storage init failed", "err", err)
			os.Exit(1)
		}
		logger.Info("object storage ready", "bucket", cfg.S3Bucket)
	} else {
		logger.Warn("object storage DISABLED (no S3_ENDPOINT) - selfie verification upload unavailable")
	}

	// Account-level identity verification. Auto-verify outside production so
	// local testing is not blocked; the gate still exercises the full path.
	verificationRepo := verification.NewRepo(pool.Pool)
	verifyGate := verification.RequireVerified(verificationRepo)
	var verificationStore verification.Store
	if selfieStore != nil {
		verificationStore = selfieStore
	}
	verificationHandler := verification.NewHandler(verificationRepo, verificationStore, authMW, cfg.Env != "prod")

	// Conversation encryption at rest. Empty key disables encryption (dev only);
	// config.validate() requires it outside dev.
	sealer, err := hmocrypto.NewSealer(cfg.ConversationEncryptionKey, cfg.ConversationKeyID)
	if err != nil {
		logger.Error("conversation encryption key invalid", "err", err)
		os.Exit(1)
	}
	if sealer == nil {
		logger.Warn("conversation encryption DISABLED (no CONVERSATION_ENCRYPTION_KEY) - dev only")
	}

	// Safety scanner: OpenAI when a key is present, else the rule-based fallback.
	var safetyScanner safety.Scanner
	if cfg.OpenAIAPIKey != "" {
		safetyScanner = safety.NewOpenAIScanner(cfg.OpenAIAPIKey, cfg.OpenAIModel)
		logger.Info("safety scanner", "provider", "openai", "model", cfg.OpenAIModel)
	} else {
		safetyScanner = safety.NewRuleScanner()
		logger.Warn("safety scanner using RULE FALLBACK (no OPENAI_API_KEY) - dev only")
	}
	safetyRepo := safety.NewRepo(pool.Pool)

	sessionRepo := session.NewRepo(pool.Pool)
	matcher := session.NewMatcher(rdb.Client)
	sessionSvc := session.NewService(sessionRepo, matcher, profileRepo, ev)
	sessionHandler := session.NewHandler(sessionSvc, authMW, verifyGate, profileRepo)
	// Background dispatch sweeper: reassign timed-out offers and fail requests
	// that exhaust their deadline.
	go sessionSvc.RunSweeper(context.Background(), 3*time.Second)

	// Auto-verify new listeners outside production for easy testing.
	profileHandler := profile.NewHandler(profileRepo, authMW, cfg.Env != "prod")

	discoveryHandler := discovery.NewHandler(discovery.NewRepo(pool.Pool), matcher, authMW, verifyGate, true)

	membership := realtime.MembershipFunc(func(ctx context.Context, id uuid.UUID) (uuid.UUID, uuid.UUID, error) {
		s, err := sessionRepo.Get(ctx, id)
		if errors.Is(err, session.ErrSessionNotFound) {
			return uuid.Nil, uuid.Nil, realtime.ErrSessionNotFound
		}
		if err != nil {
			return uuid.Nil, uuid.Nil, err
		}
		return s.SeekerID, s.ListenerID, nil
	})
	realtimeSvc := realtime.NewService(
		realtime.NewTokenMinter(cfg.CentrifugoTokenHMAC),
		realtime.NewChatStore(rdb.Client),
		ev,
		membership,
	)
	// Durably persist chat (encrypted) to Postgres; scan + auto-disconnect via
	// the safety pipeline.
	chatRepo := chatlog.NewRepo(pool.Pool, sealer)
	realtimeSvc.SetPersister(chatlog.NewSink(chatRepo, safetyRepo))
	realtimeSvc.SetSafety(safetyScanner, sessionSvc, logger)
	realtimeHandler := realtime.NewHandler(realtimeSvc, authMW)

	callLookup := calls.SessionLookupFunc(func(ctx context.Context, id uuid.UUID) (calls.SessionInfo, error) {
		s, err := sessionRepo.Get(ctx, id)
		if errors.Is(err, session.ErrSessionNotFound) {
			return calls.SessionInfo{}, calls.ErrSessionNotFound
		}
		if err != nil {
			return calls.SessionInfo{}, err
		}
		return calls.SessionInfo{Seeker: s.SeekerID, Listener: s.ListenerID, Mode: s.Mode, Status: s.Status}, nil
	})
	devicesRepo := devices.NewRepo(pool.Pool)
	devicesHandler := devices.NewHandler(devicesRepo, authMW)

	var pushSender push.Sender = push.NewMockSender(logger)
	if cfg.PushProvider == "fcm" {
		creds := []byte(cfg.FCMCredentialsJSON)
		if len(creds) == 0 && cfg.FCMCredentialsFile != "" {
			b, rerr := os.ReadFile(cfg.FCMCredentialsFile)
			if rerr != nil {
				logger.Error("fcm credentials file read failed", "err", rerr)
				os.Exit(1)
			}
			creds = b
		}
		fcm, ferr := push.NewFCMSender(ctx, creds, cfg.FCMProjectID)
		if ferr != nil {
			logger.Error("fcm sender init failed", "err", ferr)
			os.Exit(1)
		}
		pushSender = fcm
		logger.Info("push provider", "provider", "fcm")
	}
	pusher := push.NewPusher(devicesRepo, pushSender, logger)

	callsSvc := calls.NewService(
		calls.NewLiveKitMinter(cfg.LiveKitAPIKey, cfg.LiveKitAPISecret),
		cfg.LiveKitURL, cfg.TURNHost, cfg.TURNSharedSecret,
		callLookup, ev, pusher,
	)
	callsHandler := calls.NewHandler(callsSvc, authMW)
	callTelemetry := calls.NewTelemetry(callLookup, rdb.Client, metrics, authMW)

	// Analysis plane: persist call transcripts + moderate them (same scanner as
	// chat). The Python analysis worker posts segments to the internal ingest API.
	transcriptRepo := transcript.NewRepo(pool.Pool, sealer)
	transcriptSvc := transcript.NewService(transcriptRepo, safetyScanner, safetyRepo, ev, sessionSvc)
	transcriptHandler := transcript.NewHandler(transcriptSvc, cfg.AnalysisIngestToken)
	if cfg.AnalysisIngestToken != "" {
		logger.Info("transcription ingest enabled")
	}

	// Admin monitoring plane (separate bcrypt + admin JWT auth, no PII exposed).
	var adminSelfies admin.SelfieStore
	if selfieStore != nil {
		adminSelfies = selfieStore
	}
	adminRepo := admin.NewRepo(pool.Pool, chatRepo, transcriptRepo, safetyRepo, matcher, adminSelfies)
	if cfg.AdminBootstrapUser != "" && cfg.AdminBootstrapPassword != "" {
		if err := adminRepo.EnsureAdmin(ctx, cfg.AdminBootstrapUser, cfg.AdminBootstrapPassword); err != nil {
			logger.Error("admin bootstrap failed", "err", err)
		} else {
			logger.Info("admin bootstrapped", "user", cfg.AdminBootstrapUser)
		}
	}
	adminHandler := admin.NewHandler(adminRepo, admin.NewTokenIssuer(cfg.AdminJWTKey))

	srv := httpserver.New(httpserver.Options{
		Addr:            cfg.HTTPAddr,
		Logger:          logger,
		Metrics:         metrics,
		ShutdownTimeout: cfg.ShutdownTimeout,
		ReadinessChecks: map[string]httpserver.ReadinessCheck{
			"postgres": pool.HealthCheck,
			"redis":    rdb.HealthCheck,
		},
		Register: func(mux *http.ServeMux) {
			authHandler.RegisterRoutes(mux)
			sessionHandler.RegisterRoutes(mux)
			profileHandler.RegisterRoutes(mux)
			verificationHandler.RegisterRoutes(mux)
			discoveryHandler.RegisterRoutes(mux)
			realtimeHandler.RegisterRoutes(mux)
			callsHandler.RegisterRoutes(mux)
			callTelemetry.RegisterRoutes(mux)
			devicesHandler.RegisterRoutes(mux)
			adminHandler.RegisterRoutes(mux)
			transcriptHandler.RegisterRoutes(mux)
		},
	})

	if err := srv.Start(ctx); err != nil {
		logger.Error("server exited with error", "err", err)
		os.Exit(1)
	}
	logger.Info("server stopped cleanly")
}
