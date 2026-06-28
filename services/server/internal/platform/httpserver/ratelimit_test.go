package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("HMO_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("integration test: set HMO_TEST_REDIS_ADDR")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("redis: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func TestRateLimiter_BlocksOverLimit(t *testing.T) {
	rdb := testRedis(t)
	rl := NewRateLimiter(rdb, 5, 2, false) // 5/min general, 2/min auth
	h := rl.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	ip := uuid.NewString() + ":12345" // unique RemoteAddr so windows don't clash

	codes := make([]int, 0)
	for i := 0; i < 7; i++ {
		req := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
		req.RemoteAddr = ip
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		codes = append(codes, rec.Code)
	}
	// First 5 OK, then 429.
	ok, limited := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusTooManyRequests:
			limited++
		}
	}
	if ok != 5 || limited != 2 {
		t.Errorf("got ok=%d limited=%d, want 5/2 (codes=%v)", ok, limited, codes)
	}
}

func TestRateLimiter_AuthIsStricter(t *testing.T) {
	rdb := testRedis(t)
	rl := NewRateLimiter(rdb, 100, 2, false)
	h := rl.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	ip := uuid.NewString() + ":1"

	limited := 0
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/otp/request", nil)
		req.RemoteAddr = ip
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited != 3 { // 2 allowed, 3 blocked
		t.Errorf("auth limited = %d, want 3 (stricter ceiling)", limited)
	}
}

func TestRateLimiter_HealthNeverLimited(t *testing.T) {
	rdb := testRedis(t)
	rl := NewRateLimiter(rdb, 1, 1, false)
	h := rl.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.RemoteAddr = "1.2.3.4:5"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("healthz was rate-limited at request %d", i)
		}
	}
}
