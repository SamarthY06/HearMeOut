package push

import (
	"context"

	"github.com/hearmeout/hearmeout/services/server/internal/devices"
)

// platformSender is a Sender that also emits visible notifications. Both
// FCMSender and APNsSender satisfy it.
type platformSender interface {
	Sender
	Notify(ctx context.Context, device devices.Device, n Notification) error
}

// CompositeSender routes a push to the right provider by device platform:
// android -> FCM, ios -> APNs. Each underlying sender also no-ops for the wrong
// platform, so routing is a fast-path, not a correctness requirement.
type CompositeSender struct {
	fcm  platformSender
	apns platformSender
}

// NewCompositeSender wires an FCM (android) + APNs (ios) sender behind one
// Sender/Notifier. Either may be nil (that platform is then a no-op).
func NewCompositeSender(fcm, apns platformSender) *CompositeSender {
	return &CompositeSender{fcm: fcm, apns: apns}
}

// Send routes the call push to the provider matching the device platform.
func (c *CompositeSender) Send(ctx context.Context, device devices.Device, payload CallPush) error {
	if s := c.route(device.Platform); s != nil {
		return s.Send(ctx, device, payload)
	}
	return nil
}

// Notify routes the visible notification to the provider matching the platform.
func (c *CompositeSender) Notify(ctx context.Context, device devices.Device, n Notification) error {
	if s := c.route(device.Platform); s != nil {
		return s.Notify(ctx, device, n)
	}
	return nil
}

func (c *CompositeSender) route(platform string) platformSender {
	switch platform {
	case "ios":
		return c.apns
	case "android":
		return c.fcm
	default:
		return nil
	}
}
