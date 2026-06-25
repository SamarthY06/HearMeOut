#!/usr/bin/env bash
# ─────────────────────────────────────────────────────────────────────
# Complete native app UI test: emulator → APK install → Maestro flow
# All in one script so the emulator doesn't die between shell calls.
# ─────────────────────────────────────────────────────────────────────
set -euo pipefail

export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home}"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/emulator:$ANDROID_HOME/platform-tools:$ANDROID_HOME/cmdline-tools/latest/bin:$HOME/.maestro/bin:$PATH"

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_DIR="$(cd "$SCRIPT_DIR/../../.." && pwd)"
APK_PATH="${APK_PATH:-/tmp/hmo-apk/hear-me-out.apk}"
OTP_FILE="/tmp/hmo_maestro_otp.txt"
# Use the same phone number as the Maestro YAML default.
# We flush Redis rate limits before each run to avoid throttling.
PHONE="+918099900001"

echo "===== HearMeOut Native App Test ====="
echo "Phone:    $PHONE"
echo "APK:      $APK_PATH"
echo "Repo:     $REPO_DIR"
echo ""

# ── 1. Kill stale emulators ──────────────────────────────────────────
echo "==> Cleaning up..."
pkill -9 -f "qemu-system-aarch64" 2>/dev/null || true
adb kill-server 2>/dev/null || true
sleep 2

# ── 2. Start emulator ────────────────────────────────────────────────
echo "==> Starting Android emulator (cold boot, ~30-60s)..."
emulator -avd hmo_test -no-window -no-audio -gpu swiftshader_indirect \
  -no-boot-anim -no-metrics 2>/tmp/emu_out.log &
EMU_PID=$!
echo "   Emulator PID: $EMU_PID"

# Start ADB server
adb start-server 2>/dev/null

# Wait for boot
TRIES=0
MAX_TRIES=60
while [ $TRIES -lt $MAX_TRIES ]; do
  if ! kill -0 $EMU_PID 2>/dev/null; then
    echo "   ERROR: Emulator process died!"
    tail -5 /tmp/emu_out.log
    exit 1
  fi
  BOOT_VAL=$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r\n' || true)
  if [ "$BOOT_VAL" = "1" ]; then
    echo "   Emulator booted after ~$((TRIES * 3))s"
    break
  fi
  TRIES=$((TRIES + 1))
  sleep 3
done

if [ "$BOOT_VAL" != "1" ]; then
  echo "ERROR: Emulator did not boot in time"
  exit 1
fi

# ── 3. Install APK ───────────────────────────────────────────────────
echo "==> Installing APK..."
# Remove any prior install (e.g. an EAS build signed with a different key),
# otherwise -r fails with INSTALL_FAILED_UPDATE_INCOMPATIBLE.
adb uninstall com.hearmeout.app 2>/dev/null || true
adb install -r "$APK_PATH"
echo "   Installed. Packages:"
adb shell pm list packages | grep -i hearmeout || echo "   WARNING: package not found"

# ── 3b. Seed a selfie image into the emulator gallery ────────────────
# The onboarding selfie step picks from the library; push a *valid, decodable*
# JPEG and trigger a media scan so the photo picker has something to select.
# IMPORTANT: it must be a real JPEG — the app decodes/processes the picked image,
# so random bytes (the old fallback) leave the selfie unset and "Finish" disabled.
echo "==> Seeding selfie image into emulator gallery..."
SELFIE_SRC="/tmp/hmo_seed_selfie.jpg"
SELFIE_PNG="$REPO_DIR/apps/mobile/assets/images/icon.png"
if command -v sips >/dev/null 2>&1 && [ -f "$SELFIE_PNG" ]; then
  # macOS: convert a real PNG asset to a 480x480 JPEG (always decodable).
  sips -s format jpeg -z 480 480 "$SELFIE_PNG" --out "$SELFIE_SRC" >/dev/null 2>&1
elif python3 -c "import PIL" >/dev/null 2>&1; then
  python3 - "$SELFIE_SRC" <<'PY'
import sys
from PIL import Image
Image.new("RGB", (480, 480), (90, 120, 180)).save(sys.argv[1], "JPEG")
PY
fi
# Verify we actually produced a JPEG (magic ffd8); abort the seed otherwise.
if [ ! -s "$SELFIE_SRC" ] || [ "$(xxd -p -l2 "$SELFIE_SRC" 2>/dev/null)" != "ffd8" ]; then
  echo "   WARNING: could not build a valid JPEG selfie ($SELFIE_SRC)"
fi
adb push "$SELFIE_SRC" /sdcard/Pictures/hmo_seed_selfie.jpg 2>/dev/null || true
adb shell am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE \
  -d file:///sdcard/Pictures/hmo_seed_selfie.jpg 2>/dev/null || true

