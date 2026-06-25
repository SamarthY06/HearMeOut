#!/usr/bin/env bash
# Runs every matching/calls scenario in sequence and prints a pass/fail summary.
# Each scenario boots a fresh emulator + sets up its own listener bots.
cd "$(dirname "$0")"

RESULTS=()
run() {
  local name="$1"; shift
  echo ""
  echo "##################################################################"
  echo "# SCENARIO: $name"
  echo "##################################################################"
  if env "$@" bash matching_test.sh; then
    RESULTS+=("PASS  $name")
  else
    RESULTS+=("FAIL  $name")
  fi
}

ACCEPT_BOT='BOTS=+918099900042|female|BotListener|accept|0|0'

run "matching (chat)"        FLOW=matching_flow.yaml   PRECREATE_SEEKER=1 "$ACCEPT_BOT"
run "call (2-party)"         FLOW=call_flow.yaml       PRECREATE_SEEKER=1 "$ACCEPT_BOT"
run "scenario (signup->call)" FLOW=scenario_flow.yaml  PRECREATE_SEEKER=0 "$ACCEPT_BOT"
run "edge: no listener"      FLOW=edge_no_listener_flow.yaml PRECREATE_SEEKER=1 BOTS=
run "edge: gender filter"    FLOW=edge_gender_flow.yaml PRECREATE_SEEKER=1 \
  'BOTS=+918099900042|female|FemaleBot|accept|0|0;+918099900043|male|MaleBot|accept|0|0'
run "edge: decline->reassign" FLOW=edge_decline_flow.yaml PRECREATE_SEEKER=1 \
  'BOTS=+918099900043|female|DeclineBot|decline|5.0|20;+918099900044|female|AcceptBot|accept|0|0'

echo ""
echo "==================== SUMMARY ===================="
printf '%s\n' "${RESULTS[@]}"
echo "================================================="
# Non-zero exit if any failed.
printf '%s\n' "${RESULTS[@]}" | grep -q '^FAIL' && exit 1 || exit 0
