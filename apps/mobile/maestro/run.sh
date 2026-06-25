#!/usr/bin/env bash
# ─────────────────────────────────────────────────────────────────────
# Native app UI test harness using Maestro + Android emulator.
#
# What it does:
#   1. Generates a unique test phone number (fresh account every run)
#   2. Deletes any prior account for that number from the DB
#   3. Installs the APK on the connected emulator/device
#   4. Starts a background watcher that extracts the OTP from server logs
#   5. Runs the Maestro flow that drives the real native app
#
# Prerequisites:
#   - Android emulator running (or physical device via adb)
#   - Backend stack running (docker compose up)
#   - Seed data loaded (make seed)
#   - Maestro installed (~/.maestro/bin in PATH)
#   - APK at /tmp/hmo-apk/hear-me-out.apk (or pass APK_PATH=...)
#
# Usage:
#   bash apps/mobile/maestro/run.sh
# ─────────────────────────────────────────────────────────────────────
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_DIR="$(cd "$SCRIPT_DIR/../../.." && pwd)"
APK_PATH="${APK_PATH:-/tmp/hmo-apk/hear-me-out.apk}"
OTP_FILE="/tmp/hmo_maestro_otp.txt"

# Environment setup
export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home}"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$HOME/.maestro/bin:$PATH"

# Generate a unique phone number for this run
SUFFIX=$(date +%s | tail -c 9)
PHONE="+9180${SUFFIX}"
echo "==> Test phone: $PHONE"

# Clean any prior OTP file
rm -f "$OTP_FILE"

# ── Delete any prior account for this phone ──────────────────────────
echo "==> Cleaning prior test account (if any)..."
HMAC_KEY="devhmacsecret"
PHONE_HASH=$(echo -n "$PHONE" | openssl dgst -sha256 -hmac "$HMAC_KEY" -binary | xxd -p -c 256)
cd "$REPO_DIR"
docker compose exec -T postgres psql -U hmo -d hearmeout -c \
  "DELETE FROM accounts WHERE phone_hash = decode('${PHONE_HASH}', 'hex');" 2>/dev/null || true

# ── Re-seed listeners (idempotent) ───────────────────────────────────
echo "==> Seeding listeners..."
docker compose exec -T server /seed 2>/dev/null || echo "   (seed skipped)"

# ── Install APK ──────────────────────────────────────────────────────
if [ ! -f "$APK_PATH" ]; then
  echo "ERROR: APK not found at $APK_PATH"
  echo "Download it first: curl -sL -o $APK_PATH <EAS_APK_URL>"
  exit 1
fi

echo "==> Installing APK on device/emulator..."
adb install -r "$APK_PATH" 2>&1 | tail -3

# ── Background OTP watcher ───────────────────────────────────────────
echo "==> Starting OTP watcher for $PHONE..."
(
  for i in $(seq 1 60); do
    CODE=$(cd "$REPO_DIR" && docker compose logs server --since 30s 2>/dev/null \
      | grep "phone=${PHONE}" \
      | grep -oE "code=[0-9]+" \
      | tail -1 \
      | cut -d= -f2)
    if [ -n "$CODE" ]; then
      echo "$CODE" > "$OTP_FILE"
      echo "   OTP captured: $CODE"
      exit 0
    fi
    sleep 1
  done
  echo "   WARNING: OTP not found after 60s"
) &
OTP_PID=$!
trap 'kill $OTP_PID 2>/dev/null || true' EXIT

# ── Run Maestro ──────────────────────────────────────────────────────
echo "==> Running Maestro flow..."
cd "$SCRIPT_DIR"
maestro test \
  -e PHONE="$PHONE" \
  -e OTP_FILE="$OTP_FILE" \
  full_flow.yaml

echo ""
echo "=== Native app UI test complete ==="
echo "Screenshots saved to: ~/.maestro/tests/"
