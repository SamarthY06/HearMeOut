#!/usr/bin/env bash
# ─────────────────────────────────────────────────────────────────────
# Matching/calls end-to-end: emulator + APK + one or more headless listener
# bots. The seeker is driven by Maestro; the listener(s) are listener_bot.mjs.
#
# Parameterized by env:
#   FLOW=<flow>.yaml         which Maestro flow to run (default matching_flow.yaml)
#   PRECREATE_SEEKER=0|1     0 = real signup via the wizard (default 1)
#   BOTS="spec;spec;..."     each spec: phone|gender|alias|behavior|rating|sessions
#                            behavior = accept | decline | idle
#                            (empty BOTS = no listeners online)
# ─────────────────────────────────────────────────────────────────────
# Note: no `-u` — empty bot arrays (no-listener scenario) must not error.
set -eo pipefail

export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home}"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/emulator:$ANDROID_HOME/platform-tools:$ANDROID_HOME/cmdline-tools/latest/bin:$HOME/.maestro/bin:$PATH"

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_DIR="$(cd "$SCRIPT_DIR/../../.." && pwd)"
APK_PATH="${APK_PATH:-$REPO_DIR/apps/mobile/android/app/build/outputs/apk/release/app-release.apk}"
OTP_FILE="/tmp/hmo_maestro_otp.txt"

SEEKER_PHONE="+918099900001"
HMAC_KEY="devhmacsecret"
PG="hearmeout-postgres-1"
RD="hearmeout-redis-1"
# Default: a single accepting, female listener.
BOTS="${BOTS-+918099900042|female|BotListener|accept|0|0}"

hexof() { echo -n "$1" | openssl dgst -sha256 -hmac "$HMAC_KEY" -binary | xxd -p -c 256; }
SEEKER_HEX=$(hexof "$SEEKER_PHONE")

# Parse BOTS specs.
BOT_SPECS=()
if [ -n "$BOTS" ]; then IFS=';' read -ra BOT_SPECS <<< "$BOTS"; fi

echo "===== HearMeOut E2E ====="
echo "Seeker: $SEEKER_PHONE"
echo "Bots:   ${BOTS:-<none>}"
echo "Flow:   ${FLOW:-matching_flow.yaml}   PrecreateSeeker: ${PRECREATE_SEEKER:-1}"
echo ""

if [ "${REUSE_EMULATOR:-0}" = "1" ]; then
  # ── Reuse an already-running (visible) emulator + its installed app ──
  # Lets you WATCH the flow on a visible window. Skips kill/boot/install.
  echo "==> REUSE_EMULATOR=1: using the running emulator (no boot/install)."
  EMU_PID=""   # empty so the cleanup trap never kills the visible emulator
  adb start-server 2>/dev/null
  BOOT_VAL=$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r\n' || true)
  [ "$BOOT_VAL" = "1" ] || { echo "ERROR: no running emulator/device found"; exit 1; }
  adb shell pm grant com.hearmeout.app android.permission.RECORD_AUDIO 2>/dev/null || true
else
# ── 1. Kill stale emulators ──────────────────────────────────────────
echo "==> Cleaning up..."
pkill -9 -f "qemu-system-aarch64" 2>/dev/null || true
adb kill-server 2>/dev/null || true
sleep 2

# ── 2. Start emulator ────────────────────────────────────────────────
echo "==> Starting Android emulator..."
emulator -avd hmo_test -no-window -no-audio -gpu swiftshader_indirect \
  -no-boot-anim -no-metrics 2>/tmp/emu_out.log &
EMU_PID=$!
adb start-server 2>/dev/null
TRIES=0
while [ $TRIES -lt 60 ]; do
  if ! kill -0 $EMU_PID 2>/dev/null; then echo "   emulator died"; tail -5 /tmp/emu_out.log; exit 1; fi
  BOOT_VAL=$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r\n' || true)
  [ "$BOOT_VAL" = "1" ] && { echo "   booted after ~$((TRIES*3))s"; break; }
  TRIES=$((TRIES+1)); sleep 3
