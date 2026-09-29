// Command server is the Hear Me Out modular-monolith backend entrypoint.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/admin"
	"github.com/hearmeout/hearmeout/services/server/internal/aicompanion"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/hearmeout/hearmeout/services/server/internal/auth/social"
	"github.com/hearmeout/hearmeout/services/server/internal/calls"
	"github.com/hearmeout/hearmeout/services/server/internal/chatlog"
	hmocrypto "github.com/hearmeout/hearmeout/services/server/internal/crypto"
	"github.com/hearmeout/hearmeout/services/server/internal/devices"
	"github.com/hearmeout/hearmeout/services/server/internal/discovery"
	"github.com/hearmeout/hearmeout/services/server/internal/email"
	"github.com/hearmeout/hearmeout/services/server/internal/payments"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/cache"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/config"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/db"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/events"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/httpserver"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/objectstore"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/observability"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/queue"
	"github.com/hearmeout/hearmeout/services/server/internal/profile"
	"github.com/hearmeout/hearmeout/services/server/internal/push"
	"github.com/hearmeout/hearmeout/services/server/internal/realtime"
	"github.com/hearmeout/hearmeout/services/server/internal/reports"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
	"github.com/hearmeout/hearmeout/services/server/internal/schedule"
	"github.com/hearmeout/hearmeout/services/server/internal/session"
	"github.com/hearmeout/hearmeout/services/server/internal/settings"
	"github.com/hearmeout/hearmeout/services/server/internal/transcript"
	"github.com/hearmeout/hearmeout/services/server/internal/verification"
	"github.com/hearmeout/hearmeout/services/server/internal/waitlist"
	"github.com/hearmeout/hearmeout/services/server/internal/wallet"
	"github.com/redis/go-redis/v9"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	startedAt := time.Now()
	logger := observability.NewLogger(cfg.Env)
	// Route package-level slog.* calls through the same ring-buffered handler so
	// the admin System page sees warnings/errors from every code path, not just
	// those using the injected logger.
	slog.SetDefault(logger)
	metrics := observability.NewMetrics()
	logger.Info("starting hearmeout server", "env", cfg.Env, "addr", cfg.HTTPAddr)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Background loops (sweeper, workers, moderation pools) run on bgCtx, which
	// is cancelled only AFTER srv.Start returns, i.e. after the HTTP server has
	// drained in-flight requests on SIGINT/SIGTERM. Requests finishing during
	// the drain can still rely on the sweeper and queue consumers; bgWG then
	// lets the loops exit before the deferred pool/redis Close.
	bgCtx, cancelBg := context.WithCancel(context.Background())
	defer cancelBg()
	var bgWG sync.WaitGroup
	background := func(name string, fn func(context.Context)) {
		bgWG.Go(func() { superviseLoop(bgCtx, name, logger, fn) })
	}

	pool, err := db.NewWithOptions(ctx, cfg.DatabaseURL, db.PoolOptions{
		MaxConns:        clampInt32(cfg.DBMaxConns),
		MinConns:        clampInt32(cfg.DBMinConns),
		MaxConnLifetime: cfg.DBMaxConnLifetime,
		MaxConnIdleTime: cfg.DBMaxConnIdle,
	})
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
	// Dedicated Redis client for the moderation stream queues. Every queue
	// worker parks a connection in a blocking XREADGROUP (up to 2s per loop), so
	// 2 pools x ModerationWorkers would otherwise pin most of the shared client's
	// pool (go-redis default 10 x GOMAXPROCS, ~20 on a 2 vCPU host) and starve
	// the hot path (rate limiter, presence, matching). Sized for one conn per
	// worker plus headroom for enqueues from request handlers.
	queueRDB := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, PoolSize: 2*cfg.ModerationWorkers + 16})
	defer queueRDB.Close()

	// --- modules ---
	authSvc := auth.NewService(
		auth.NewRepo(pool.Pool),
		auth.NewTokenIssuer(cfg.JWTSigningKey),
		cfg.PhoneHMACSecret,
	)
	// Social sign-in (identity) — Google always, Apple for iOS. Either is disabled
	// if its audience isn't configured.
	var googleVerifier, appleVerifier social.Verifier
	if cfg.GoogleWebClientID != "" {
		googleVerifier = social.NewGoogleVerifier(cfg.GoogleWebClientID)
		logger.Info("google sign-in enabled")
	}
	if cfg.AppleBundleID != "" {
		appleVerifier = social.NewAppleVerifier(cfg.AppleBundleID)
		logger.Info("apple sign-in enabled", "bundle", cfg.AppleBundleID)
	}
	authSvc.SetSocialVerifiers(googleVerifier, appleVerifier)
	// Phone-number validation (format/plausibility; HLR lookup nil = off).
	authSvc.SetPhoneValidator(auth.NewPhoneValidator(cfg.PhoneRegion, nil))
	// Welcome email: Resend in prod, logging mock otherwise.
	var welcomeMailer email.Mailer = email.LogMailer{Log: logger}
	if cfg.ResendAPIKey != "" {
		welcomeMailer = email.NewResendMailer(cfg.ResendAPIKey, cfg.EmailFrom)
		logger.Info("welcome email enabled", "provider", "resend")
	}
	authSvc.SetMailer(welcomeMailer)
	authHandler := auth.NewHandler(authSvc)
	if cfg.DevLoginEnabled {
		authHandler.SetDevLogin(true)
		logger.Warn("DEV LOGIN ENABLED - email-only backdoor is live; remove DEV_LOGIN_ENABLED before public launch")
	}
	authMW := authSvc.Middleware()

	ev := events.New(cfg.CentrifugoAPIURL, cfg.CentrifugoAPIKey)
	profileRepo := profile.NewRepo(pool.Pool)
	// Shared account repo for per-role agreement consent lookups (accounts table).
	accountRepo := auth.NewRepo(pool.Pool)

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

	// Asymmetric verification:
	//   LISTENERS (go online) -> strong identity verification (selfie/liveness +
	//   social), reviewed in the admin plane. verifyGate enforces it.
	//   SEEKERS (search/browse) -> light "phone + email" (keeps anonymity).
	//   emailGate enforces a confirmed email.
	verificationRepo := verification.NewRepo(pool.Pool)
	verifyGate := verification.RequireVerified(verificationRepo)
	var verificationStore verification.Store
	if selfieStore != nil {
		verificationStore = selfieStore
	}
	verificationHandler := verification.NewHandler(verificationRepo, verificationStore, authMW, cfg.Env != "prod" || cfg.ListenerAutoVerify)

	emailSvc := verification.NewEmailService(pool.Pool, rdb.Client, logger, verification.MockEmailSender{Log: logger}, cfg.Env != "prod")
	emailHandler := verification.NewEmailHandler(emailSvc, authMW)
	emailGate := verification.RequireEmail(emailSvc)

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

	// Safety scanner provider. "local" = self-hosted analysis service (private,
	// no third-party API), falling back to rules if it's unreachable. Otherwise
	// OpenAI when a key is present, else the rule-based fallback.
	var safetyScanner safety.Scanner
	switch {
	case cfg.SafetyProvider == "local":
		safetyScanner = safety.NewLocalScanner(cfg.AnalysisURL, cfg.AnalysisIngestToken, safety.NewRuleScanner(), logger, time.Duration(cfg.AnalysisTimeoutSec)*time.Second)
		logger.Info("safety scanner", "provider", "local", "url", cfg.AnalysisURL)
	case cfg.SafetyProvider == "openai" || (cfg.SafetyProvider == "" && cfg.OpenAIAPIKey != ""):
		safetyScanner = safety.NewOpenAIScanner(cfg.OpenAIAPIKey, cfg.OpenAIModel)
		logger.Info("safety scanner", "provider", "openai", "model", cfg.OpenAIModel)
	default:
		safetyScanner = safety.NewRuleScanner()
		logger.Warn("safety scanner using RULE FALLBACK - dev only")
	}
	safetyRepo := safety.NewRepo(pool.Pool)

	sessionRepo := session.NewRepo(pool.Pool)
	matcher := session.NewMatcher(rdb.Client)
	sessionSvc := session.NewService(sessionRepo, matcher, profileRepo, ev)
	sessionSvc.SetWaveConfig(cfg.MatchWaveSizes, cfg.MatchWaveWindowSec, cfg.MatchTemperature)
	sessionSvc.SetMaxConcurrentChats(cfg.MaxConcurrentChats)
	sessionHandler := session.NewHandler(sessionSvc, authMW, verifyGate, emailGate, profileRepo)
	// Wallet escrow: hold the session fee at request, settle to the listener on
	// end, release on no-match/cancel.
	walletRepo := wallet.NewRepo(pool.Pool)
	// Demo-wallet seeding for allowlisted test emails (QA calling/AI without real
	// payments). Only wired when TEST_EMAILS is configured; safe on prod.
	if seeder := wallet.NewLoginSeeder(walletRepo, cfg.TestEmails, int64(cfg.TestWalletPaise)); seeder.Enabled() {
		authSvc.SetLoginSeeder(seeder)
		logger.Info("test-email wallet seeding enabled", "emails", len(cfg.TestEmails), "seed_paise", cfg.TestWalletPaise)
	}
	// Payout endpoints are listener-only: gate register/cadence/withdraw with the
	// same verified-listener capability that gates going available.
	payoutHandler := wallet.NewPayoutHandler(walletRepo, authMW, profileRepo)
	background("weekly-payouts", func(ctx context.Context) { runWeeklyPayoutWorker(ctx, walletRepo, logger) })
	sessionSvc.SetEscrow(walletRepo, int64(cfg.SessionFeePaise))
	sessionSvc.SetGhostWindow(time.Duration(cfg.GhostWindowSec) * time.Second)
	// Server-side consent enforcement: seek requires the seeker agreement,
	// go-online requires the listener agreement (belt-and-suspenders over client).
	sessionSvc.SetAgreementGate(accountRepo)

	// Waitlist: gates the seek action (listening is never gated). Inert unless
	// WAITLIST_ENABLED. The admission worker promotes the queue to maintain capacity.
	waitlistSvc := waitlist.NewService(waitlist.NewRepo(pool.Pool), cfg.WaitlistEnabled)
	sessionSvc.SetAdmission(waitlistSvc)
	if cfg.WaitlistEnabled {
		background("waitlist-admission", func(ctx context.Context) { runAdmissionWorker(ctx, waitlistSvc, logger) })
	}
	// Razorpay top-ups: order creation (when keys are set) + a signature-verified
	// webhook that credits the wallet.
	var rzpClient *payments.Client
	if cfg.RazorpayKeyID != "" && cfg.RazorpayKeySecret != "" {
		rzpClient = payments.NewClient(cfg.RazorpayKeyID, cfg.RazorpayKeySecret, cfg.RazorpayBaseURL)
	}
	paymentsHandler := payments.NewHandler(payments.NewRepo(pool.Pool), rzpClient, walletRepo, cfg.RazorpayWebhookSec, authMW)
	// Backstop for a Razorpay webhook that marked an intent paid but failed before
	// the wallet credit landed (and Razorpay's retries ran out): re-drives the
	// idempotent credit for any paid intent that still has none.
	background("payments-reconciler", func(ctx context.Context) { paymentsHandler.RunReconciler(ctx, time.Minute) })
	// Sticky presence: rebuild the Redis matching pool from the durable is_online
	// flag so a Redis flush/restart doesn't drop every online listener out of
	// matching. Best-effort; a transient failure just leaves the lazy cache cold.
	if err := sessionSvc.ReconcilePresence(context.Background()); err != nil {
		logger.Warn("presence reconcile failed", "err", err)
	}
	// Background dispatch sweeper: escalate timed-out offer waves and fail requests
	// that exhaust their deadline.
	background("session-sweeper", func(ctx context.Context) { sessionSvc.RunSweeper(ctx, 3*time.Second) })

	// Scheduling: agree a future time, then a worker prompts both parties to
	// connect via the normal reconnect flow at that time (push deferred to FCM).
	scheduleSvc := schedule.NewService(schedule.NewRepo(pool.Pool), ev, nil)
	scheduleHandler := schedule.NewHandler(scheduleSvc, authMW)
	background("schedule-worker", func(ctx context.Context) { scheduleSvc.RunWorker(ctx, 20*time.Second) })

	// Reports + blocks: user safety reporting; blocks are excluded from matching.
	reportsSvc := reports.NewService(reports.NewRepo(pool.Pool), sessionRepo)
	reportsHandler := reports.NewHandler(reportsSvc, authMW)
	sessionSvc.SetBlockLookup(reportsSvc)
	// Filing a report disconnects the live session (both clients get
	// session.terminated) in addition to recording the permanent never-match bar.
	reportsSvc.SetTerminator(sessionSvc)

	// AI companion: speech-to-speech fallback (metered per-minute from the wallet).
	// The LiveKit agent (services/agent) joins the room as the AI participant.
	aiSvc := aicompanion.NewService(walletRepo, sessionRepo, cfg.AIEnabled, int64(cfg.AIRatePaisePerMin), int64(cfg.AIMinStartPaise))
	aiMemory := aicompanion.NewMemoryRepo(pool.Pool)
	aiSvc.SetMemory(aiMemory)
	aiSvc.SetAgreementGate(accountRepo)
	aiHandler := aicompanion.NewHandler(aiSvc, authMW)
	aiInternalHandler := aicompanion.NewInternalHandler(aiMemory, cfg.AgentInternalToken)

	// Auto-verify new listeners outside production for easy testing.
	profileHandler := profile.NewHandler(profileRepo, authMW, cfg.Env != "prod" || cfg.ListenerAutoVerify)

	discoveryHandler := discovery.NewHandler(discovery.NewRepo(pool.Pool), matcher, authMW, emailGate, true)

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
	chatStore := realtime.NewChatStore(rdb.Client)
	realtimeSvc := realtime.NewService(
		realtime.NewTokenMinter(cfg.CentrifugoTokenHMAC),
		chatStore,
		ev,
		membership,
	)
	// Durably persist chat (encrypted) to Postgres; scan + auto-disconnect via
	// the safety pipeline.
	chatRepo := chatlog.NewRepo(pool.Pool, sealer)
	realtimeSvc.SetPersister(chatlog.NewSink(chatRepo, safetyRepo))
	// History fallback: when a session's ephemeral Redis window (1h TTL) has
	// expired, read the durable encrypted log so a returning participant still
	// sees the whole persistent thread. Maps chatlog rows to the wire Message shape.
	realtimeSvc.SetDurableHistory(realtime.DurableHistoryFunc(
		func(ctx context.Context, sessionID uuid.UUID, limit int) ([]realtime.Message, error) {
			rows, err := chatRepo.ListRecent(ctx, sessionID, limit)
			if err != nil {
				return nil, err
			}
			out := make([]realtime.Message, 0, len(rows))
			for _, m := range rows {
				wm := realtime.Message{
					Type:        "message",
					ID:          m.ID.String(),
					SessionID:   m.SessionID.String(),
					SenderID:    m.SenderID.String(),
					SenderAlias: m.SenderAlias,
					Body:        m.Body,
					TS:          m.SentAt.UnixMilli(),
					SentAt:      m.SentAt.UTC().Format(time.RFC3339Nano),
				}
				// A system call-event row carries its kind/event/duration; normal chat
				// (kind 'text') leaves Kind empty so clients render a plain bubble.
				if m.Kind != "" && m.Kind != "text" {
					wm.Kind = m.Kind
					wm.Event = m.Event
					if m.DurationSec != nil {
						wm.DurationSec = *m.DurationSec
					}
				}
				out = append(out, wm)
			}
			return out, nil
		}))
	// Send gate: a member may message anytime the persistent thread is open, but a
	// terminated/never-matched thread refuses new messages. Maps the session
	// not-found error into the realtime sentinel.
	realtimeSvc.SetMessageGate(realtime.MessageGaterFunc(
		func(ctx context.Context, sessionID, senderID uuid.UUID) (bool, bool, error) {
			member, open, err := sessionSvc.MessageGate(ctx, sessionID, senderID)
			if errors.Is(err, session.ErrSessionNotFound) {
				return false, false, realtime.ErrSessionNotFound
			}
			return member, open, err
		}))
	// Let the session service post WhatsApp-style call-start/end chips into the
	// chat thread (durable + live) via the realtime service.
	sessionSvc.SetCallEvents(realtimeSvc)
	realtimeSvc.SetSafety(safetyScanner, sessionSvc, logger)
	realtimeSvc.SetEngagement(sessionSvc)
	// Two-tier moderation: Tier-1 PII redaction stays synchronous on the chat hot
	// path; the slow semantic scan runs off it via a Redis-Streams-backed worker
	// pool that scales horizontally and survives load/back-pressure.
	// MinIdle must exceed the max scan time (LLM on CPU can take tens of seconds)
	// so a slow-but-alive scan is never reclaimed and run twice (handlers aren't
	// idempotent — double terminate/flag/notice). 3x the analysis timeout.
	modMinIdle := time.Duration(cfg.AnalysisTimeoutSec*3) * time.Second
	modQueue := queue.New(queueRDB, "moderation:chat", "moderators", &queue.Options{Batch: 32, MinIdle: modMinIdle})
	asyncMod := realtime.NewAsyncModerator(modQueue, safetyScanner, sessionSvc, ev, safetyRepo, logger)
	// Give the scanner recent conversation context (last 10 msgs) so it catches
	// intent/PII that spans messages.
	asyncMod.SetHistory(func(ctx context.Context, sessionID, excludeID uuid.UUID) []string {
		return chatStore.RecentBodies(ctx, sessionID, excludeID, 10)
	})
	realtimeSvc.SetAsyncModeration(asyncMod)
	for i := 0; i < cfg.ModerationWorkers; i++ {
		name := fmt.Sprintf("mod-%d", i)
		background(name, func(ctx context.Context) {
			if err := asyncMod.Run(ctx, name); err != nil && ctx.Err() == nil {
				logger.Warn("chat moderation worker exited", "worker", name, "err", err)
			}
		})
	}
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

		// iOS: if APNs token-auth creds are supplied, build an APNs sender and
		// route android->FCM, ios->APNs behind one CompositeSender. If the key
		// file is unreadable or invalid, log and degrade to FCM-only (don't crash).
		if cfg.APNSKeyFile != "" && cfg.APNSKeyID != "" && cfg.APNSTeamID != "" {
			keyBytes, kerr := os.ReadFile(cfg.APNSKeyFile)
			switch {
			case kerr != nil:
				logger.Error("apns key file read failed - iOS push disabled", "err", kerr, "file", cfg.APNSKeyFile)
			default:
				apnsSender, aerr := push.NewAPNsSender(keyBytes, cfg.APNSKeyID, cfg.APNSTeamID, cfg.APNSTopic, cfg.APNSProduction)
				if aerr != nil {
					logger.Error("apns sender init failed - iOS push disabled", "err", aerr)
				} else {
					apnsSender.SetLogger(logger)
					pushSender = push.NewCompositeSender(fcm, apnsSender)
					logger.Info("push provider", "provider", "fcm+apns", "topic", cfg.APNSTopic, "production", cfg.APNSProduction)
				}
			}
		}
	}
	pusher := push.NewPusher(devicesRepo, pushSender, logger)
	// Bound concurrent tray-notification fan-outs; excess pushes are shed
	// (best-effort) instead of piling up goroutines, HTTP requests and FDs.
	pusher.SetMaxInFlight(cfg.PushMaxInFlight)
	// Wake a user's phone (backgrounded/killed app) on the match + new-message
	// events, reusing the same FCM/APNs pusher as incoming calls. The session and
	// realtime packages define their own tiny Notifier seam (no push import); this
	// adapter bridges them to *push.Pusher. All such pushes are best-effort.
	matchNotifier := pushNotifier{pusher}
	sessionSvc.SetNotifier(matchNotifier)
	realtimeSvc.SetNotifier(matchNotifier)

	callsSvc := calls.NewService(
		calls.NewLiveKitMinter(cfg.LiveKitAPIKey, cfg.LiveKitAPISecret),
		cfg.LiveKitURL, cfg.TURNHost, cfg.TURNSharedSecret,
		callLookup, ev, pusher,
	)
	callsHandler := calls.NewHandler(callsSvc, authMW)
	callTelemetry := calls.NewTelemetry(callLookup, rdb.Client, metrics, authMW)
	callTelemetry.SetEngagement(sessionSvc)

	// Analysis plane: persist call transcripts + moderate them (same scanner as
	// chat). The Python analysis worker posts segments to the internal ingest API.
	transcriptRepo := transcript.NewRepo(pool.Pool, sealer)
	transcriptSvc := transcript.NewService(transcriptRepo, safetyScanner, safetyRepo, ev, sessionSvc)
	// Move transcript moderation off the ingest path too, onto its own worker pool
	// so the analysis plane's POSTs stay fast under call load.
	transcriptModQueue := queue.New(queueRDB, "moderation:transcript", "transcript-mods", &queue.Options{Batch: 32, MinIdle: modMinIdle})
	transcriptSvc.SetAsyncModeration(transcriptModQueue)
	for i := 0; i < cfg.ModerationWorkers; i++ {
		name := fmt.Sprintf("tmod-%d", i)
		background(name, func(ctx context.Context) {
			if err := transcriptModQueue.Run(ctx, name, transcriptSvc.HandleModerationJob); err != nil && ctx.Err() == nil {
				logger.Warn("transcript moderation worker exited", "worker", name, "err", err)
			}
		})
	}
	transcriptHandler := transcript.NewHandler(transcriptSvc, cfg.AnalysisIngestToken)
	if cfg.AnalysisIngestToken != "" {
		logger.Info("transcription ingest enabled")
	}

	// Global operator-controlled app settings (e.g. the call-transcription switch,
	// default OFF). Read by the admin plane and by the analysis worker over an
	// internal route authed with the same shared token as transcript ingest.
	settingsRepo := settings.NewRepo(pool.Pool)
	settingsInternalHandler := settings.NewInternalHandler(settingsRepo, cfg.AnalysisIngestToken)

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
	// Payments mode is inferred from the Razorpay key prefix (rzp_live / rzp_test).
	paymentsMode := "disabled"
	if k := cfg.RazorpayKeyID; len(k) >= 8 {
		switch k[:8] {
		case "rzp_live":
			paymentsMode = "live"
		case "rzp_test":
			paymentsMode = "test"
		}
	}
	adminSys := &admin.System{
		StartedAt:    startedAt,
		Version:      cfg.Env,
		Env:          cfg.Env,
		AIEnabled:    cfg.AIEnabled,
		PaymentsMode: paymentsMode,
		Rdb:          rdb.Client,
		Pool:         pool.Pool,
	}
	adminHandler := admin.NewHandler(adminRepo, admin.NewTokenIssuer(cfg.AdminJWTKey), adminSys)
	adminHandler.SetSettings(settingsRepo)
	// Tell a user (via device push) when an operator approves or rejects their
	// listener verification. Reuses the same FCM/APNs pusher as incoming calls;
	// best-effort, so a push failure never fails the admin decision.
	adminHandler.SetNotifier(pusher)
	// Manual listener cash-outs: the operator pays pending withdrawals by hand
	// (UPI) and records paid/refunded from the admin console.
	adminHandler.SetPayouts(walletRepo)
	// Google operator sign-in: reuse the shared Google ID-token verifier (audience
	// = GOOGLE_WEB_CLIENT_ID). Gated by the ADMIN_EMAILS allowlist; empty = closed.
	if googleVerifier != nil && len(cfg.AdminEmails) > 0 {
		adminHandler.SetGoogleAuth(googleVerifier, cfg.AdminEmails, cfg.AdminBootstrapUser)
		logger.Info("admin google sign-in enabled", "operators", len(cfg.AdminEmails))
	}

	srv := httpserver.New(httpserver.Options{
		Addr:            cfg.HTTPAddr,
		Logger:          logger,
		Metrics:         metrics,
		ShutdownTimeout: cfg.ShutdownTimeout,
		RateLimiter:     httpserver.NewRateLimiter(rdb.Client, cfg.RateLimitPerMin, cfg.RateLimitAuthPerMin, cfg.TrustProxy),
		MetricsToken:    cfg.MetricsToken,
		// Verification media uploads (selfie <= 6 MiB, liveness video <= 12 MiB)
		// get a longer per-request deadline than the server-wide 120s so weak
		// mobile uplinks can finish.
		UploadPaths: []string{"/v1/me/verification/selfie", "/v1/me/verification/liveness"},
		ReadinessChecks: map[string]httpserver.ReadinessCheck{
			"postgres": pool.HealthCheck,
			"redis":    rdb.HealthCheck,
		},
		Register: func(mux *http.ServeMux) {
			authHandler.RegisterRoutes(mux)
			sessionHandler.RegisterRoutes(mux)
			profileHandler.RegisterRoutes(mux)
			verificationHandler.RegisterRoutes(mux)
			emailHandler.RegisterRoutes(mux)
			payoutHandler.RegisterRoutes(mux)
			discoveryHandler.RegisterRoutes(mux)
			realtimeHandler.RegisterRoutes(mux)
			callsHandler.RegisterRoutes(mux)
			callTelemetry.RegisterRoutes(mux)
			devicesHandler.RegisterRoutes(mux)
			adminHandler.RegisterRoutes(mux)
			transcriptHandler.RegisterRoutes(mux)
			settingsInternalHandler.RegisterRoutes(mux)
			wallet.NewHandler(walletRepo, authMW, cfg.DevEndpoints).RegisterRoutes(mux)
			paymentsHandler.RegisterRoutes(mux)
			waitlist.NewHandler(waitlistSvc, authMW).RegisterRoutes(mux)
			scheduleHandler.RegisterRoutes(mux)
			reportsHandler.RegisterRoutes(mux)
			aiHandler.RegisterRoutes(mux)
			aiInternalHandler.RegisterRoutes(mux)
		},
	})

	if err := srv.Start(ctx); err != nil {
		logger.Error("server exited with error", "err", err)
		os.Exit(1)
	}
	// HTTP has drained; now stop the background loops and give them a bounded
	// window to finish their current tick before the pool and redis close.
	cancelBg()
	if !waitTimeout(&bgWG, cfg.ShutdownTimeout) {
		logger.Warn("background loops did not stop within the shutdown timeout")
	}
	logger.Info("server stopped cleanly")
}

