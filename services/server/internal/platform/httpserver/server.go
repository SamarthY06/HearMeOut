// Package httpserver wires the HTTP router, middleware, and lifecycle.
package httpserver

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hearmeout/hearmeout/services/server/internal/platform/observability"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// metricsGuard optionally protects /metrics with a bearer token. When token is
// empty the endpoint is left open (dev/local). The compare is constant-time.
func metricsGuard(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	want := "Bearer " + token
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimSpace(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Options configures the server.
type Options struct {
	Addr            string
	Logger          *slog.Logger
	Metrics         *observability.Metrics
	ShutdownTimeout time.Duration
	ReadinessChecks map[string]ReadinessCheck
	// RateLimiter bounds per-IP traffic (optional; nil disables).
	RateLimiter *RateLimiter
	// MetricsToken, when set, requires "Authorization: Bearer <token>" on /metrics
	// so the Prometheus scrape endpoint isn't world-readable at the app level (the
	// edge also denies it, this is defense in depth). Empty leaves /metrics open
	// for local/dev scraping.
	MetricsToken string
	// Register mounts application routes on the mux (optional).
	Register func(mux *http.ServeMux)
}

// Server wraps an http.Server with our router and lifecycle helpers.
type Server struct {
	httpServer *http.Server
	logger     *slog.Logger
	shutdown   time.Duration
}

// New builds the router and returns a ready-to-run Server.
func New(opts Options) *Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", livenessHandler())
	mux.HandleFunc("GET /readyz", readinessHandler(opts.ReadinessChecks))
	mux.Handle("GET /metrics", metricsGuard(opts.MetricsToken,
		promhttp.HandlerFor(opts.Metrics.Registry, promhttp.HandlerOpts{})))
	if opts.Register != nil {
		opts.Register(mux)
	}

	mws := []middleware{
		recoverMiddleware(opts.Logger),
		metricsMiddleware(opts.Metrics),
		requestLogMiddleware(opts.Logger),
	}
	if opts.RateLimiter != nil {
		// Rate limit outermost (after recover) so abusive traffic is shed early.
		mws = append([]middleware{recoverMiddleware(opts.Logger), opts.RateLimiter.Middleware()}, mws[1:]...)
	}
	handler := chain(mux, mws...)

	return &Server{
		httpServer: &http.Server{
			Addr:              opts.Addr,
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
		},
		logger:   opts.Logger,
		shutdown: opts.ShutdownTimeout,
	}
}

// Handler exposes the configured handler (used in tests).
func (s *Server) Handler() http.Handler { return s.httpServer.Handler }

// Start runs the server until ctx is cancelled, then shuts down gracefully.
func (s *Server) Start(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		s.logger.Info("http server listening", "addr", s.httpServer.Addr)
		if err := s.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.shutdown)
		defer cancel()
		s.logger.Info("shutting down http server")
		return s.httpServer.Shutdown(shutdownCtx)
	}
}

// --- middleware ---

type middleware func(http.Handler) http.Handler

func chain(h http.Handler, mws ...middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

func recoverMiddleware(logger *slog.Logger) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.Error("panic recovered", "err", rec, "path", r.URL.Path)
					w.WriteHeader(http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func requestLogMiddleware(logger *slog.Logger) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			// Skip liveness/readiness/metrics polls — they flood the log with noise.
			switch r.URL.Path {
			case "/healthz", "/readyz", "/metrics":
				return
			}
			// Access logs at Info so they actually appear in production (which runs
			// at Info); server errors escalate to Warn so they stand out.
			level := slog.LevelInfo
			if sw.status >= 500 {
				level = slog.LevelWarn
			}
			logger.LogAttrs(r.Context(), level, "http request",
				slog.String("method", r.Method), slog.String("path", r.URL.Path),
				slog.Int("status", sw.status), slog.Int64("dur_ms", time.Since(start).Milliseconds()))
		})
	}
}

func metricsMiddleware(m *observability.Metrics) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			m.HTTPRequests.WithLabelValues(r.URL.Path, r.Method, strconv.Itoa(sw.status)).Inc()
			m.HTTPDuration.WithLabelValues(r.URL.Path, r.Method).Observe(time.Since(start).Seconds())
		})
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
