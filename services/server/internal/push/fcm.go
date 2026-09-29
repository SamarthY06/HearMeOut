package push

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/hearmeout/hearmeout/services/server/internal/devices"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const fcmScope = "https://www.googleapis.com/auth/firebase.messaging"

// FCMSender delivers pushes via the FCM HTTP v1 API. Android receives a
// high-priority data message so a killed/locked app can wake for the call.
type FCMSender struct {
	client    *http.Client
	endpoint  string
	projectID string
}

// NewFCMSender builds an FCM sender from a service-account credentials JSON.
func NewFCMSender(ctx context.Context, credentialsJSON []byte, projectID string) (*FCMSender, error) {
	creds, err := google.CredentialsFromJSON(ctx, credentialsJSON, fcmScope)
	if err != nil {
		return nil, fmt.Errorf("fcm: credentials: %w", err)
	}
	client := &http.Client{
		Transport: &oauth2.Transport{Source: creds.TokenSource, Base: newFCMTransport()},
		Timeout:   10 * time.Second,
	}
	return &FCMSender{
		client:    client,
		endpoint:  fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", projectID),
		projectID: projectID,
	}, nil
}

// newFCMTransport returns a pooled transport for fcm.googleapis.com. The default
// transport keeps only 2 idle conns per host, so a push burst re-dials TCP + TLS
// per request and churns FDs. MaxConnsPerHost bounds total conns (FCM speaks
// HTTP/2, so most traffic multiplexes onto a few); the client's 10s timeout
// still bounds each request, including time spent waiting for a conn.
func newFCMTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 100
	t.MaxIdleConnsPerHost = 100
	t.MaxConnsPerHost = 32
	t.IdleConnTimeout = 90 * time.Second
	t.TLSHandshakeTimeout = 10 * time.Second
	return t
}

// Send delivers the call push to an Android device. Non-Android or token-less
// devices are skipped (iOS uses APNs, added later).
func (f *FCMSender) Send(ctx context.Context, device devices.Device, payload CallPush) error {
	if device.Platform != "android" || device.FCMToken == "" {
		return nil
	}
	body, err := json.Marshal(buildFCMMessage(device.FCMToken, payload))
	if err != nil {
		return fmt.Errorf("fcm: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("fcm: request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm: send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<12))
		return fmt.Errorf("fcm: status %d: %s", resp.StatusCode, string(b))
	}
	return nil
}

// Notify delivers a visible tray notification (title + body) to an Android
// device. Non-Android or token-less devices are skipped.
func (f *FCMSender) Notify(ctx context.Context, device devices.Device, n Notification) error {
	if device.Platform != "android" || device.FCMToken == "" {
		return nil
	}
	body, err := json.Marshal(buildFCMNotify(device.FCMToken, n))
	if err != nil {
		return fmt.Errorf("fcm: marshal notify: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("fcm: notify request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm: notify send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<12))
		return fmt.Errorf("fcm: notify status %d: %s", resp.StatusCode, string(b))
	}
	return nil
}

// buildFCMMessage assembles a high-priority incoming-call message. It carries
// BOTH a notification block (title + body) so Android's system tray renders the
// call even when the app is backgrounded or killed, AND the data payload the
// client turns into the native incoming-call UI / ring routing when it is alive.
// Data values must be strings.
func buildFCMMessage(token string, p CallPush) map[string]any {
	return map[string]any{
		"message": map[string]any{
			"token": token,
			"android": map[string]any{
				"priority": "high",
			},
			"notification": map[string]string{
				"title": "Incoming call",
				"body":  fmt.Sprintf("%s wants to talk", p.CallerAlias),
			},
			"data": map[string]string{
				"type":         p.Type,
				"sessionId":    p.SessionID,
				"callerAlias":  p.CallerAlias,
				"expiresInSec": strconv.Itoa(p.ExpiresInSec),
			},
		},
	}
}

// buildFCMNotify assembles a visible tray notification. Like the incoming-call
// message it carries a notification block (so a backgrounded/killed Android app
// renders it in the system tray) and, when the notification has a routing Data
// payload, the data alongside it plus high priority so the phone wakes promptly
// and a tap can deep-link the client (e.g. straight to a pending match offer). A
// bodiless notification (no Data) stays normal priority. Data values are strings.
func buildFCMNotify(token string, n Notification) map[string]any {
	priority := "normal"
	if len(n.Data) > 0 {
		priority = "high"
	}
	msg := map[string]any{
		"token":        token,
		"notification": map[string]string{"title": n.Title, "body": n.Body},
		"android":      map[string]any{"priority": priority},
	}
	if len(n.Data) > 0 {
		msg["data"] = n.Data
	}
	return map[string]any{"message": msg}
}
