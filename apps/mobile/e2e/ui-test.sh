#!/usr/bin/env bash
# One-command UI integration test for the Hear Me Out app.
#
# Runs the REAL app (web build) in a headless browser against the REAL backend,
# driving the full flow a user does: phone -> OTP -> onboarding wizard -> home
# -> browse listeners -> chat (send a message) -> call (validate livekit_url).
#
# Prereqs: backend stack running (docker compose ... up -d), Node deps installed
# (cd apps/mobile/e2e && npm install && npx playwright install chromium).
#
# Usage:  bash apps/mobile/e2e/ui-test.sh
set -euo pipefail

MOBILE_DIR="$(cd "$(dirname "$0")/.." && pwd)"
REPO_DIR="$(cd "$MOBILE_DIR/../.." && pwd)"
PORT="${UI_PORT:-8088}"

cd "$MOBILE_DIR"

echo "==> Exporting web build (API origin = http://localhost:$PORT)"
EXPO_PUBLIC_API_URL="http://localhost:$PORT" \
EXPO_PUBLIC_CENTRIFUGO_URL="ws://localhost:$PORT/connection/websocket" \
  npx expo export -p web --clear >/dev/null

echo "==> Seeding listeners (idempotent)"
( cd "$REPO_DIR" && docker compose exec -T server /seed >/dev/null 2>&1 ) || \
  echo "    (skipped seed; ensure backend is up if browse/connect steps fail)"

echo "==> Starting single-origin proxy on :$PORT"
pkill -f e2e/proxy.js 2>/dev/null || true
sleep 1
PORT="$PORT" node e2e/proxy.js >/tmp/uiproxy.log 2>&1 &
PROXY_PID=$!
trap 'kill "$PROXY_PID" 2>/dev/null || true' EXIT
sleep 2

echo "==> Running headless UI flow"
node e2e/run.js
