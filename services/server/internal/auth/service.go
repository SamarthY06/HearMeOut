package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ErrInvalidInput is returned for malformed phone/role input.
var ErrInvalidInput = errors.New("auth: invalid input")

// LoginSeeder optionally grants an account a starting state on login (e.g. a
// demo wallet balance for allowlisted test phones). Implemented by the wallet
// package; nil in production unless test phones are configured. Best-effort:
// a seeding error must never block a successful login.
type LoginSeeder interface {
	SeedOnLogin(ctx context.Context, accountID uuid.UUID, phone string) error
}

// Service is the auth application service.
type Service struct {
	repo       *Repo
	otp        *OTPService
	issuer     *TokenIssuer
	hmacSecret string
	seeder     LoginSeeder
}

// NewService wires the auth service.
func NewService(repo *Repo, otp *OTPService, issuer *TokenIssuer, hmacSecret string) *Service {
	return &Service{repo: repo, otp: otp, issuer: issuer, hmacSecret: hmacSecret}
}

// SetLoginSeeder attaches an optional login seeder (wired after the wallet repo
// exists). Safe to leave unset.
func (s *Service) SetLoginSeeder(seeder LoginSeeder) { s.seeder = seeder }

// RequestOTP validates input and dispatches an OTP to the phone.
func (s *Service) RequestOTP(ctx context.Context, phone string) error {
	if !ValidPhone(phone) {
		return ErrInvalidInput
	}
	h := HashPhoneHex(s.hmacSecret, phone)
	return s.otp.Request(ctx, phone, h)
}

// VerifyOTP validates the code, provisions the account on first login, and
// returns the account plus a fresh token pair. The `role` argument is accepted
// for backward compatibility but ignored: every account is one identity that
// can act as both seeker and listener. Listener capability is granted later via
// BecomeListener, not at signup.
func (s *Service) VerifyOTP(ctx context.Context, phone, role, code string) (Account, TokenPair, error) {
	_ = role
	if !ValidPhone(phone) {
		return Account{}, TokenPair{}, ErrInvalidInput
	}
	h := HashPhoneHex(s.hmacSecret, phone)
	if err := s.otp.Verify(ctx, h, code); err != nil {
		return Account{}, TokenPair{}, err
	}
	acc, _, err := s.repo.FindOrCreateAccount(ctx, HashPhone(s.hmacSecret, phone), "seeker")
	if err != nil {
		return Account{}, TokenPair{}, err
	}
	// Best-effort demo-wallet seeding for allowlisted test phones. Never blocks
	// login: a seeding failure just means no starting balance.
	if s.seeder != nil {
		_ = s.seeder.SeedOnLogin(ctx, acc.ID, phone)
	}
	tokens, err := s.issuer.Issue(acc.ID, acc.Role, acc.Alias)
	if err != nil {
		return Account{}, TokenPair{}, err
	}
	return acc, tokens, nil
}

// Refresh exchanges a valid refresh token for a new token pair.
func (s *Service) Refresh(ctx context.Context, refresh string) (TokenPair, error) {
	claims, err := s.issuer.Parse(refresh, RefreshToken)
	if err != nil {
		return TokenPair{}, err
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil {
		return TokenPair{}, ErrInvalidToken
	}
	acc, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return TokenPair{}, err
	}
	// A deleted/suspended account must not be able to mint fresh access tokens.
	if acc.Status != "active" {
		return TokenPair{}, ErrInvalidToken
	}
	return s.issuer.Issue(acc.ID, acc.Role, acc.Alias)
}

// Me returns the account for an authenticated id.
func (s *Service) Me(ctx context.Context, id uuid.UUID) (Account, error) {
	return s.repo.GetByID(ctx, id)
}

// DeleteMe soft-deletes and anonymises the account. Existing JWTs expire
// naturally; GET /v1/me returns 404 immediately after deletion so the client
// can clear local state and redirect to onboarding.
func (s *Service) DeleteMe(ctx context.Context, id uuid.UUID) error {
	return s.repo.SoftDelete(ctx, id)
}