// clampInt32 converts a config int to int32 for pgxpool, saturating instead of
// wrapping on absurd values (<= 0 falls back to the pool default).
func clampInt32(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < 0 {
		return 0
	}
	return int32(n)
}

// waitTimeout waits for wg up to d and reports whether it finished.
func waitTimeout(wg *sync.WaitGroup, d time.Duration) bool {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// Supervisor backoff between restarts of a background loop that panicked or
// returned early: starts at superviseMinBackoff and doubles up to the cap.
const (
	superviseMinBackoff = time.Second
	superviseMaxBackoff = 30 * time.Second
)

// superviseLoop runs fn until ctx is done. A panic inside fn is recovered and
// logged with its stack instead of crashing the process, and fn is restarted
// after a backoff (1s doubling to 30s; reset once a run lasts longer than the
// cap). fn returning before ctx is done is also treated as a failure and
// restarted, since every supervised loop is meant to run for the process life.
func superviseLoop(ctx context.Context, name string, logger *slog.Logger, fn func(context.Context)) {
	superviseLoopBackoff(ctx, name, logger, fn, superviseMinBackoff, superviseMaxBackoff)
}

func superviseLoopBackoff(ctx context.Context, name string, logger *slog.Logger, fn func(context.Context), minBackoff, maxBackoff time.Duration) {
	backoff := minBackoff
	for ctx.Err() == nil {
		started := time.Now()
		panicked := runRecovered(ctx, name, logger, fn)
		if ctx.Err() != nil {
			return
		}
		if !panicked && logger != nil {
			logger.Warn("background loop returned early, restarting", "loop", name)
		}
		if time.Since(started) > maxBackoff {
			backoff = minBackoff // it ran healthily for a while; restart quickly
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// runRecovered calls fn and reports whether it panicked.
func runRecovered(ctx context.Context, name string, logger *slog.Logger, fn func(context.Context)) (panicked bool) {
	defer func() {
		if rec := recover(); rec != nil {
			panicked = true
			if logger != nil {
				logger.Error("background loop panicked, restarting", "loop", name,
					"panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
			}
		}
	}()
	fn(ctx)
	return false
}

// pushNotifier adapts *push.Pusher to the (accountID, title, body, data) Notifier
// seam that the session and realtime packages define, so those packages never
// import push (no import cycle). The pusher renders the title + body to every
// device an account owns, carrying the data payload for tap-through routing (a
// data-bearing notification is sent high-priority so a backgrounded/killed app
// still wakes for it). The call is best-effort inside the pusher, so this adapter
// never returns an error.
type pushNotifier struct{ p *push.Pusher }

func (n pushNotifier) NotifyAccount(ctx context.Context, accountID uuid.UUID, title, body string, data map[string]string) error {
	n.p.NotifyAccount(ctx, accountID, push.Notification{Title: title, Body: body, Data: data})
	return nil
}

// runAdmissionWorker periodically promotes the waitlist to keep the active-seeker
// pool at capacity until ctx is cancelled.
// runWeeklyPayoutWorker batches payouts for listeners on the weekly cadence.
// Ticks daily and runs the batch ~weekly (the batch itself only queues listeners
// with a positive balance + UPI set). The queued payouts are then paid out by an
// operator manually from the admin console (see wallet.PendingPayouts).
func runWeeklyPayoutWorker(ctx context.Context, repo *wallet.Repo, logger *slog.Logger) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	day := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			day++
			if day%7 != 0 {
				continue // run the batch once a week
			}
			n, err := repo.RunWeeklyPayouts(ctx)
			if err != nil {
				logger.Warn("weekly payout batch failed", "err", err)
				continue
			}
			if n > 0 {
				logger.Info("weekly payouts queued", "count", n)
			}
		}
	}
}

func runAdmissionWorker(ctx context.Context, svc *waitlist.Service, logger *slog.Logger) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			admitted, err := svc.AutoAdmitTick(ctx)
			if err != nil {
				logger.Warn("admission tick failed", "err", err)
				continue
			}
			if len(admitted) > 0 {
				logger.Info("waitlist admitted", "count", len(admitted))
			}
		}
	}
}
