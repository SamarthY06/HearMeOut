package admin

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/hearmeout/hearmeout/services/server/internal/auth"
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
	MasterOTPEnv string // boot-time MASTER_OTP env value ("" = unset at boot)
	SMSProvider  string
	AIEnabled    bool
	PaymentsMode string // live | test | disabled
	Rdb          redis.UniversalClient
	Pool         *pgxpool.Pool
}

// masterState reports whether the demo master OTP is currently active and where
// that state comes from: "runtime" (admin override in Redis), "env" (boot value,
// no override), or "off".
func (s *System) masterState(ctx context.Context) (bool, string) {
	if v, err := s.Rdb.Get(ctx, auth.MasterOTPKey).Result(); err == nil {
		return v != "", "runtime"
	}
	if s.MasterOTPEnv != "" {
		return true, "env"
	}
	return false, "off"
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
	masterOn, masterSrc := s.masterState(ctx)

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
			"master_otp_enabled": masterOn,
			"master_otp_source":  masterSrc,
			"sms_provider":       s.SMSProvider,
			"ai_enabled":         s.AIEnabled,
			"payments_mode":      s.PaymentsMode,
		},
		"counters": map[string]any{
			"active_sessions":  active,
			"online_listeners": online,
		},
		"recent_errors": observability.RecentErrors(50),
	})
}

// toggleMasterOTP turns the demo master OTP on/off at runtime (Redis override),
// so an operator can disable the login backdoor before launch without a redeploy.
func (h *Handler) toggleMasterOTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool   `json:"enabled"`
		Code    string `json:"code"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx := r.Context()

	val := ""
	if body.Enabled {
		val = strings.TrimSpace(body.Code)
		if val == "" {
			val = h.sys.MasterOTPEnv // fall back to the boot-time code
		}
		if val == "" {
			writeErr(w, http.StatusBadRequest, "invalid_input", "provide a code to enable the master OTP")
			return
		}
	}
	if err := h.sys.Rdb.Set(ctx, auth.MasterOTPKey, val, 0).Err(); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not update master OTP")
		return
	}

	p := principal(ctx)
	action := "master_otp_disable"
	if body.Enabled {
		action = "master_otp_enable"
	}
	h.repo.Audit(ctx, p.ID, action, "", clientIP(r))

	on, src := h.sys.masterState(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"master_otp_enabled": on, "master_otp_source": src})
}
