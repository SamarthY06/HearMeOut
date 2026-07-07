package wallet

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// LoginSeeder grants a fixed one-time demo balance to a small allowlist of test
// phone numbers when they log in, so QA can exercise paid calling/AI without
// real payments. It is safe by construction: only the exact configured E.164
// numbers are ever credited, the credit is idempotent (one per account, keyed
// on the account id), and the seeded funds are non-withdrawable (a top-up, not
// settle_in, so WithdrawableBalance ignores it). Empty allowlist => disabled.
type LoginSeeder struct {
	repo   *Repo
	phones map[string]struct{}
	paise  int64
}

// NewLoginSeeder builds a seeder from the configured test phones + amount.
func NewLoginSeeder(repo *Repo, phones []string, paise int64) *LoginSeeder {
	set := make(map[string]struct{}, len(phones))
	for _, p := range phones {
		if p = strings.TrimSpace(p); p != "" {
			set[p] = struct{}{}
		}
	}
	return &LoginSeeder{repo: repo, phones: set, paise: paise}
}

// Enabled reports whether any test phone + a positive amount are configured.
func (s *LoginSeeder) Enabled() bool {
	return s != nil && len(s.phones) > 0 && s.paise > 0
}

// SeedOnLogin credits the demo balance if phone is an allowlisted test number.
// A no-op for any other number, and idempotent per account (repeat logins do
// not stack, thanks to the ledger's idempotency key).
func (s *LoginSeeder) SeedOnLogin(ctx context.Context, accountID uuid.UUID, phone string) error {
	if !s.Enabled() {
		return nil
	}
	if _, ok := s.phones[strings.TrimSpace(phone)]; !ok {
		return nil
	}
	_, err := s.repo.Topup(ctx, accountID, s.paise, "test-seed:"+accountID.String())
	return err
}
