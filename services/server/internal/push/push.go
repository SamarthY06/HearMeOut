// Package push delivers high-priority "incoming call" notifications that wake a
// listener's phone even when the app is backgrounded or killed. Real FCM/APNs
// providers plug in behind Sender; a mock is used until credentials exist.
package push

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/devices"
)

const callRingTTLSec = 20

// CallPush is the wake payload for an incoming call.
type CallPush struct {
	Type         string `json:"type"` // "incoming_call"
	SessionID    string `json:"sessionId"`
	CallerAlias  string `json:"callerAlias"`
	ExpiresInSec int    `json:"expiresInSec"`
}

// Sender delivers a push to a single device. Implementations: mock (dev),
// FCM (Android high-priority data), APNs VoIP (iOS PushKit).
type Sender interface {
	Send(ctx context.Context, device devices.Device, payload CallPush) error
}

// Notification is a user-visible tray message (re-engagement pings, etc.) — a
// title + body, unlike the silent high-priority CallPush. Data is an optional
// routing payload delivered alongside the tray message (string values only) so a
// tap can deep-link the client to the right place (e.g. a pending match offer);
// when it is set the message is sent high-priority so a backgrounded/killed
// Android app still wakes and renders it.
type Notification struct {
	Title string            `json:"title"`
	Body  string            `json:"body"`
	Data  map[string]string `json:"data,omitempty"`
}

// Notifier delivers a visible tray notification to a single device. Implemented
// by FCMSender (Android); a mock is used in dev/test.
type Notifier interface {
	Notify(ctx context.Context, device devices.Device, n Notification) error
}

// DeviceLister loads a user's registered devices (implemented by devices.Repo).
type DeviceLister interface {
	ListByAccount(ctx context.Context, accountID uuid.UUID) ([]devices.Device, error)
}

// DefaultMaxInFlight is the default ceiling on concurrent NotifyAccount calls.
const DefaultMaxInFlight = 64

// shedLogInterval rate-limits the "push shed" warning so a sustained overload
// logs a periodic summary instead of one line per dropped push.
const shedLogInterval = 10 * time.Second

// Pusher wakes a callee's devices for an incoming call.
//
// NotifyAccount is bounded: callers fire it from their own goroutines with no
// ceiling, so the pusher holds a semaphore of maxInFlight slots. When every slot
// is busy the notification is SHED (dropped, counted, logged at Warn at most
// once per shedLogInterval) and NotifyAccount returns immediately. Tray pushes
// are best-effort by design (the in-app realtime channel is the primary path),
// so shedding under overload is preferable to unbounded goroutines, FCM/APNs
// HTTP requests and FDs. Wake (incoming-call ring) is not shed.
type Pusher struct {
	lister DeviceLister
	sender Sender
	logger *slog.Logger

	slots       chan struct{} // semaphore for NotifyAccount
	shed        atomic.Int64  // total notifications shed since start
	shedLogged  atomic.Int64  // shed count at the last warning
	lastShedLog atomic.Int64  // unix nanos of the last warning
}

// NewPusher wires the pusher with DefaultMaxInFlight notification slots.
func NewPusher(lister DeviceLister, sender Sender, logger *slog.Logger) *Pusher {
	return &Pusher{lister: lister, sender: sender, logger: logger,
		slots: make(chan struct{}, DefaultMaxInFlight)}
}

// SetMaxInFlight resizes the NotifyAccount concurrency ceiling (n <= 0 keeps the
// default). Call during wiring, before the pusher is shared.
func (p *Pusher) SetMaxInFlight(n int) {
	if n <= 0 {
		n = DefaultMaxInFlight
	}
	p.slots = make(chan struct{}, n)
}

// Shed reports how many notifications were dropped because the pusher was at
// its concurrency ceiling.
func (p *Pusher) Shed() int64 { return p.shed.Load() }

