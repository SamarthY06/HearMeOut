#!/usr/bin/env bash
# Called by Maestro's runScript to retrieve the latest dev OTP for a phone number.
# Usage: get_otp.sh <phone_number>
# Outputs: just the 6-digit code
set -euo pipefail

PHONE="$1"
REPO_DIR="$(cd "$(dirname "$0")/../../.." && pwd)"

for i in $(seq 1 15); do
  CODE=$(cd "$REPO_DIR" && docker compose logs server --since 120s 2>/dev/null \
    | grep -oP "phone=\Q${PHONE}\E\s+code=\K\d+" \
    | tail -1)
  if [ -n "$CODE" ]; then
    echo "$CODE"
    exit 0
  fi
  sleep 1
done

echo "ERROR: no OTP found for $PHONE" >&2
exit 1
