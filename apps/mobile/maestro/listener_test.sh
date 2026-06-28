#!/usr/bin/env bash
# ─────────────────────────────────────────────────────────────────────
# LISTENER-side e2e (role reversal). The emulator user signs up and becomes a
# real listener; a headless SEEKER bot (seeker_bot.mjs) requests a session so the
# emulator receives a genuine incoming offer, accepts, chats, and calls.
# ─────────────────────────────────────────────────────────────────────
set -eo pipefail

export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home}"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/emulator:$ANDROID_HOME/platform-tools:$ANDROID_HOME/cmdline-tools/latest/bin:$HOME/.maestro/bin:$PATH"

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_DIR="$(cd "$SCRIPT_DIR/../../.." && pwd)"
APK_PATH="${APK_PATH:-$REPO_DIR/apps/mobile/android/app/build/outputs/apk/release/app-release.apk}"
OTP_FILE="/tmp/hmo_maestro_otp.txt"

LISTENER_PHONE="+918099900001"   # the emulator user (signs up as a listener)
SEEKER_PHONE="+918099900050"     # the headless seeker bot
HMAC_KEY="devhmacsecret"
PG="hearmeout-postgres-1"; RD="hearmeout-redis-1"
hexof() { echo -n "$1" | openssl dgst -sha256 -hmac "$HMAC_KEY" -binary | xxd -p -c 256; }
LHEX=$(hexof "$LISTENER_PHONE"); SHEX=$(hexof "$SEEKER_PHONE")

echo "===== HearMeOut LISTENER-side E2E ====="
echo "Emulator (listener): $LISTENER_PHONE   Seeker bot: $SEEKER_PHONE"

if [ "${REUSE_EMULATOR:-0}" = "1" ]; then
  echo "==> REUSE_EMULATOR=1: using the running (visible) emulator + installed app."
  EMU_PID=""; adb start-server 2>/dev/null
  [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r\n')" = "1" ] || { echo "no running emulator"; exit 1; }
  adb shell pm grant com.hearmeout.app android.permission.RECORD_AUDIO 2>/dev/null || true
else
echo "==> Cleaning emulators..."; pkill -9 -f "qemu-system-aarch64" 2>/dev/null || true; adb kill-server 2>/dev/null || true; sleep 2
echo "==> Starting emulator..."
emulator -avd hmo_test -no-window -no-audio -gpu swiftshader_indirect -no-boot-anim -no-metrics 2>/tmp/emu_out.log &
EMU_PID=$!; adb start-server 2>/dev/null
TRIES=0; while [ $TRIES -lt 60 ]; do
  kill -0 $EMU_PID 2>/dev/null || { echo "emulator died"; tail -5 /tmp/emu_out.log; exit 1; }
  [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r\n')" = "1" ] && { echo "   booted"; break; }
  TRIES=$((TRIES+1)); sleep 3
done

echo "==> Installing APK..."; adb uninstall com.hearmeout.app 2>/dev/null || true; adb install -r "$APK_PATH"
adb shell pm grant com.hearmeout.app android.permission.RECORD_AUDIO 2>/dev/null || true
fi

echo "==> Seeding selfie image..."
SELFIE_SRC="/tmp/hmo_seed_selfie.jpg"; SELFIE_PNG="$REPO_DIR/apps/mobile/assets/images/icon.png"
command -v sips >/dev/null 2>&1 && [ -f "$SELFIE_PNG" ] && sips -s format jpeg -z 480 480 "$SELFIE_PNG" --out "$SELFIE_SRC" >/dev/null 2>&1
adb push "$SELFIE_SRC" /sdcard/Pictures/hmo_seed_selfie.jpg 2>/dev/null || true
adb shell am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d file:///sdcard/Pictures/hmo_seed_selfie.jpg 2>/dev/null || true

echo "==> Cleaning accounts + flushing Redis..."
IN="decode('$LHEX','hex'),decode('$SHEX','hex')"
docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=0 >/dev/null 2>&1 <<SQL || true
DELETE FROM session_feedback WHERE rater_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN)) OR ratee_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN));
DELETE FROM messages WHERE session_id IN (SELECT id FROM sessions WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN)) OR listener_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN)));
DELETE FROM sessions WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN)) OR listener_id IN (SELECT id FROM accounts WHERE phone_hash IN ($IN));
DELETE FROM accounts WHERE phone_hash IN ($IN);
SQL
docker exec "$RD" redis-cli FLUSHDB >/dev/null

