# M5 - Media & Calling (the hard one)

> **Status:** Server-side delivered. Token/TURN minting + relay-only ICE + in-app ring shipped in M4. Push-to-wake plumbing (device-token registration + pluggable push `Sender`, mock provider in dev), and call telemetry ingest (Redis snapshot + Prometheus metrics incl. a `call_non_relay_total` anonymity signal) shipped here and verified live end-to-end. **Remaining for M6 (needs the app + provider accounts):** real FCM/APNs delivery, native CallKit/ConnectionService UI, and client-side connection resilience (ICE restart, reconnect watchdog).

## Objective
Anonymous audio calls that connect reliably - including from backgrounded/locked phones and across Indian carriers and WiFi - with low latency and forced relay (no IP exposure).

## Why it matters
This is the core technical differentiator and the highest-risk milestone. "The call should go through" is the product promise. See architecture/latency-and-reliability.md.

## Dependencies
- M2 (sessions), M3 (signaling), M4 (dispatch/ring). FCM/APNs setup.

## Scope
In: LiveKit + coturn deploy, room/token/TURN-cred minting, audio call, push-to-wake, native call UI integration, connection resilience, telemetry.
Out: app screens/UX polish (M6).

## Task breakdown
1. Deploy LiveKit (audio-only config, distributed via Redis) and a coturn pool (forced relay, ephemeral HMAC credentials, UDP primary + TURN/TLS:443 fallback).
2. `calls` module: create a room per session; mint LiveKit tokens (UUID subject, relay-only ICE); mint time-limited TURN credentials.
3. Push-to-wake: high-priority FCM data push (Android) + APNs VoIP push (iOS); device-token registration; integrate native CallKit (iOS) + ConnectionService (Android) so calls ring when backgrounded/locked.
4. Connection resilience: ICE restart on network change (4G<->WiFi); reconnect watchdog with grace-window auto-rejoin; ring timeout integrated with M4 fallback.
5. Codec/profile: Opus with FEC + DTX; bandwidth caps; audio-only.
6. Node selection + pre-flight: nearest healthy media node; quick connectivity probe at call start.
7. Telemetry: WebRTC getStats pipeline -> backend metrics (setup time, ICE outcome, jitter, loss, MOS).

## Technical design notes
- Forced relay is non-negotiable (anonymity) - verify peers never see each other's IP.
- TURN credentials are per-session and time-limited to prevent relay abuse.
- The call setup + push-wake sequence is diagrammed in architecture/latency-and-reliability.md.

## Deliverables
- End-to-end anonymous audio calling with reliability features and telemetry (testable via a harness/dev build before full app polish).

## Exit criteria
- Calls connect from backgrounded and locked phones.
- Calls connect across Jio/Airtel mobile data and WiFi (incl. restrictive networks via TLS:443 relay).
- Forced relay verified (no IP leak between peers).
- Call setup time and ICE success rate are tracked in dashboards.

## Risks
- This milestone has the most unknowns - budget extra time and test on real devices/carriers early and often.
- Push reliability (Doze mode, iOS background limits) - validate VoIP push thoroughly.
