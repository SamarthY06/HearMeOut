package push

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/devices"
)

type fakeLister struct {
	devices []devices.Device
	err     error
}

func (f fakeLister) ListByAccount(context.Context, uuid.UUID) ([]devices.Device, error) {
	return f.devices, f.err
}

func TestPusher_WakesAllDevices(t *testing.T) {
	lister := fakeLister{devices: []devices.Device{
		{Platform: "android", FCMToken: "fcm1"},
		{Platform: "ios", VoIPToken: "voip1"},
	}}
	sender := NewMockSender(nil)
	p := NewPusher(lister, sender, nil)

	sid := uuid.New()
	p.Wake(context.Background(), uuid.New(), sid, "Calm River 1")

	if sender.Count() != 2 {
		t.Fatalf("sent = %d, want 2", sender.Count())
	}
	for _, s := range sender.Sent {
		if s.Payload.Type != "incoming_call" {
			t.Errorf("payload type = %q, want incoming_call", s.Payload.Type)
		}
		if s.Payload.SessionID != sid.String() {
			t.Errorf("payload session = %q, want %q", s.Payload.SessionID, sid)
		}
		if s.Payload.CallerAlias != "Calm River 1" {
			t.Errorf("caller alias = %q", s.Payload.CallerAlias)
		}
		if s.Payload.ExpiresInSec != callRingTTLSec {
			t.Errorf("expires = %d, want %d", s.Payload.ExpiresInSec, callRingTTLSec)
		}
	}
}

func TestPusher_NoDevices(t *testing.T) {
	sender := NewMockSender(nil)
	p := NewPusher(fakeLister{}, sender, nil)
	p.Wake(context.Background(), uuid.New(), uuid.New(), "x")
	if sender.Count() != 0 {
		t.Errorf("sent = %d, want 0", sender.Count())
	}
}

func TestPusher_ListErrorIsSwallowed(t *testing.T) {
	sender := NewMockSender(nil)
	p := NewPusher(fakeLister{err: errors.New("db down")}, sender, nil)
	// must not panic and must not send
	p.Wake(context.Background(), uuid.New(), uuid.New(), "x")
	if sender.Count() != 0 {
		t.Errorf("sent = %d, want 0 on lister error", sender.Count())
	}
}
