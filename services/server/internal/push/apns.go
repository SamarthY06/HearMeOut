package push

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/hearmeout/hearmeout/services/server/internal/devices"
	"github.com/sideshow/apns2"
	"github.com/sideshow/apns2/token"
)

// APNsSender delivers pushes to iOS devices via Apple Push Notification service
// (token-based .p8 auth over HTTP/2). The iOS app registers its raw APNs device
// token in the FCMToken field (Platform=="ios"), so that's what we push to.
type APNsSender struct {
	client *apns2.Client
	topic  string // the app bundle id, e.g. me.hearmeout.app
	logger *slog.Logger
}

// NewAPNsSender builds an APNs sender from a token-auth signing key (.p8 bytes),
// its Key ID + Team ID, the APNs topic (bundle id), and the environment flag
// (production => api.push.apple.com, else the sandbox host).
func NewAPNsSender(keyBytes []byte, keyID, teamID, topic string, production bool) (*APNsSender, error) {
	authKey, err := token.AuthKeyFromBytes(keyBytes)
	if err != nil {
		return nil, fmt.Errorf("apns: auth key: %w", err)
	}
	tok := &token.Token{AuthKey: authKey, KeyID: keyID, TeamID: teamID}
	client := apns2.NewTokenClient(tok)
	if production {
		client = client.Production()
	} else {
		client = client.Development()
	}
	return &APNsSender{client: client, topic: topic}, nil
}

// SetLogger attaches a logger for soft-failure diagnostics (invalid tokens).
func (a *APNsSender) SetLogger(l *slog.Logger) { a.logger = l }

// Send delivers the incoming-call push to an iOS device. Non-iOS or token-less
// devices are skipped (Android uses FCM).
func (a *APNsSender) Send(ctx context.Context, device devices.Device, payload CallPush) error {
	if device.Platform != "ios" || device.FCMToken == "" {
		return nil
	}
	aps := map[string]any{
		"alert": map[string]string{
			"title": "Incoming call",
			"body":  fmt.Sprintf("%s wants to talk", payload.CallerAlias),
		},
		"sound": "default",
	}
	body := map[string]any{
		"aps":          aps,
		"type":         payload.Type,
		"sessionId":    payload.SessionID,
		"callerAlias":  payload.CallerAlias,
		"expiresInSec": payload.ExpiresInSec,
	}
	n := &apns2.Notification{
		DeviceToken: device.FCMToken,
		Topic:       a.topic,
		Priority:    apns2.PriorityHigh,
		PushType:    apns2.PushTypeAlert,
		Payload:     body,
	}
	return a.push(ctx, n, device)
}

// Notify delivers a visible tray notification (title + body) to an iOS device.
// Non-iOS or token-less devices are skipped.
func (a *APNsSender) Notify(ctx context.Context, device devices.Device, notif Notification) error {
	if device.Platform != "ios" || device.FCMToken == "" {
		return nil
	}
	body := map[string]any{
		"aps": map[string]any{
			"alert": map[string]string{"title": notif.Title, "body": notif.Body},
			"sound": "default",
		},
	}
	// Ride the routing payload along as custom top-level keys (next to "aps") so a
	// tap can deep-link the client (e.g. to a pending match offer), mirroring the
	// data block the Android/FCM notification carries.
	for k, v := range notif.Data {
		if k != "aps" {
			body[k] = v
		}
	}
	n := &apns2.Notification{
		DeviceToken: device.FCMToken,
		Topic:       a.topic,
		Priority:    apns2.PriorityHigh,
		PushType:    apns2.PushTypeAlert,
		Payload:     body,
	}
	return a.push(ctx, n, device)
}

// push sends the notification and normalizes APNs responses. A stale/invalid
// device token (HTTP 410 Unregistered, or 400 BadDeviceToken) is treated as a
// soft failure: logged, not hard-errored, so a dead token never fails a wake.
func (a *APNsSender) push(ctx context.Context, n *apns2.Notification, device devices.Device) error {
	resp, err := a.client.PushWithContext(ctx, n)
	if err != nil {
		return fmt.Errorf("apns: push: %w", err)
	}
	if resp.Sent() {
		return nil
	}
	if resp.StatusCode == 410 || resp.Reason == apns2.ReasonUnregistered || resp.Reason == apns2.ReasonBadDeviceToken {
		if a.logger != nil {
			a.logger.Info("apns: stale device token, skipping",
				"status", resp.StatusCode, "reason", resp.Reason)
		}
		return nil
	}
	return fmt.Errorf("apns: status %d: %s", resp.StatusCode, resp.Reason)
}
