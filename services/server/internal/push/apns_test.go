package push

import (
	"context"
	"testing"

	"github.com/hearmeout/hearmeout/services/server/internal/devices"
)

// recordingSender is a platformSender that records the platforms it was asked to
// send/notify, so CompositeSender routing can be asserted without real APNs/FCM.
type recordingSender struct {
	sent    []string
	notover []string
}

func (r *recordingSender) Send(_ context.Context, d devices.Device, _ CallPush) error {
	r.sent = append(r.sent, d.Platform)
	return nil
}

func (r *recordingSender) Notify(_ context.Context, d devices.Device, _ Notification) error {
	r.notover = append(r.notover, d.Platform)
	return nil
}

func TestAPNsSender_SkipsNonIOS(t *testing.T) {
	// A zero-value sender (no client) must not be touched for non-iOS / tokenless
	// devices: the guard returns before any push is attempted.
	a := &APNsSender{topic: "me.hearmeout.app"}
	cases := []devices.Device{
		{Platform: "android", FCMToken: "tok"}, // wrong platform
		{Platform: "ios", FCMToken: ""},        // no token
	}
	for _, d := range cases {
		if err := a.Send(context.Background(), d, CallPush{Type: "incoming_call"}); err != nil {
			t.Errorf("Send(%+v) = %v, want nil (no-op)", d, err)
		}
		if err := a.Notify(context.Background(), d, Notification{Title: "hi"}); err != nil {
			t.Errorf("Notify(%+v) = %v, want nil (no-op)", d, err)
		}
	}
}

func TestCompositeSender_RoutesByPlatform(t *testing.T) {
	fcm := &recordingSender{}
	apns := &recordingSender{}
	c := NewCompositeSender(fcm, apns)

	ios := devices.Device{Platform: "ios", FCMToken: "apns-tok"}
	android := devices.Device{Platform: "android", FCMToken: "fcm-tok"}
	other := devices.Device{Platform: "web", FCMToken: "x"}

	_ = c.Send(context.Background(), ios, CallPush{})
	_ = c.Send(context.Background(), android, CallPush{})
	_ = c.Send(context.Background(), other, CallPush{})
	_ = c.Notify(context.Background(), ios, Notification{})
	_ = c.Notify(context.Background(), android, Notification{})

	if len(apns.sent) != 1 || apns.sent[0] != "ios" {
		t.Errorf("apns.sent = %v, want [ios]", apns.sent)
	}
	if len(fcm.sent) != 1 || fcm.sent[0] != "android" {
		t.Errorf("fcm.sent = %v, want [android]", fcm.sent)
	}
	if len(apns.notover) != 1 || apns.notover[0] != "ios" {
		t.Errorf("apns.notover = %v, want [ios]", apns.notover)
	}
	if len(fcm.notover) != 1 || fcm.notover[0] != "android" {
		t.Errorf("fcm.notover = %v, want [android]", fcm.notover)
	}
}
