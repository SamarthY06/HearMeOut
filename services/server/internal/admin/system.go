package admin

import (
	"net/http"
	"time"

	"github.com/hearmeout/hearmeout/services/server/internal/platform/observability"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// System carries the read-only runtime/config info (plus the redis + db handles)
// that the operator console's System page needs. It's injected so the admin
// package stays decoupled from the config package.
type System struct {
	StartedAt    time.Time
	Version      string
	Env          string
	AIEnabled    bool
	PaymentsMode string // live | test | disabled
	Rdb          redis.UniversalClient
	Pool         *pgxpool.Pool
}

func okStr(ok bool) string {
	if ok {
		return "ok"
	}
	return "down"
}

// system reports overall health, config flags, live counters and recent errors.
func (h *Handler) system(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s := h.sys

	dbOK := s.Pool != nil && s.Pool.Ping(ctx) == nil
	redisOK := s.Rdb != nil && s.Rdb.Ping(ctx).Err() == nil

	var active, online int
	if st, err := h.repo.Stats(ctx); err == nil {
		active = st.ActiveSessions
		online = st.OnlineListeners
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"started_at": s.StartedAt,
		"uptime_sec": int(time.Since(s.StartedAt).Seconds()),
		"version":    s.Version,
		"env":        s.Env,
		"health": map[string]string{
			"database": okStr(dbOK),
			"redis":    okStr(redisOK),
		},
		"flags": map[string]any{
			"ai_enabled":    s.AIEnabled,
			"payments_mode": s.PaymentsMode,
		},
		"counters": map[string]any{
			"active_sessions":  active,
			"online_listeners": online,
		},
		"recent_errors": observability.RecentErrors(50),
	})
}
