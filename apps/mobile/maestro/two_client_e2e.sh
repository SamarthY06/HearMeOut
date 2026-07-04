#!/usr/bin/env bash
# ─────────────────────────────────────────────────────────────────────────
# Headless TWO-CLIENT end-to-end: a seeker bot and a listener bot (two fully
# independent clients) match, chat BOTH ways, escalate to a voice call, and
# BOTH join the same LiveKit room. Proves the exact client<->server<->client
# path that the iOS and Android apps share (identical api/realtime/call code).
#
# Env:
#   SEEKER_PHONE, LISTENER_PHONE   distinct test phones
#   LABEL                          human label for the run (e.g. "Android->iPhone")
#   DO_CALL=0|1                    escalate to a voice call (default 1)
# ─────────────────────────────────────────────────────────────────────────
set -eo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"

API="http://localhost:8080"
HMAC_KEY="devhmacsecret"
PG="hearmeout-postgres-1"
RD="hearmeout-redis-1"
SEEKER_PHONE="${SEEKER_PHONE:-+918091110001}"
LISTENER_PHONE="${LISTENER_PHONE:-+918091110002}"
LABEL="${LABEL:-client A <-> client B}"
DO_CALL="${DO_CALL:-1}"

hexof() { echo -n "$1" | openssl dgst -sha256 -hmac "$HMAC_KEY" -binary | xxd -p -c 256; }
SK_HEX=$(hexof "$SEEKER_PHONE"); LI_HEX=$(hexof "$LISTENER_PHONE")

echo "======================================================================"
echo "RUN: $LABEL"
echo "  seeker=$SEEKER_PHONE  listener=$LISTENER_PHONE  call=$DO_CALL"
echo "======================================================================"

# ── 1. Clean both accounts (FK-safe) ──────────────────────────────────────
docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=0 >/dev/null 2>&1 <<SQL || true
WITH ids AS (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex')))
, s AS (SELECT id FROM sessions WHERE seeker_id IN (SELECT id FROM ids) OR listener_id IN (SELECT id FROM ids))
DELETE FROM session_feedback WHERE rater_id IN (SELECT id FROM ids) OR ratee_id IN (SELECT id FROM ids);
DELETE FROM messages WHERE session_id IN (SELECT id FROM sessions WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex'))) OR listener_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex'))));
DELETE FROM escrows WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex'))) OR listener_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex')));
DELETE FROM sessions WHERE seeker_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex'))) OR listener_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex')));
DELETE FROM wallet_ledger WHERE account_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex')));
DELETE FROM wallets WHERE account_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex')));
DELETE FROM listeners WHERE account_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex')));
DELETE FROM profiles WHERE account_id IN (SELECT id FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex')));
DELETE FROM accounts WHERE phone_hash IN (decode('$SK_HEX','hex'),decode('$LI_HEX','hex'));
SQL

# ── 2. Pre-create seeker (verified + email_verified + funded) ─────────────
docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=1 >/dev/null <<SQL
WITH acct AS (
  INSERT INTO accounts (phone_hash, role, verification_status, email, email_verified)
  VALUES (decode('$SK_HEX','hex'), 'seeker', 'verified', 'e2e-seeker@test.app', true) RETURNING id)
INSERT INTO profiles (account_id, alias, gender, languages, topics, onboarded)
SELECT id, 'E2ESeeker', 'male'::gender_type, ARRAY['English'], ARRAY['Stress'], true FROM acct;
INSERT INTO wallets(account_id, balance_paise)
SELECT id, 100000 FROM accounts WHERE phone_hash=decode('$SK_HEX','hex')
ON CONFLICT (account_id) DO UPDATE SET balance_paise=100000;
SQL

# ── 3. Pre-create listener (verified) ─────────────────────────────────────
docker exec -i "$PG" psql -U hmo -d hearmeout -v ON_ERROR_STOP=1 >/dev/null <<SQL
WITH acct AS (
  INSERT INTO accounts (phone_hash, role, verification_status)
  VALUES (decode('$LI_HEX','hex'), 'listener', 'verified') RETURNING id)
INSERT INTO profiles (account_id, alias, gender, languages, topics, onboarded)
SELECT id, 'E2EListener', 'female'::gender_type, ARRAY['English'], ARRAY['Stress'], true FROM acct;
INSERT INTO listeners (account_id, bio, verification_status, rating, total_sessions)
SELECT id, 'I am here to listen.', 'verified', 4.9, 12 FROM accounts WHERE phone_hash=decode('$LI_HEX','hex');
SQL

# ── 4. Flush Redis (presence/offers) ──────────────────────────────────────
docker exec "$RD" redis-cli FLUSHDB >/dev/null

# ── 5. Run both bots ──────────────────────────────────────────────────────
LI_LOG="/tmp/e2e_listener.log"; SK_LOG="/tmp/e2e_seeker.log"
API_BASE="$API" BOT_PHONE="$LISTENER_PHONE" BOT_BEHAVIOR="accept" HMAC_SECRET="$HMAC_KEY" REDIS_CONTAINER="$RD" \
  node "$SCRIPT_DIR/listener_bot.mjs" >"$LI_LOG" 2>&1 &
LI_PID=$!
sleep 3
API_BASE="$API" SEEKER_PHONE="$SEEKER_PHONE" SEEKER_MODE="chat" SEEKER_TOPICS="Stress" \
  SEEKER_START_CALL="$DO_CALL" HMAC_SECRET="$HMAC_KEY" REDIS_CONTAINER="$RD" \
  node "$SCRIPT_DIR/seeker_bot.mjs" >"$SK_LOG" 2>&1 &
SK_PID=$!

# ── 6. Wait for the seeker to finish (bounded) ────────────────────────────
for _ in $(seq 1 90); do kill -0 $SK_PID 2>/dev/null || break; sleep 1; done
kill $LI_PID $SK_PID 2>/dev/null || true
sleep 1

echo "--- listener log ---"; sed 's/^/  [L] /' "$LI_LOG"
echo "--- seeker log ---";   sed 's/^/  [S] /' "$SK_LOG"

# ── 7. Assertions ─────────────────────────────────────────────────────────
FAIL=0
grep -q "ACCEPTED -> session" "$LI_LOG" || { echo "❌ listener never accepted"; FAIL=1; }
grep -q "CHAT VERIFIED two-way" "$SK_LOG" || { echo "❌ two-way chat not verified"; FAIL=1; }
if [ "$DO_CALL" = "1" ]; then
  grep -q "JOINED CALL" "$SK_LOG" || { echo "❌ seeker did not join call"; FAIL=1; }
  grep -q "JOINED CALL" "$LI_LOG" || { echo "❌ listener did not join call"; FAIL=1; }
fi
echo ""
if [ $FAIL -eq 0 ]; then echo "✅✅ RUN PASSED: $LABEL"; else echo "🛑 RUN FAILED: $LABEL"; fi
exit $FAIL
