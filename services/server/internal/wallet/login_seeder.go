package wallet

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// LoginSeeder grants a fixed one-time demo balance to a small allowlist of test
// accounts (by provider email) when they log in, so QA can exercise paid
// calling/AI without real payments. It is safe by construction: only the exact
// configured emails are ever credited, the credit is idempotent (one per
// account, keyed on the account id), and the seeded funds are non-withdrawable
// (a top-up, not settle_in, so WithdrawableBalance ignores it). Empty allowlist
// => disabled.
type LoginSeeder struct {
	repo   *Repo
	emails map[string]struct{}
	paise  int64
}

// NewLoginSeeder builds a seeder from the configured test emails + amount.
// Emails are matched case-insensitively.
func NewLoginSeeder(repo *Repo, emails []string, paise int64) *LoginSeeder {
	set := make(map[string]struct{}, len(emails))
	for _, e := range emails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			set[e] = struct{}{}
		}
	}
	return &LoginSeeder{repo: repo, emails: set, paise: paise}
}

// Enabled reports whether any test email + a positive amount are configured.
func (s *LoginSeeder) Enabled() bool {
	return s != nil && len(s.emails) > 0 && s.paise > 0
}

// matches reports whether email is on the seed allowlist (case-insensitive).
func (s *LoginSeeder) matches(email string) bool {
	_, ok := s.emails[strings.ToLower(strings.TrimSpace(email))]
	return ok
}

// SeedOnLogin credits the demo balance if email is an allowlisted test account.
// A no-op for any other email, and idempotent per account (repeat logins do not
// stack, thanks to the ledger's idempotency key).
func (s *LoginSeeder) SeedOnLogin(ctx context.Context, accountID uuid.UUID, email string) error {
	if !s.Enabled() || !s.matches(email) {
		return nil
	}
	_, err := s.repo.Topup(ctx, accountID, s.paise, "test-seed:"+accountID.String())
	return err
}
