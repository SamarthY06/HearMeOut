package session

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// fakeAgreement stubs per-role agreement acceptance. seeker/listener are the
// booleans returned to the service.
type fakeAgreement struct{ seeker, listener bool }

func (f fakeAgreement) SeekerAgreementAccepted(_ context.Context, _ uuid.UUID) (bool, error) {
	return f.seeker, nil
}
func (f fakeAgreement) ListenerAgreementAccepted(_ context.Context, _ uuid.UUID) (bool, error) {
	return f.listener, nil
}

// A seeker who hasn't accepted the seeker agreement is rejected before any
// matcher/wallet work — the consent check is the first gate in Request. No DB or
// Redis needed: the early return never touches the repo or matcher.
func TestRequest_SeekerAgreementGate(t *testing.T) {
	ctx := context.Background()
	seeker := uuid.New()
	svc := NewService(NewRepo(nil), NewMatcher(nil), nil, nil)
	svc.SetAgreementGate(fakeAgreement{seeker: false, listener: true})

	if _, err := svc.Request(ctx, seeker, "chat", "", nil, nil, nil); !errors.Is(err, ErrSeekerAgreementRequired) {
		t.Fatalf("request without seeker agreement = %v, want ErrSeekerAgreementRequired", err)
	}
}

// ListenerAgreementAccepted (the go-online consent gate the handler calls)
// reflects the gate, and defaults to true when no gate is configured.
func TestListenerAgreementAccepted(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()

	blocked := NewService(NewRepo(nil), NewMatcher(nil), nil, nil)
	blocked.SetAgreementGate(fakeAgreement{seeker: true, listener: false})
	if ok, err := blocked.ListenerAgreementAccepted(ctx, id); err != nil || ok {
		t.Fatalf("listener not accepted: got (%v,%v), want (false,nil)", ok, err)
	}

	allowed := NewService(NewRepo(nil), NewMatcher(nil), nil, nil)
	allowed.SetAgreementGate(fakeAgreement{seeker: true, listener: true})
	if ok, err := allowed.ListenerAgreementAccepted(ctx, id); err != nil || !ok {
		t.Fatalf("listener accepted: got (%v,%v), want (true,nil)", ok, err)
	}

	// No gate configured -> enforcement disabled (reports accepted).
	off := NewService(NewRepo(nil), NewMatcher(nil), nil, nil)
	if ok, err := off.ListenerAgreementAccepted(ctx, id); err != nil || !ok {
		t.Fatalf("no gate: got (%v,%v), want (true,nil)", ok, err)
	}
}
