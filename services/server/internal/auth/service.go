package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth/social"
	"github.com/hearmeout/hearmeout/services/server/internal/email"
)

// ErrInvalidInput is returned for malformed phone/role input.
var ErrInvalidInput = errors.New("auth: invalid input")

// ErrProviderDisabled is returned when a social login is attempted for a
// provider that has not been configured on the server.
var ErrProviderDisabled = errors.New("auth: sign-in provider not configured")

// LoginSeeder optionally grants an account a starting state on login (e.g. a
// demo wallet balance for allowlisted test emails). Implemented by the wallet
// package; nil in production unless test emails are configured. Best-effort:
// a seeding error must never block a successful login.
type LoginSeeder interface {
	SeedOnLogin(ctx context.Context, accountID uuid.UUID, email string) error
}

// Service is the auth application service.
type Service struct {
	repo       *Repo
	issuer     *TokenIssuer
	hmacSecret string
	seeder     LoginSeeder

	google social.Verifier // Google Sign-In ID-token verifier (nil = disabled)
	apple  social.Verifier // Sign in with Apple verifier (nil = disabled)
	mailer email.Mailer    // welcome email sender (nil = none)
	phones *PhoneValidator // phone-number validator for POST /v1/me/phone
}

// NewService wires the auth service.
func NewService(repo *Repo, issuer *TokenIssuer, hmacSecret string) *Service {
	return &Service{repo: repo, issuer: issuer, hmacSecret: hmacSecret}
}

// SetLoginSeeder attaches an optional login seeder (wired after the wallet repo
// exists). Safe to leave unset.
func (s *Service) SetLoginSeeder(seeder LoginSeeder) { s.seeder = seeder }

// SetSocialVerifiers attaches the Google/Apple ID-token verifiers. Either may be
// nil to disable that provider.
func (s *Service) SetSocialVerifiers(google, apple social.Verifier) {
	s.google, s.apple = google, apple
}

// SetMailer attaches the welcome-email sender (nil disables the welcome email).
func (s *Service) SetMailer(m email.Mailer) { s.mailer = m }

// SetPhoneValidator attaches the phone-number validator used by SetPhone.
func (s *Service) SetPhoneValidator(v *PhoneValidator) { s.phones = v }

// LoginWithGoogle verifies a Google ID token and logs the user in (provisioning
// the account on first sight).
func (s *Service) LoginWithGoogle(ctx context.Context, idToken string) (Account, TokenPair, error) {
	if s.google == nil {
		return Account{}, TokenPair{}, ErrProviderDisabled
	}
	ident, err := s.google.Verify(ctx, idToken)
	if err != nil {
		return Account{}, TokenPair{}, err
	}
	return s.loginWithIdentity(ctx, ident)
}

// LoginDev logs a user in by email with NO provider verification — a demo/QA
// backdoor for testing the app without real Google/Apple credentials. It is only
// reachable when the server explicitly enables it (see handler wiring) and MUST
// be off for a public launch. Treated as its own provider ("dev") so these
// accounts are distinct and easy to purge.
func (s *Service) LoginDev(ctx context.Context, email string) (Account, TokenPair, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return Account{}, TokenPair{}, ErrInvalidInput
	}
	return s.loginWithIdentity(ctx, social.Identity{
		Provider: "dev", Subject: "dev:" + email, Email: email, EmailVerified: true,
	})
}

// LoginWithApple verifies a Sign in with Apple identity token and logs the user
// in (provisioning the account on first sight).
func (s *Service) LoginWithApple(ctx context.Context, identityToken string) (Account, TokenPair, error) {
	if s.apple == nil {
		return Account{}, TokenPair{}, ErrProviderDisabled
	}
	ident, err := s.apple.Verify(ctx, identityToken)
	if err != nil {
		return Account{}, TokenPair{}, err
	}
	return s.loginWithIdentity(ctx, ident)
}

// loginWithIdentity provisions/loads the account for a verified social identity,
// sends the one-time welcome email + demo seeding on first creation, and issues
// tokens. Welcome email and seeding are best-effort and never block login.
func (s *Service) loginWithIdentity(ctx context.Context, ident social.Identity) (Account, TokenPair, error) {
	acc, created, err := s.repo.FindOrCreateByProvider(ctx, ident.Provider, ident.Subject, ident.Email)
	if err != nil {
		return Account{}, TokenPair{}, err
	}
	if created {
		s.sendWelcome(ctx, acc, ident.Email)
	}
	// Demo-wallet seeding for allowlisted test emails (best-effort).
	if s.seeder != nil && ident.Email != "" {
		_ = s.seeder.SeedOnLogin(ctx, acc.ID, ident.Email)
	}
	tokens, err := s.issuer.Issue(acc.ID, acc.Role, acc.Alias)
	if err != nil {
		return Account{}, TokenPair{}, err
	}
	return acc, tokens, nil
}

// sendWelcome sends the one-time welcome email, guarded by MarkWelcomed so it
// fires exactly once per account. Detached from the request context so a client
// disconnect doesn't abort delivery. Fully best-effort.
func (s *Service) sendWelcome(ctx context.Context, acc Account, toEmail string) {
	if s.mailer == nil || toEmail == "" {
		return
	}
	first, err := s.repo.MarkWelcomed(ctx, acc.ID)
	if err != nil || !first {
		return
	}
	subject, htmlBody, textBody := email.Welcome(acc.Alias)
	mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	_ = s.mailer.Send(mctx, toEmail, subject, htmlBody, textBody)
}

// SetPhone validates a raw phone number and stores its canonical E.164 form on
// the account. Returns ErrInvalidPhone / ErrPhoneNotLive on rejection.
func (s *Service) SetPhone(ctx context.Context, id uuid.UUID, raw string) (string, error) {
	if s.phones == nil {
		return "", ErrInvalidInput
	}
	e164, err := s.phones.Validate(ctx, raw)
	if err != nil {
		return "", err
	}
	if err := s.repo.SetPhone(ctx, id, e164); err != nil {
		return "", err
	}
	return e164, nil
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

// AcceptAgreement records that the caller accepted the guidelines for a role
// ("seeker" or "listener"). Idempotent. Returns the refreshed account so the
// handler can report both agreement flags. Rejects an unknown role with
// ErrInvalidInput.
func (s *Service) AcceptAgreement(ctx context.Context, id uuid.UUID, role string) (Account, error) {
	if role != "seeker" && role != "listener" {
		return Account{}, ErrInvalidInput
	}
	return s.repo.AcceptAgreement(ctx, id, role)
}

// DeleteMe soft-deletes and anonymises the account. Existing JWTs expire
// naturally; GET /v1/me returns 404 immediately after deletion so the client
// can clear local state and redirect to onboarding.
func (s *Service) DeleteMe(ctx context.Context, id uuid.UUID) error {
	return s.repo.SoftDelete(ctx, id)
}
