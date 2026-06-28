// Package waitlist gates the SEEK action behind an admission queue. Listening is
// never gated — becoming a listener is the skip-the-line path (dual-mode). The
// whole feature is inert unless enabled, so existing flows are undisturbed.
package waitlist

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ErrWaitlisted means the seeker is gated and not yet admitted.
var ErrWaitlisted = errors.New("waitlist: not admitted")

// Service coordinates admission.
type Service struct {
	repo    *Repo
	enabled bool
}

// NewService wires the waitlist. When enabled is false every account is treated
// as admitted (feature off).
func NewService(repo *Repo, enabled bool) *Service {
	return &Service{repo: repo, enabled: enabled}
}

// Enabled reports whether gating is active.
func (s *Service) Enabled() bool { return s.enabled }

// Status returns the account's admission state. When enabled and the account has
// never joined, it is auto-joined (so a fresh seeker immediately has a position),
// then opportunistically admitted if there's capacity.
func (s *Service) Status(ctx context.Context, accountID uuid.UUID) (Entry, error) {
	if !s.enabled {
		return Entry{Joined: true, Admitted: true}, nil
	}
	e, err := s.repo.Get(ctx, accountID)
	if err != nil {
		return Entry{}, err
	}
	if !e.Joined {
		if err := s.repo.Join(ctx, accountID, "organic"); err != nil {
			return Entry{}, err
		}
	}
	if e.Admitted {
		return e, nil
	}
	if admitted, err := s.tryAdmitWithinCapacity(ctx, accountID); err != nil {
		return Entry{}, err
	} else if admitted {
		return Entry{Joined: true, Admitted: true}, nil
	}
	return s.repo.Get(ctx, accountID)
}

// RequireAdmitted is the gate for the seek action. nil = allowed.
func (s *Service) RequireAdmitted(ctx context.Context, accountID uuid.UUID) error {
	if !s.enabled {
		return nil
	}
	e, err := s.Status(ctx, accountID)
	if err != nil {
		return err
	}
	if !e.Admitted {
		return ErrWaitlisted
	}
	return nil
}

// Admit force-admits an account (skip the line) — e.g. when it becomes a
// listener and contributes supply. Safe to call when disabled.
func (s *Service) Admit(ctx context.Context, accountID uuid.UUID) error {
	return s.repo.Admit(ctx, accountID)
}

// tryAdmitWithinCapacity admits this account if auto-admit is on and the admitted
// pool is below capacity. Returns whether it admitted.
func (s *Service) tryAdmitWithinCapacity(ctx context.Context, accountID uuid.UUID) (bool, error) {
	set, err := s.repo.Settings(ctx)
	if err != nil {
		return false, err
	}
	if !set.AutoAdmit {
		return false, nil
	}
	count, err := s.repo.AdmittedCount(ctx)
	if err != nil {
		return false, err
	}
	if count >= set.MaxActiveSeekers {
		return false, nil
	}
	if err := s.repo.Admit(ctx, accountID); err != nil {
		return false, err
	}
	return true, nil
}

// AutoAdmitTick admits the oldest pending seekers up to remaining capacity,
// capped by batch_size. Returns the admitted ids (for push notifications).
func (s *Service) AutoAdmitTick(ctx context.Context) ([]uuid.UUID, error) {
	if !s.enabled {
		return nil, nil
	}
	set, err := s.repo.Settings(ctx)
	if err != nil || !set.AutoAdmit {
		return nil, err
	}
	count, err := s.repo.AdmittedCount(ctx)
	if err != nil {
		return nil, err
	}
	room := set.MaxActiveSeekers - count
	if room <= 0 {
		return nil, nil
	}
	if room > set.BatchSize {
		room = set.BatchSize
	}
	return s.repo.AdmitOldest(ctx, room)
}