# ── 4. Clean test account ────────────────────────────────────────────
echo "==> Cleaning test account for $PHONE..."
HMAC_KEY="devhmacsecret"
PHONE_HASH=$(echo -n "$PHONE" | openssl dgst -sha256 -hmac "$HMAC_KEY" -binary | xxd -p -c 256)
cd "$REPO_DIR"
# Delete dependent rows first. sessions.seeker_id/listener_id FK accounts(id)
# WITHOUT ON DELETE CASCADE, so a prior run's chat session blocks the account
# delete (silently, via `|| true`), leaving an already-onboarded account that
# makes the next run skip the wizard. Remove the account's sessions (and their
# messages) before the account itself. (messages.sender_id already cascades.)
docker compose exec -T postgres psql -U hmo -d hearmeout -v ON_ERROR_STOP=0 <<SQL 2>/dev/null || true
DELETE FROM messages WHERE session_id IN (
  SELECT id FROM sessions WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash = decode('${PHONE_HASH}', 'hex'))
                             OR listener_id IN (SELECT id FROM accounts WHERE phone_hash = decode('${PHONE_HASH}', 'hex')));
DELETE FROM sessions WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash = decode('${PHONE_HASH}', 'hex'))
                        OR listener_id IN (SELECT id FROM accounts WHERE phone_hash = decode('${PHONE_HASH}', 'hex'));
DELETE FROM accounts WHERE phone_hash = decode('${PHONE_HASH}', 'hex');
SQL

# ── 5. Re-seed listeners ─────────────────────────────────────────────
echo "==> Clearing rate limits in Redis..."
docker compose exec -T redis redis-cli FLUSHDB 2>/dev/null || true

echo "==> Seeding listeners..."
docker compose exec -T server /seed 2>/dev/null || echo "   (seed skipped)"

# ── 6. Start OTP server ──────────────────────────────────────────────
# Tiny HTTP server on port 9877 that Maestro's JS can call to get the OTP.
# It polls Docker logs until the OTP appears, then serves it.
echo "==> Starting OTP server for $PHONE on :9877..."
OTP_CODE_FILE="/tmp/hmo_maestro_otp.txt"
rm -f "$OTP_CODE_FILE"

(
  # Background watcher: read the OTP straight from Redis (deterministic) rather
  # than scraping buffered docker logs, which can lag and get missed. The key is
  # otp:code:<HMAC-SHA256(phone)>, with PHONE_HASH already computed above. Poll
  # for up to 5 min so the window outlasts a slow cold app boot (emulator + JS).
  for i in $(seq 1 300); do
    CODE=$(cd "$REPO_DIR" && docker compose exec -T redis \
      redis-cli --no-raw GET "otp:code:${PHONE_HASH}" 2>/dev/null \
      | tr -d '"\r\n' | grep -oE "[0-9]{4,8}" || true)
    if [ -n "$CODE" ]; then
      echo "$CODE" > "$OTP_CODE_FILE"
      echo "   OTP captured (redis): $CODE"
      break
    fi
    sleep 1
  done
) &
OTP_WATCHER_PID=$!

# Simple HTTP server using Python (available on macOS)
python3 -c "
import http.server, os, threading

class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == '/otp':
            try:
                code = open('/tmp/hmo_maestro_otp.txt').read().strip()
                self.send_response(200)
                self.send_header('Content-Type', 'text/plain')
                self.end_headers()
                self.wfile.write(code.encode())
            except:
                self.send_response(204)
                self.end_headers()
        else:
            self.send_response(404)
            self.end_headers()
    def log_message(self, *a): pass

s = http.server.HTTPServer(('0.0.0.0', 9877), H)
s.serve_forever()
" &
OTP_SERVER_PID=$!
echo "   OTP server PID: $OTP_SERVER_PID"

# ── 7. Clear app data and launch ─────────────────────────────────────
echo "==> Clearing app data..."
adb shell pm clear com.hearmeout.app 2>/dev/null || true
sleep 1
echo "==> Launching app..."
adb shell am start -n com.hearmeout.app/.MainActivity 2>/dev/null || \
  adb shell monkey -p com.hearmeout.app 1 2>/dev/null || true
sleep 3

# ── 8. Run Maestro ───────────────────────────────────────────────────
echo "==> Running Maestro test flow..."
cd "$SCRIPT_DIR"

# Phone number matches the YAML env default. OTP_FILE also matches.
maestro test full_flow.yaml
MAESTRO_EXIT=$?

# ── 9. Cleanup ────────────────────────────────────────────────────────
kill $OTP_WATCHER_PID 2>/dev/null || true
kill $OTP_SERVER_PID 2>/dev/null || true
kill $EMU_PID 2>/dev/null || true

echo ""
if [ $MAESTRO_EXIT -eq 0 ]; then
  echo "===== ALL NATIVE APP UI TESTS PASSED ====="
else
  echo "===== NATIVE APP UI TESTS FAILED (exit=$MAESTRO_EXIT) ====="
fi

exit $MAESTRO_EXIT