done
[ "$BOOT_VAL" = "1" ] || { echo "ERROR: emulator did not boot"; exit 1; }

# ── 3. Install APK ───────────────────────────────────────────────────
echo "==> Installing APK..."
adb uninstall com.hearmeout.app 2>/dev/null || true
adb install -r "$APK_PATH"
adb shell pm grant com.hearmeout.app android.permission.RECORD_AUDIO 2>/dev/null || true
fi

# ── 3b. Seed selfie image for onboarding ─────────────────────────────
echo "==> Seeding selfie image..."
SELFIE_SRC="/tmp/hmo_seed_selfie.jpg"
SELFIE_PNG="$REPO_DIR/apps/mobile/assets/images/icon.png"
if command -v sips >/dev/null 2>&1 && [ -f "$SELFIE_PNG" ]; then
  sips -s format jpeg -z 480 480 "$SELFIE_PNG" --out "$SELFIE_SRC" >/dev/null 2>&1
fi
adb push "$SELFIE_SRC" /sdcard/Pictures/hmo_seed_selfie.jpg 2>/dev/null || true
adb shell am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE \
  -d file:///sdcard/Pictures/hmo_seed_selfie.jpg 2>/dev/null || true

# ── 4. Clean test accounts + flush Redis ─────────────────────────────
echo "==> Cleaning test accounts..."
IN_LIST="decode('$SEEKER_HEX','hex')"
for spec in "${BOT_SPECS[@]}"; do
  IFS='|' read -ra F <<< "$spec"
  IN_LIST+=",decode('$(hexof "${F[0]}")','hex')"
done
docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=0 >/dev/null 2>&1 <<SQL || true
DELETE FROM session_feedback WHERE rater_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN_LIST)) OR ratee_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN_LIST));
DELETE FROM messages WHERE session_id IN (SELECT id FROM sessions WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN_LIST)) OR listener_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN_LIST)));
DELETE FROM sessions WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN_LIST)) OR listener_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN_LIST));
DELETE FROM accounts WHERE phone_hash IN ($IN_LIST);
SQL

echo "==> Flushing Redis..."
docker exec "$RD" redis-cli FLUSHDB >/dev/null

# ── 5. Pre-create bot listeners ──────────────────────────────────────
for spec in "${BOT_SPECS[@]}"; do
  IFS='|' read -ra F <<< "$spec"
  ph="${F[0]}"; gen="${F[1]:-female}"; al="${F[2]:-Listener}"; rt="${F[4]:-0}"; ns="${F[5]:-0}"
  hx=$(hexof "$ph")
  echo "   + listener $al ($gen, rating=$rt, sessions=$ns)"
  docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=1 >/dev/null <<SQL
WITH acct AS (
  INSERT INTO accounts (phone_hash, role, verification_status)
  VALUES (decode('$hx','hex'), 'listener', 'verified') RETURNING id)
INSERT INTO profiles (account_id, alias, gender, languages, topics, onboarded)
SELECT id, '$al', '$gen'::gender_type, ARRAY['English'], ARRAY['Stress'], true FROM acct;
INSERT INTO listeners (account_id, bio, verification_status, rating, total_sessions)
SELECT id, 'I am here to listen.', 'verified', $rt, $ns FROM accounts WHERE phone_hash=decode('$hx','hex');
SQL
done

# Optionally seed the directory listeners (for Browse listeners / discovery).
if [ "${SEED:-0}" = "1" ]; then
  echo "==> Seeding directory listeners..."
  docker exec -i "$PG" >/dev/null 2>&1 psql -U hmo -d hearmeout -c "SELECT 1" || true
  docker exec hearmeout-server-1 /seed 2>/dev/null || echo "   (seed skipped)"
fi

