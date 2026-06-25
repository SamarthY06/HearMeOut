# Hear Me Out

Anonymous, India-first emotional support: people who need to talk (Seekers) reach verified Listeners over encrypted, anonymous chat and WebRTC voice calls.

Full documentation lives in [`docs/`](./docs/README.md) - product, architecture (HLD/LLD), technical reference, design, operations, and the M0-M10 roadmap.

## Repo layout
- `services/server/` - Go modular-monolith backend (control plane).
- `services/analysis/` - Python STT + AI analysis workers (added in a later milestone).
- `apps/mobile/` - Expo React Native app (added in M6).
- `db/migrations/` - Postgres schema (golang-migrate).
- `infra/` - Centrifugo, LiveKit, coturn, observability configs + IaC.
- `docs/` - the single source of truth.

## Quick start (local)
Prereqs: Go 1.26+, Docker (Colima on macOS).

```bash
make build      # compile backend
make test       # run tests (race detector)
make dev        # bring up postgres, redis, centrifugo, livekit, coturn, server, observability
make migrate-up # apply DB schema
```

Health check: `curl localhost:8080/healthz`.

## Status
- **M0 Foundations - done.** Go modular-monolith skeleton, health/readiness, Prometheus metrics, structured logging, full Docker stack (postgres, redis, centrifugo, livekit, coturn, prometheus, grafana), partitioned Postgres schema, CI.
- **M1 Identity & Anonymous Auth - done.** Phone-OTP login (HMAC-hashed numbers, never stored raw), Redis-backed OTP with cooldown + attempt caps, anonymous account + generated alias, JWT access/refresh, auth middleware. Verified live end-to-end.
- **M2 Core Domain - done.** Anonymous profile (languages/topics/city), listener availability pool, atomic seeker<->listener matching (incl. reconnect to a preferred listener), session lifecycle (create/end/duration), and the "Your People" connections list.

- **M3 Realtime Chat & Presence - done.** Centrifugo integration: connection + membership-scoped subscription tokens, ephemeral chat store (Redis RPUSH/LTRIM/TTL), message fan-out to Centrifugo channels, channel authorization (user/session/presence), HTTP API for tokens and messages. Messages verified in Centrifugo history. Strict channel-auth tests (forbidden cross-user, non-member, bad namespace).
- **M4 WebRTC Voice Calls - done.** Anonymous call setup: ephemeral TURN credentials (HMAC-SHA1) with relay-only ICE config (UDP/TCP/TLS:443) so peers never exchange real IPs; LiveKit room-token minting (audio-only, UUID identity, no PII); membership + mode-gated `GetCallToken`; in-app ring to the listener's channel when the seeker calls. Verified live: the real LiveKit server accepts our self-minted token signing.
- **M5 Push-to-wake & Call Telemetry (server-side) - done.** Device-token registration (`POST /v1/devices`, one row per account+platform); push-to-wake on call ring (pluggable `Sender` interface, mock provider in dev; FCM/APNs slot in with credentials) so a backgrounded/locked phone rings alongside the in-app Centrifugo ring; call-telemetry ingest (`POST /v1/sessions/{id}/call-stats`) storing the latest `getStats` snapshot in Redis and feeding Prometheus metrics (`call_setup_ms`, `call_ice_results_total`, `call_jitter_ms`, `call_packet_loss_pct`, `call_non_relay_total` anonymity signal). Verified live end-to-end: seeker calls -> listener device woken, stats stored, metrics incremented.
- **M6 backend prep - done.** Preference-aware matching (topic/language scoring, atomic claim), listener `session.matched` notification on match, `GET /v1/sessions/{id}` resume endpoint, and production senders behind the pluggable interfaces: **FCM** push (HTTP v1, `PUSH_PROVIDER=fcm`) and **MSG91** OTP SMS (`SMS_PROVIDER=msg91`) - both config-selected, mock by default.
- **M6 Android app - foundation done.** Expo (SDK 56) + Expo Router app in [`apps/mobile`](./apps/mobile/README.md): anonymous OTP auth + role select (secure token storage, transparent refresh), preference-based "find someone now", chat (history + live via Centrifugo), relay-only voice calls (LiveKit), "Your People" reconnect, Quick Exit, FCM token registration. Typecheck + jest unit tests green, `expo-doctor` 21/21. Releasable via EAS (`eas build -p android`). *On-device validation of native incoming-call UI (CallKeep) under Doze is the next iteration.*

All backed by strict unit + DB/Redis/Centrifugo/LiveKit integration tests (`-race`), 70+ backend tests + app unit tests green.

Next: produce the APK via EAS, then M7 safety. See [docs/roadmap](./docs/roadmap/README.md) and [credentials & costs](./docs/operations/subscriptions-and-accounts.md).
