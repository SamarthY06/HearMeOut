#!/usr/bin/env bash
# FK-safe cleanup of the Maestro test seeker + bot accounts between flow runs.
# The harness only cleans the seeker (not bots), and not the NO-ACTION FK tables
# (blocks/escrows/scheduled_sessions), so back-to-back flows can collide on the
# unique phone_hash. Run this between flows:  bash reset_test_accounts.sh
set -euo pipefail
KEY="${HMAC_SECRET:-devhmacsecret}"
PG="${PG_CONTAINER:-hearmeout-postgres-1}"
PHONES=("+918099900001" "+918099900042" "+918099900043" "+918099900044")

psql() { docker exec -i "$PG" psql -U hmo -d hearmeout -qtA -c "$1"; }
hexes=""
for p in "${PHONES[@]}"; do
  h=$(echo -n "$p" | openssl dgst -sha256 -hmac "$KEY" -binary | xxd -p -c256)
  hexes="$hexes${hexes:+,}decode('$h','hex')"
done
ids=$(psql "SELECT string_agg(quote_literal(id::text),',') FROM accounts WHERE phone_hash IN ($hexes);")
[ -z "$ids" ] && { echo "no test accounts to clean"; exit 0; }
psql "
DELETE FROM messages WHERE session_id IN (SELECT id FROM sessions WHERE seeker_id IN ($ids) OR listener_id IN ($ids));
DELETE FROM session_feedback WHERE rater_id IN ($ids) OR ratee_id IN ($ids);
DELETE FROM outcomes WHERE seeker_id IN ($ids) OR listener_id IN ($ids);
DELETE FROM reports WHERE reporter_id IN ($ids) OR reported_id IN ($ids);
DELETE FROM blocks WHERE blocker_id IN ($ids) OR blocked_id IN ($ids);
DELETE FROM escrows WHERE seeker_id IN ($ids) OR listener_id IN ($ids);
DELETE FROM scheduled_sessions WHERE seeker_id IN ($ids) OR listener_id IN ($ids) OR proposed_by IN ($ids);
DELETE FROM sessions WHERE seeker_id IN ($ids) OR listener_id IN ($ids);
DELETE FROM accounts WHERE id IN ($ids);
"
echo "✓ test accounts reset"