# Pre-create the seeker as onboarded+verified UNLESS the flow does real signup.
if [ "${PRECREATE_SEEKER:-1}" = "1" ]; then
docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=1 >/dev/null <<SQL
WITH acct AS (
  INSERT INTO accounts (phone_hash, role, verification_status, email, email_verified)
  VALUES (decode('$SEEKER_HEX','hex'), 'seeker', 'verified', 'maestro-seeker@test.app', true) RETURNING id)
INSERT INTO profiles (account_id, alias, gender, languages, topics, onboarded)
SELECT id, 'MaestroSeeker', 'male'::gender_type, ARRAY['English'], ARRAY['Stress'], true FROM acct;
SQL
else
  echo "   (seeker will sign up via the app)"
fi

# Fund the seeker's wallet so the ₹50 paywall doesn't block matching flows.
# Set FUND_SEEKER=0 to test the paywall / top-up UI itself.
if [ "${FUND_SEEKER:-1}" = "1" ]; then
  docker exec -i "$PG" psql -U hmo -d hearmeout >/dev/null 2>&1 -c \
    "INSERT INTO wallets(account_id, balance_paise) SELECT id, 100000 FROM accounts WHERE phone_hash=decode('$SEEKER_HEX','hex') ON CONFLICT (account_id) DO UPDATE SET balance_paise=100000;" || true
fi

# ── Waitlist gating (WAITLIST_GATE=1): restart the server with the flag on,
# start FULL (capacity 0) so the seeker is gated, then open capacity mid-flow so
# the waitlist screen flips to admitted. Reverted on exit.
if [ "${WAITLIST_GATE:-0}" = "1" ]; then
  echo "==> Enabling waitlist gate (capacity 0)..."
  ( cd "$REPO_DIR" && WAITLIST_ENABLED=true docker compose -f docker-compose.yml -f docker-compose.cloud.yml up -d --force-recreate server >/dev/null 2>&1 )
  sleep 6
  docker exec -i "$PG" psql -U hmo -d hearmeout >/dev/null 2>&1 -c \
    "UPDATE admission_settings SET max_active_seekers=0 WHERE id; DELETE FROM waitlist WHERE account_id IN (SELECT id FROM accounts WHERE phone_hash=decode('$SEEKER_HEX','hex'));" || true
  revert_waitlist() {
    echo "==> Reverting waitlist gate..."
    docker exec -i "$PG" psql -U hmo -d hearmeout >/dev/null 2>&1 -c "UPDATE admission_settings SET max_active_seekers=25 WHERE id;" || true
    ( cd "$REPO_DIR" && docker compose -f docker-compose.yml -f docker-compose.cloud.yml up -d server >/dev/null 2>&1 )
  }
  trap revert_waitlist EXIT
  # Open capacity EVENT-DRIVEN: wait until the seeker actually appears as PENDING
  # on the waitlist (i.e. they hit the gate and the w01 screenshot is up), pause
  # briefly, then open capacity so the screen polls into the admitted state. This
  # avoids fragile time-coupling with emulator/flow speed.
  (
    for _ in $(seq 1 90); do
      P=$(docker exec -i "$PG" psql -U hmo -d hearmeout -tA 2>/dev/null -c \
        "SELECT 1 FROM waitlist w JOIN accounts a ON a.id=w.account_id \
         WHERE a.phone_hash=decode('$SEEKER_HEX','hex') AND w.admitted_at IS NULL LIMIT 1;" | tr -d '[:space:]')
      if [ "$P" = "1" ]; then
        # Hold the gated state long enough for Maestro to assert "You're on the
        # waitlist" + screenshot (its tap-settle is slow due to the orb animation)
        # BEFORE we open capacity and the screen polls into "You're in".
        echo "   [waitlist] seeker is pending — holding gated state, opening capacity in 30s"
        sleep 30
        docker exec -i "$PG" psql -U hmo -d hearmeout >/dev/null 2>&1 -c \
          "UPDATE admission_settings SET max_active_seekers=25 WHERE id;"
        break
      fi
      sleep 1
    done
  ) &
