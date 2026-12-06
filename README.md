# Hear Me Out

![HearMeOut: You deserve to be heard. Anonymous emotional support in Hindi, English and Hinglish.](./website/assets/og.png)

**Anonymous emotional support for India.** Someone who needs to talk (a Seeker) is matched in seconds with a verified human Listener, over anonymous chat and voice calls. When no human is free, an AI voice companion steps in, always disclosed as AI. No real names, no phone numbers exchanged, in English, Hindi and Hinglish.

Website: [hearmeout.me](https://hearmeout.me) · Status: in internal testing on Android and iOS.

## What it does

- **Anonymous by design.** People pick a name and an avatar. Voice calls are relayed, so the two sides never learn each other's IP address or number.
- **Automatic matching.** A request goes out, listeners get a live offer, the first accept wins. No browsing a marketplace of strangers. You can reconnect only with people you have already talked to.
- **Chat first, then voice.** Conversations start as free chat. The listener can move it to a voice call.
- **AI companion when nobody is free.** A realtime voice conversation with memory of earlier talks, metered per minute and paid from a prepaid wallet.
- **Safety built in.** Reporting from any chat or call, automated moderation, masking of personal details, and crisis messages routed to real helplines, never to the AI.
- **Verified listeners.** Listeners pass a liveness check and a review before they can go online, and earn from calls through an escrowed wallet.

## How it is built

| Part | Tech |
| --- | --- |
| Backend | Go modular monolith, Postgres, Redis |
| Realtime chat and presence | Centrifugo |
| Voice | WebRTC over LiveKit, coturn relay-only ICE |
| Mobile app | Expo (React Native), Android and iOS |
| Admin console | React |
| AI and moderation | Python analysis workers, speech to text, LLM safety checks |
| Payments | Razorpay, wallet with an atomic escrow ledger |
| Ops | Docker Compose, Prometheus, Grafana, GitHub Actions |

Full documentation lives in [`docs/`](./docs/README.md): product, architecture (HLD/LLD), technical reference, design, operations, and the roadmap.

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
