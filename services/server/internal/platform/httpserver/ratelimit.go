package httpserver

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// RateLimiter is a Redis-backed fixed-window per-IP limiter. It bounds abusive
// traffic before it reaches handlers; auth endpoints get a stricter ceiling
// (OTP/login are the prime brute-force / cost targets). Distributed-safe: the
// window counter lives in Redis so all server replicas share the limit.
type RateLimiter struct {
	rdb          redis.UniversalClient
	perMin       int // default ceiling per IP per minute
	authPerMin   int // stricter ceiling for /v1/auth/* per IP per minute
	windowSec    int
	trustedProxy bool // honour X-Forwarded-For (only behind a trusted LB)
}

// NewRateLimiter builds a limiter. perMin/authPerMin <= 0 fall back to defaults.
func NewRateLimiter(rdb redis.UniversalClient, perMin, authPerMin int, trustedProxy bool) *RateLimiter {
	if perMin <= 0 {
		perMin = 120
	}
	if authPerMin <= 0 {
		authPerMin = 20
	}
	return &RateLimiter{rdb: rdb, perMin: perMin, authPerMin: authPerMin, windowSec: 60, trustedProxy: trustedProxy}
}

// Middleware enforces the per-IP window. Fails OPEN on a Redis error (never block
// legitimate traffic because the limiter is down).
func (rl *RateLimiter) Middleware() middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Health/metrics are never rate-limited.
			if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.URL.Path == "/metrics" {
				next.ServeHTTP(w, r)
				return
			}
			limit := rl.perMin
			class := "g"
			if strings.HasPrefix(r.URL.Path, "/v1/auth/") {
				limit = rl.authPerMin
				class = "a"
			}
			ip := rl.clientIP(r)
			allowed, remaining := rl.allow(r.Context(), ip, class, limit)
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(rl.windowSec))
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"too many requests, slow down"}}`))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// allow increments the IP's window counter and reports whether it's under limit.
func (rl *RateLimiter) allow(ctx context.Context, ip, class string, limit int) (bool, int) {
	window := time.Now().Unix() / int64(rl.windowSec)
	key := "rl:" + class + ":" + ip + ":" + strconv.FormatInt(window, 10)
	n, err := rl.rdb.Incr(ctx, key).Result()
	if err != nil {
		return true, limit // fail open
	}
	if n == 1 {
		_ = rl.rdb.Expire(ctx, key, time.Duration(rl.windowSec)*time.Second).Err()
	}
	remaining := limit - int(n)
	if remaining < 0 {
		remaining = 0
	}
	return int(n) <= limit, remaining
}

func (rl *RateLimiter) clientIP(r *http.Request) string {
	if rl.trustedProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// First hop is the client.
			if i := strings.IndexByte(xff, ','); i >= 0 {
				return strings.TrimSpace(xff[:i])
			}
			return strings.TrimSpace(xff)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