fi

# ── 6. Seeker OTP watcher + HTTP server (for Maestro) ────────────────
echo "==> Starting OTP watcher + server on :9877..."
rm -f "$OTP_FILE"
(
  for i in $(seq 1 300); do
    CODE=$(docker exec "$RD" redis-cli --no-raw GET "otp:code:${SEEKER_HEX}" 2>/dev/null | tr -d '"\r\n' | grep -oE "[0-9]{4,8}" || true)
    if [ -n "$CODE" ]; then echo "$CODE" > "$OTP_FILE"; echo "   seeker OTP: $CODE"; break; fi
    sleep 1
  done
) &
OTP_WATCHER_PID=$!
python3 -c "
import http.server, time
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path=='/otp':
            for _ in range(120):
                try:
                    c=open('$OTP_FILE').read().strip()
                    if len(c)>=4:
                        self.send_response(200); self.send_header('Content-Type','text/plain'); self.end_headers(); self.wfile.write(c.encode()); return
                except: pass
                time.sleep(0.5)
            self.send_response(204); self.end_headers()
        else: self.send_response(404); self.end_headers()
    def log_message(self,*a): pass
http.server.HTTPServer(('0.0.0.0',9877),H).serve_forever()
" &
OTP_SERVER_PID=$!

# ── 7. Start the listener bot(s) ─────────────────────────────────────
BOT_PIDS=()
BOT_LOGS=()
for spec in "${BOT_SPECS[@]}"; do
  IFS='|' read -ra F <<< "$spec"
  ph="${F[0]}"; beh="${F[3]:-accept}"
  logf="/tmp/hmo_bot_$(echo "$ph" | tr -dc '0-9').log"
  echo "==> Starting bot $ph (behavior=$beh)..."
  API_BASE="http://localhost:8080" BOT_PHONE="$ph" BOT_BEHAVIOR="$beh" HMAC_SECRET="$HMAC_KEY" REDIS_CONTAINER="$RD" \
    node "$SCRIPT_DIR/listener_bot.mjs" >"$logf" 2>&1 &
  BOT_PIDS+=($!)
  BOT_LOGS+=("$logf")
done
sleep 4

# ── 8. Clear app data + launch ───────────────────────────────────────
echo "==> Launching app..."
adb shell pm clear com.hearmeout.app 2>/dev/null || true
# pm clear revokes runtime grants — re-grant mic AFTER clearing so the call's
# permission dialog never blocks the flow.
adb shell pm grant com.hearmeout.app android.permission.RECORD_AUDIO 2>/dev/null || true
sleep 1
adb shell am start -n com.hearmeout.app/.MainActivity 2>/dev/null || \
  adb shell monkey -p com.hearmeout.app 1 2>/dev/null || true
sleep 3

# ── 9. Run Maestro ───────────────────────────────────────────────────
FLOW="${FLOW:-matching_flow.yaml}"
echo "==> Running Maestro flow: $FLOW ..."
cd "$SCRIPT_DIR"
set +e
maestro test "$FLOW"
MAESTRO_EXIT=$?
set -e

echo ""
echo "==> Bot logs (final):"
for logf in "${BOT_LOGS[@]}"; do echo "   --- $logf ---"; sed 's/^/   /' "$logf" 2>/dev/null || true; done

# ── 10. Cleanup ──────────────────────────────────────────────────────
kill "${BOT_PIDS[@]}" $OTP_WATCHER_PID $OTP_SERVER_PID $EMU_PID 2>/dev/null || true

echo ""
if [ $MAESTRO_EXIT -eq 0 ]; then
  echo "===== E2E PASSED ($FLOW) ====="
else
  echo "===== E2E FAILED ($FLOW, exit=$MAESTRO_EXIT) ====="
fi
exit $MAESTRO_EXIT
