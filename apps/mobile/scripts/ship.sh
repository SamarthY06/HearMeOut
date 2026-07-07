#!/usr/bin/env bash
#
# One-command release pipeline, computed entirely on this Mac (no EAS build queue).
#
#   ./scripts/ship.sh ota   "msg"   → publish JS-only changes over-the-air (~30s)
#   ./scripts/ship.sh android        → local AAB build + submit to Google Play
#   ./scripts/ship.sh ios            → local IPA build + submit to TestFlight
#   ./scripts/ship.sh all            → both native builds + submits
#
# Native changes need a full binary (slow, rare). Day-to-day JS/React changes
# should use `ota` — it skips builds and stores entirely and reaches every
# installed TestFlight/Play app on next launch.
set -euo pipefail
cd "$(dirname "$0")/.."

# Local Android toolchain (JDK 17 via Homebrew + the Android SDK).
if command -v brew >/dev/null 2>&1 && brew --prefix openjdk@17 >/dev/null 2>&1; then
  export JAVA_HOME="$(brew --prefix openjdk@17)/libexec/openjdk.jdk/Contents/Home"
fi
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export ANDROID_SDK_ROOT="$ANDROID_HOME"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$PATH"

EAS="npx eas-cli@latest"
OUT="$PWD/build"
mkdir -p "$OUT"

ota() {
  local msg="${1:-manual update}"
  echo "▶ Publishing OTA update: $msg"
  $EAS update --channel production --message "$msg"
}

android() {
  echo "▶ Building Android AAB locally (no queue)…"
  $EAS build --local -p android --profile production --non-interactive --output "$OUT/hearmeout.aab"
  echo "▶ Submitting to Google Play…"
  $EAS submit -p android --path "$OUT/hearmeout.aab" --non-interactive
}

ios() {
  echo "▶ Building iOS IPA locally (no queue)…"
  $EAS build --local -p ios --profile production --non-interactive --output "$OUT/hearmeout.ipa"
  echo "▶ Submitting to TestFlight…"
  $EAS submit -p ios --path "$OUT/hearmeout.ipa" --non-interactive
}

case "${1:-}" in
  ota) ota "${2:-}";;
  android) android;;
  ios) ios;;
  all) android; ios;;
  *) echo "usage: ship.sh {ota <msg>|android|ios|all}"; exit 1;;
esac
echo "✅ done"
