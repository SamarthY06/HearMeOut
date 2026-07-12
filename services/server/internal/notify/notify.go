// Package notify powers the re-engagement notification microservice: a few warm,
// non-spammy pushes a day reminding people they're not alone. Kept as a library
// (scheduler + broadcaster) so it's unit-testable; the thin binary lives in
// cmd/notifier. Delivery is FCM/APNs push (the only channel that reaches a
// backgrounded/closed app — SSE/websockets can't), broadcast to every device.
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"sort"
	"time"

	"github.com/hearmeout/hearmeout/services/server/internal/devices"
	"github.com/hearmeout/hearmeout/services/server/internal/push"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Messages are warm, rotating re-engagement lines. Kept gentle and hopeful (this
// is an emotional-support app — never guilt-trippy). Rotated by slot.
var Messages = []push.Notification{
	{Title: "You're not alone", Body: "There are people here ready to hear you out. Let's find one together."},
	{Title: "A little space for you", Body: "Whatever's on your mind, someone here is ready to listen. No judgement."},
	{Title: "Take a breath", Body: "You deserve to be heard. A kind listener is just a tap away."},
	{Title: "Still here for you", Body: "If today feels heavy, you don't have to carry it alone. We're here."},
	{Title: "Someone's listening", Body: "A warm, anonymous chat can make the day lighter. Come say hi."},
}

// PlanDay returns n distinct, sorted times on the given day within
// [startHour, endHour) local time, using rng for reproducibility. n is clamped
// to the number of whole hours in the window.
func PlanDay(day time.Time, n, startHour, endHour int, rng *rand.Rand) []time.Time {
	if endHour <= startHour {
		return nil
	}
	windowMins := (endHour - startHour) * 60
	if n > windowMins {
		n = windowMins
	}
	// Pick n distinct minute offsets, then spread by shuffling minute slots.
	chosen := make(map[int]struct{}, n)
	for len(chosen) < n {
		chosen[rng.Intn(windowMins)] = struct{}{}
	}
	mins := make([]int, 0, n)
	for m := range chosen {
		mins = append(mins, m)
	}
	sort.Ints(mins)
	loc := day.Location()
	base := time.Date(day.Year(), day.Month(), day.Day(), startHour, 0, 0, 0, loc)
	out := make([]time.Time, 0, n)
	for _, m := range mins {
		out = append(out, base.Add(time.Duration(m)*time.Minute))
	}
	return out
}

// Store claims a broadcast slot (idempotent across instances) and lists devices.
type Store struct{ pool *pgxpool.Pool }

// NewStore builds a notify Store.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// ClaimSlot atomically reserves (day, slot). Returns true only for the caller
// that inserted the row, so with multiple notifier instances exactly one sends.
func (s *Store) ClaimSlot(ctx context.Context, day time.Time, slot int, message string) (bool, error) {
	ct, err := s.pool.Exec(ctx,
		`INSERT INTO notification_broadcasts (day, slot, message)
		 VALUES ($1, $2, $3) ON CONFLICT (day, slot) DO NOTHING`,
		day.Format("2006-01-02"), slot, message)
	if err != nil {
		return false, fmt.Errorf("notify: claim slot: %w", err)
	}
	return ct.RowsAffected() == 1, nil
}

// PushableDevices returns every registered device (all accounts) for a broadcast.
// DISTINCT collapses rows that share the same platform + token, so a single
// physical device that is (or was) registered under several accounts is pushed to
// ONCE per broadcast instead of once per account row — no duplicate notifications.
// (Upsert also reassigns a token to its current account, so new duplicates don't
// accumulate; this dedupe still guards any pre-existing rows in the table.)
func (s *Store) PushableDevices(ctx context.Context) ([]devices.Device, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT DISTINCT platform, COALESCE(fcm_token,''), COALESCE(voip_token,'')
		   FROM device_tokens WHERE fcm_token IS NOT NULL OR voip_token IS NOT NULL`)
	if err != nil {
		return nil, fmt.Errorf("notify: list devices: %w", err)
	}
	defer rows.Close()
	var out []devices.Device
	for rows.Next() {
		var d devices.Device
		if err := rows.Scan(&d.Platform, &d.FCMToken, &d.VoIPToken); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Broadcaster sends one notification to all devices, claiming the slot first so a
// restart or a second instance never double-sends.
type Broadcaster struct {
	store    *Store
	notifier push.Notifier
	log      *slog.Logger
}

// NewBroadcaster wires a broadcaster.
func NewBroadcaster(store *Store, notifier push.Notifier, log *slog.Logger) *Broadcaster {
	return &Broadcaster{store: store, notifier: notifier, log: log}
}

// Fire broadcasts the message for (day, slot) if not already sent. Best-effort
// per device; returns the number delivered.
func (b *Broadcaster) Fire(ctx context.Context, day time.Time, slot int) (int, error) {
	msg := Messages[slot%len(Messages)]
	claimed, err := b.store.ClaimSlot(ctx, day, slot, msg.Title)
	if err != nil {
		return 0, err
	}
	if !claimed {
		if b.log != nil {
			b.log.Info("notify: slot already sent, skipping", "day", day.Format("2006-01-02"), "slot", slot)
		}
		return 0, nil
	}
	devs, err := b.store.PushableDevices(ctx)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, d := range devs {
		if err := b.notifier.Notify(ctx, d, msg); err != nil {
			if b.log != nil {
				b.log.Warn("notify: send failed", "err", err, "platform", d.Platform)
			}
			continue
		}
		sent++
	}
	if b.log != nil {
		b.log.Info("notify: broadcast", "title", msg.Title, "devices", len(devs), "sent", sent)
	}
	return sent, nil
}
