// Command notifier is the re-engagement notification microservice. It broadcasts
// a few warm pushes a day ("You're not alone…") at random times to every
// registered device, via FCM. It shares the DB + push code with the main server
// but runs as its own independently-scalable process (a slot claim in Postgres
// makes running multiple instances safe). Delivery is push — the only channel
// that reaches a backgrounded/closed app.
package main

import (
	"context"
	"log/slog"
	"math/rand"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/hearmeout/hearmeout/services/server/internal/notify"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/db"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/observability"
	"github.com/hearmeout/hearmeout/services/server/internal/push"
)

func main() {
	logger := observability.NewLogger(getenv("ENV", "prod"))
	logger.Info("starting notifier")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		logger.Error("db connect failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	// Push sender: FCM in prod, mock otherwise (so a mis-config never crashes it).
	var notifier push.Notifier = push.NewMockSender(logger)
	if creds := fcmCreds(logger); creds != nil {
		if s, err := push.NewFCMSender(ctx, creds, os.Getenv("FCM_PROJECT_ID")); err == nil {
			notifier = s
			logger.Info("notifier using FCM", "project", os.Getenv("FCM_PROJECT_ID"))
		} else {
			logger.Warn("FCM init failed, using mock", "err", err)
		}
	}

	store := notify.NewStore(pool.Pool)
	bc := notify.NewBroadcaster(store, notifier, logger)

	perDay := getint("NOTIFY_PER_DAY", 3)
	startHour := getint("NOTIFY_START_HOUR", 10) // 10:00 local
	endHour := getint("NOTIFY_END_HOUR", 21)     // 21:00 local
	// Deterministic-per-day seed so all instances plan the SAME slot times and the
	// Postgres slot-claim dedups them; different each day.
	loc := time.Local

	logger.Info("notifier scheduling", "per_day", perDay, "window", strconv.Itoa(startHour)+"-"+strconv.Itoa(endHour))
	run(ctx, logger, bc, perDay, startHour, endHour, loc)
}

// run plans each day's slots and fires them at their times, sleeping in between.
// Survives restarts: past slots for today are skipped, and the DB claim prevents
// re-sending a slot that already went out.
func run(ctx context.Context, logger *slog.Logger, bc *notify.Broadcaster, perDay, startHour, endHour int, loc *time.Location) {
	for {
		now := time.Now().In(loc)
		day := now
		seed := int64(day.Year())*10000 + int64(day.YearDay())
		times := notify.PlanDay(day, perDay, startHour, endHour, rand.New(rand.NewSource(seed)))
		logger.Info("planned day", "date", day.Format("2006-01-02"), "slots", len(times))

		for slot, t := range times {
			if t.Before(now) {
				continue // already passed today (e.g. after a restart)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Until(t)):
				if _, err := bc.Fire(ctx, day, slot); err != nil {
					logger.Info("broadcast error", "err", err)
				}
			}
		}

		// Sleep until just after midnight, then plan the next day.
		next := time.Date(now.Year(), now.Month(), now.Day(), 0, 1, 0, 0, loc).AddDate(0, 0, 1)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
	}
}

// fcmCreds loads the FCM service-account JSON from a file path or an inline env
// var. It is intentionally non-fatal (a missing key must not crash the container)
// but LOUD: a set-but-unreadable file, or no creds at all, is logged at error
// level making the silent fall-back to the MOCK sender (which delivers NO real
// pushes) obvious in the logs instead of a mystery.
func fcmCreds(logger *slog.Logger) []byte {
	if p := os.Getenv("FCM_CREDENTIALS_FILE"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			logger.Error("FCM credentials file unreadable - FALLING BACK TO MOCK sender (no real pushes will be delivered)", "path", p, "err", err)
			return nil
		}
		return b
	}
	if j := os.Getenv("FCM_CREDENTIALS_JSON"); j != "" {
		return []byte(j)
	}
	logger.Error("no FCM credentials configured (FCM_CREDENTIALS_FILE / FCM_CREDENTIALS_JSON both unset) - FALLING BACK TO MOCK sender (no real pushes will be delivered)")
	return nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getint(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
