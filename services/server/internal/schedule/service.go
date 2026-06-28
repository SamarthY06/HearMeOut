package schedule

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Publisher fans out realtime events (implemented by events.Client).
type Publisher interface {
	Publish(ctx context.Context, channel string, data json.RawMessage) error
}

// Pusher sends a push notification to an account (implemented by push.Sender).
type Pusher interface {
	Notify(ctx context.Context, accountID uuid.UUID, title, body string, data map[string]string) error
}

// reminderLead is how long before the scheduled time the reminder fires.
const reminderLead = 10 * time.Minute

// Service coordinates proposing/accepting schedules and the time-based worker.
type Service struct {
	repo *Repo
	pub  Publisher
	push Pusher
	now  func() time.Time
}

// NewService wires the schedule service. pub/push may be nil.
func NewService(repo *Repo, pub Publisher, push Pusher) *Service {
	return &Service{repo: repo, pub: pub, push: push, now: time.Now}
}

// Propose creates a proposed schedule between a seeker and listener and notifies
// the other party. proposer must be one of the two participants.
func (s *Service) Propose(ctx context.Context, proposer, seekerID, listenerID uuid.UUID, at time.Time, mode string) (Scheduled, error) {
	if proposer != seekerID && proposer != listenerID {
		return Scheduled{}, ErrForbidden
	}
	if !at.After(s.now()) {
		return Scheduled{}, ErrPastTime
	}
	sc, err := s.repo.Create(ctx, Scheduled{
		SeekerID: seekerID, ListenerID: listenerID, ProposedBy: proposer,
		ScheduledAt: at, Mode: mode,
	})
	if err != nil {
		return Scheduled{}, err
	}
	// Notify the OTHER participant that a time was proposed.
	other := seekerID
	if proposer == seekerID {
		other = listenerID
	}
	s.publish(ctx, other, "schedule.proposed", sc)
	return sc, nil
}

// Accept confirms a proposed schedule. Only the participant who did NOT propose
// it may accept.
func (s *Service) Accept(ctx context.Context, accountID, id uuid.UUID) error {
	sc, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if accountID != sc.SeekerID && accountID != sc.ListenerID {
		return ErrForbidden
	}
	if accountID == sc.ProposedBy {
		return ErrForbidden // the proposer can't accept their own proposal
	}
	if err := s.repo.SetStatus(ctx, id, StatusProposed, StatusAccepted); err != nil {
		return err
	}
	s.publish(ctx, sc.ProposedBy, "schedule.accepted", sc)
	return nil
}

// Cancel cancels a proposed/accepted schedule. Either participant may cancel.
func (s *Service) Cancel(ctx context.Context, accountID, id uuid.UUID) error {
	sc, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if accountID != sc.SeekerID && accountID != sc.ListenerID {
		return ErrForbidden
	}
	if sc.Status != StatusProposed && sc.Status != StatusAccepted {
		return ErrState
	}
	if err := s.repo.SetStatus(ctx, id, sc.Status, StatusCancelled); err != nil {
		return err
	}
	// Notify the other participant.
	other := sc.SeekerID
	if accountID == sc.SeekerID {
		other = sc.ListenerID
	}
	s.publish(ctx, other, "schedule.cancelled", sc)
	return nil
}

// Upcoming lists a user's future schedules.
func (s *Service) Upcoming(ctx context.Context, accountID uuid.UUID) ([]Scheduled, error) {
	return s.repo.Upcoming(ctx, accountID)
}

// Tick runs one pass of the time-based worker: send reminders for sessions
// entering the reminder window, and fire connect prompts for due sessions.
// Idempotent via reminded_at / fired_at stamps.
func (s *Service) Tick(ctx context.Context) {
	now := s.now()

	// Reminders: schedules due within the next reminderLead window.
	if rem, err := s.repo.DueForReminder(ctx, now, now.Add(reminderLead)); err == nil {
		for _, sc := range rem {
			s.remind(ctx, sc)
			_ = s.repo.MarkReminded(ctx, sc.ID)
		}
	}

	// Connect: schedules whose time has arrived — prompt the seeker to reconnect
	// with the pinned listener (the app fires a preferred-listener Request, reusing
	// matching + escrow). The listener is nudged to come online.
	if due, err := s.repo.DueForConnect(ctx, now); err == nil {
		for _, sc := range due {
			s.publish(ctx, sc.SeekerID, "schedule.connect", sc)
			s.publish(ctx, sc.ListenerID, "schedule.connect", sc)
			s.notify(ctx, sc.ListenerID, "Time to listen", "Your scheduled session is starting.", sc)
			s.notify(ctx, sc.SeekerID, "Your session is ready", "Tap to reconnect with your listener.", sc)
			_ = s.repo.MarkFired(ctx, sc.ID)
		}
	}
}

// RunWorker drives Tick on an interval until ctx is cancelled.
func (s *Service) RunWorker(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Tick(ctx)
		}
	}
}

func (s *Service) remind(ctx context.Context, sc Scheduled) {
	s.publish(ctx, sc.SeekerID, "schedule.reminder", sc)
	s.publish(ctx, sc.ListenerID, "schedule.reminder", sc)
	mins := int(time.Until(sc.ScheduledAt).Minutes())
	if mins < 0 {
		mins = 0
	}
	body := "Your session starts soon."
	s.notify(ctx, sc.SeekerID, "Upcoming session", body, sc)
	s.notify(ctx, sc.ListenerID, "Upcoming session", body, sc)
}

func (s *Service) publish(ctx context.Context, account uuid.UUID, eventType string, sc Scheduled) {
	if s.pub == nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"type":        eventType,
		"scheduleId":  sc.ID.String(),
		"seekerId":    sc.SeekerID.String(),
		"listenerId":  sc.ListenerID.String(),
		"scheduledAt": sc.ScheduledAt.UTC().Format(time.RFC3339),
		"mode":        sc.Mode,
	})
	_ = s.pub.Publish(ctx, "user:"+account.String(), payload)
}

func (s *Service) notify(ctx context.Context, account uuid.UUID, title, body string, sc Scheduled) {
	if s.push == nil {
		return
	}
	_ = s.push.Notify(ctx, account, title, body, map[string]string{
		"type": "schedule", "scheduleId": sc.ID.String(),
	})
}