// recordShed counts a dropped notification and emits a rate-limited warning.
func (p *Pusher) recordShed() {
	total := p.shed.Add(1)
	if p.logger == nil {
		return
	}
	now := time.Now().UnixNano()
	last := p.lastShedLog.Load()
	if now-last < int64(shedLogInterval) || !p.lastShedLog.CompareAndSwap(last, now) {
		return
	}
	prev := p.shedLogged.Swap(total)
	p.logger.Warn("push: at concurrency ceiling, shedding notifications",
		"shed_since_last_log", total-prev, "shed_total", total, "max_in_flight", cap(p.slots))
}

// Wake sends an incoming-call push to every device the callee has registered.
// It is best-effort: individual failures are logged, not propagated.
func (p *Pusher) Wake(ctx context.Context, calleeID, sessionID uuid.UUID, callerAlias string) {
	devs, err := p.lister.ListByAccount(ctx, calleeID)
	if err != nil {
		if p.logger != nil {
			p.logger.Warn("push: list devices failed", "err", err, "callee", calleeID)
		}
		return
	}
	payload := CallPush{
		Type:         "incoming_call",
		SessionID:    sessionID.String(),
		CallerAlias:  callerAlias,
		ExpiresInSec: callRingTTLSec,
	}
	for _, d := range devs {
		if err := p.sender.Send(ctx, d, payload); err != nil && p.logger != nil {
			p.logger.Warn("push: send failed", "err", err, "platform", d.Platform)
		}
	}
}

// NotifyAccount delivers a visible tray notification to every device an account
// has registered. Best-effort: individual failures are logged, not propagated.
// No-op if the underlying sender cannot emit visible notifications (a silent
// call-only sender), so callers never need to know the provider shape.
// Bounded: when maxInFlight notifications are already in progress this one is
// shed and the call returns at once (see Pusher).
func (p *Pusher) NotifyAccount(ctx context.Context, accountID uuid.UUID, n Notification) {
	notifier, ok := p.sender.(Notifier)
	if !ok {
		return
	}
	if p.slots != nil {
		select {
		case p.slots <- struct{}{}:
			defer func() { <-p.slots }()
		default:
			p.recordShed()
			return
		}
	}
	devs, err := p.lister.ListByAccount(ctx, accountID)
	if err != nil {
		if p.logger != nil {
			p.logger.Warn("push: list devices failed", "err", err, "account", accountID)
		}
		return
	}
	for _, d := range devs {
		if err := notifier.Notify(ctx, d, n); err != nil && p.logger != nil {
			p.logger.Warn("push: notify failed", "err", err, "platform", d.Platform)
		}
	}
}

// MockSender logs pushes and records them for assertions. Dev/test only.
type MockSender struct {
	logger *slog.Logger
	mu     sync.Mutex
	Sent   []SentPush
	Notifs []Notification
}

// SentPush captures a delivered mock push.
type SentPush struct {
	Device  devices.Device
	Payload CallPush
}

// NewMockSender builds a mock sender.
func NewMockSender(logger *slog.Logger) *MockSender { return &MockSender{logger: logger} }

// Send records and logs the push.
func (m *MockSender) Send(_ context.Context, device devices.Device, payload CallPush) error {
	m.mu.Lock()
	m.Sent = append(m.Sent, SentPush{Device: device, Payload: payload})
	m.mu.Unlock()
	if m.logger != nil {
		m.logger.Info("mock push sent", "platform", device.Platform,
			"session", payload.SessionID, "caller", payload.CallerAlias)
	}
	return nil
}

// Count returns how many pushes were sent (test helper).
func (m *MockSender) Count() int { m.mu.Lock(); defer m.mu.Unlock(); return len(m.Sent) }

// Notify records a visible notification (mock).
func (m *MockSender) Notify(_ context.Context, device devices.Device, n Notification) error {
	m.mu.Lock()
	m.Notifs = append(m.Notifs, n)
	m.mu.Unlock()
	if m.logger != nil {
		m.logger.Info("mock notification sent", "platform", device.Platform, "title", n.Title)
	}
	return nil
}

// NotifCount returns how many notifications were sent (test helper).
func (m *MockSender) NotifCount() int { m.mu.Lock(); defer m.mu.Unlock(); return len(m.Notifs) }