echo "==> Pre-creating the seeker bot (verified seeker)..."
docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=1 >/dev/null <<SQL
WITH acct AS (INSERT INTO accounts (phone_hash, role, verification_status, email, email_verified) VALUES (decode('$SHEX','hex'), 'seeker', 'verified', 'seeker-bot@test.app', true) RETURNING id)
INSERT INTO profiles (account_id, alias, gender, languages, topics, onboarded)
SELECT id, 'SeekerBot', 'male'::gender_type, ARRAY['English'], ARRAY['Stress'], true FROM acct;
INSERT INTO wallets(account_id, balance_paise)
SELECT id, 100000 FROM accounts WHERE phone_hash=decode('$SHEX','hex')
ON CONFLICT (account_id) DO UPDATE SET balance_paise=100000;
SQL

# The emulator user is pre-onboarded + verified but NOT yet a listener, so the
# app lands on home and the flow exercises become-listener -> online -> offer.
# (Onboarding/selfie is covered by scenario_flow; this test focuses on the
# listener UX.)
echo "==> Pre-creating the emulator user (onboarded, not yet a listener)..."
docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=1 >/dev/null <<SQL
WITH acct AS (INSERT INTO accounts (phone_hash, role, verification_status) VALUES (decode('$LHEX','hex'), 'seeker', 'verified') RETURNING id)
INSERT INTO profiles (account_id, alias, gender, languages, topics, onboarded)
SELECT id, 'Meera', 'female'::gender_type, ARRAY['English'], ARRAY['Stress'], true FROM acct;
SQL

echo "==> Starting OTP server (:9877) for the emulator listener..."
rm -f "$OTP_FILE"
( for i in $(seq 1 300); do
    C=$(docker exec "$RD" redis-cli --no-raw GET "otp:code:${LHEX}" 2>/dev/null | tr -d '"\r\n' | grep -oE "[0-9]{4,8}" || true)
    [ -n "$C" ] && { echo "$C" > "$OTP_FILE"; echo "   listener OTP: $C"; break; }; sleep 1
  done ) &
OTP_WATCHER_PID=$!
python3 -c "
import http.server, time
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path=='/otp':
            # Long-poll: block until the OTP is captured (avoids a read race).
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

echo "==> Starting seeker bot (waits for the listener to come online)..."
API_BASE="http://localhost:8080" SEEKER_PHONE="$SEEKER_PHONE" HMAC_SECRET="$HMAC_KEY" REDIS_CONTAINER="$RD" \
  node "$SCRIPT_DIR/seeker_bot.mjs" >/tmp/hmo_seeker.log 2>&1 &
BOT_PID=$!

echo "==> Launching app..."; adb shell pm clear com.hearmeout.app 2>/dev/null || true
adb shell pm grant com.hearmeout.app android.permission.RECORD_AUDIO 2>/dev/null || true; sleep 1
adb shell am start -n com.hearmeout.app/.MainActivity 2>/dev/null || adb shell monkey -p com.hearmeout.app 1 2>/dev/null || true
sleep 3

FLOW="${FLOW:-listener_flow.yaml}"
echo "==> Running Maestro flow: $FLOW ..."
cd "$SCRIPT_DIR"; set +e; maestro test "$FLOW"; MAESTRO_EXIT=$?; set -e

echo ""; echo "==> Seeker bot log:"; sed 's/^/   /' /tmp/hmo_seeker.log 2>/dev/null || true
kill $BOT_PID $OTP_WATCHER_PID $OTP_SERVER_PID $EMU_PID 2>/dev/null || true
echo ""
[ $MAESTRO_EXIT -eq 0 ] && echo "===== LISTENER E2E PASSED ($FLOW) =====" || echo "===== LISTENER E2E FAILED ($FLOW, exit=$MAESTRO_EXIT) ====="
exit $MAESTRO_EXIT
