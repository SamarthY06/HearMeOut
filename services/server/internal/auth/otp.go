package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/redis/go-redis/v9"
)

// OTP-related errors surfaced to callers (mapped to HTTP codes by the handler).
var (
	ErrOTPTooSoon        = errors.New("auth: otp requested too soon")
	ErrOTPRateLimited    = errors.New("auth: too many otp requests")
	ErrOTPExpired        = errors.New("auth: otp expired or not requested")
	ErrOTPInvalid        = errors.New("auth: invalid otp")
	ErrOTPTooManyAttempt = errors.New("auth: too many otp attempts")
)

// OTP tuning constants.
const (
	otpTTL          = 5 * time.Minute
	otpCooldown     = 60 * time.Second
	otpMaxAttempts  = 5
	otpReqWindow    = time.Hour
	otpMaxPerWindow = 5
)

// MasterOTPKey is the Redis key holding the runtime master-OTP override set from
// the admin System page. When the key exists it wins over the boot-time env
// value (an empty value means "explicitly disabled"); when absent, the env value
// applies. Kept in sync with the verification package.
const MasterOTPKey = "admin:master_otp"

// OTPService issues and verifies one-time passcodes via Redis + an SMSSender.
type OTPService struct {
	rdb    redis.UniversalClient
	sms    SMSSender
	now    func() time.Time
	master string // demo master OTP; empty = disabled
}

// NewOTPService builds an OTP service. master, if non-empty, is accepted as a
// valid code for any number (demo only — a login backdoor; keep it empty in a
// real public launch).
func NewOTPService(rdb redis.UniversalClient, sms SMSSender, master string) *OTPService {
	return &OTPService{rdb: rdb, sms: sms, now: time.Now, master: master}
}

func codeKey(h string) string     { return "otp:code:" + h }
func attemptsKey(h string) string { return "otp:attempts:" + h }
func cooldownKey(h string) string { return "otp:cooldown:" + h }
func reqCountKey(h string) string { return "otp:req:" + h }

// Request generates and sends an OTP for the given phone (already validated),
// enforcing a per-number cooldown and hourly request cap.
func (s *OTPService) Request(ctx context.Context, phone, phoneHashHex string) error {
	// Cooldown gate.
	if exists, _ := s.rdb.Exists(ctx, cooldownKey(phoneHashHex)).Result(); exists == 1 {
		return ErrOTPTooSoon
	}
	// Hourly cap.
	cnt, err := s.rdb.Incr(ctx, reqCountKey(phoneHashHex)).Result()
	if err != nil {
		return fmt.Errorf("otp: incr req count: %w", err)
	}
	if cnt == 1 {
		s.rdb.Expire(ctx, reqCountKey(phoneHashHex), otpReqWindow)
	}
	if cnt > otpMaxPerWindow {
		return ErrOTPRateLimited
	}

	code, err := generateCode()
	if err != nil {
		return err
	}
	pipe := s.rdb.TxPipeline()
	pipe.Set(ctx, codeKey(phoneHashHex), code, otpTTL)
	pipe.Del(ctx, attemptsKey(phoneHashHex))
	pipe.Set(ctx, cooldownKey(phoneHashHex), "1", otpCooldown)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("otp: store: %w", err)
	}
	return s.sms.SendOTP(ctx, phone, code)
}

// Verify checks the submitted code, enforcing a max-attempts cap. On success
// all OTP state for the number is cleared.
func (s *OTPService) Verify(ctx context.Context, phoneHashHex, code string) error {
	// Demo master OTP: a fixed code that works for any number so the app can be
	// shown without live SMS. The runtime override (admin System page) wins over
	// the boot-time env value. Disabled when empty. Remove before public launch.
	if master := s.effectiveMaster(ctx); master != "" && subtle.ConstantTimeCompare([]byte(master), []byte(code)) == 1 {
		s.rdb.Del(ctx, codeKey(phoneHashHex), attemptsKey(phoneHashHex), cooldownKey(phoneHashHex))
		return nil
	}
	stored, err := s.rdb.Get(ctx, codeKey(phoneHashHex)).Result()
	if errors.Is(err, redis.Nil) {
		return ErrOTPExpired
	}
	if err != nil {
		return fmt.Errorf("otp: get: %w", err)
	}

	attempts, err := s.rdb.Incr(ctx, attemptsKey(phoneHashHex)).Result()
	if err != nil {
		return fmt.Errorf("otp: incr attempts: %w", err)
	}
	if attempts == 1 {
		s.rdb.Expire(ctx, attemptsKey(phoneHashHex), otpTTL)
	}
	if attempts > otpMaxAttempts {
		s.rdb.Del(ctx, codeKey(phoneHashHex))
		return ErrOTPTooManyAttempt
	}

	if subtle.ConstantTimeCompare([]byte(stored), []byte(code)) != 1 {
		return ErrOTPInvalid
	}

	// Success: clear all state.
	s.rdb.Del(ctx, codeKey(phoneHashHex), attemptsKey(phoneHashHex), cooldownKey(phoneHashHex))
	return nil
}

// effectiveMaster resolves the active master OTP: the admin runtime override in
// Redis if the key is present (empty value => disabled), otherwise the boot-time
// env value. Any Redis error fails safe to the env value.
func (s *OTPService) effectiveMaster(ctx context.Context) string {
	v, err := s.rdb.Get(ctx, MasterOTPKey).Result()
	if err == nil {
		return v
	}
	return s.master
}

func generateCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", fmt.Errorf("otp: rand: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
