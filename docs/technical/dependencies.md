# Dependencies (exact)

Versions are target majors/minors to pin at install (`go get`, `pnpm add`, image tags). Lock exact patch versions in `go.mod` / `pnpm-lock.yaml` / Dockerfile tags.

## Backend (Go) - services/server
- Go: 1.23.x (toolchain pinned in `go.mod` via `toolchain go1.23.x`).
- HTTP router: `github.com/labstack/echo/v4` v4.12.x (edge HTTP, middleware).
- RPC: `connectrpc.com/connect` v1.16.x (gRPC + HTTP/JSON from one Protobuf def) + `google.golang.org/protobuf` v1.34.x.
- Postgres driver/pool: `github.com/jackc/pgx/v5` v5.6.x.
- Query codegen: `sqlc` (CLI `github.com/sqlc-dev/sqlc/cmd/sqlc`) v1.27.x.
- Migrations: `github.com/golang-migrate/migrate/v4` v4.17.x.
- Redis: `github.com/redis/go-redis/v9` v9.6.x.
- JWT: `github.com/golang-jwt/jwt/v5` v5.2.x.
- LiveKit admin/token: `github.com/livekit/server-sdk-go/v2` v2.x + `github.com/livekit/protocol` (matching server).
- Centrifugo server API client: `github.com/centrifugal/gocent/v3` v3.x (publish from server).
- Push:
  - FCM: `firebase.google.com/go/v4` v4.x (Admin SDK, `messaging`).
  - APNs (VoIP): `github.com/sideshow/apns2` v0.x.
- SMS: HTTP clients for MSG91 + Twilio (`github.com/twilio/twilio-go` v1.x as fallback) behind an internal interface.
- Config: `github.com/caarlos0/env/v11` + `github.com/joho/godotenv` (dev only).
- Validation: `github.com/go-playground/validator/v10` v10.x.
- Observability: `go.opentelemetry.io/otel` v1.x (+ otelhttp), `github.com/prometheus/client_golang` v1.x, `log/slog` (stdlib) for structured logs.
- Events (scale): `github.com/nats-io/nats.go` v1.x (JetStream) - Redis Streams at MVP.
- Testing: stdlib `testing` + `github.com/stretchr/testify` v1.x + `github.com/testcontainers/testcontainers-go` v0.3x.x (ephemeral PG/Redis in integration tests).
- Lint: `golangci-lint` v1.6x.

## Self-hosted infra (container images)
- PostgreSQL: `postgres:16` (or managed PG 16).
- PgBouncer: `bitnami/pgbouncer` (transaction pooling).
- Redis: `redis:7.4`.
- Centrifugo: `centrifugo/centrifugo:v5` (channels, JWT, Redis broker).
- LiveKit: `livekit/livekit-server:v1` (SFU, audio-only profile).
- coturn: `coturn/coturn:4.6` (forced-relay TURN).
- NATS (scale): `nats:2.10` with JetStream.
- Observability: `prom/prometheus`, `grafana/grafana`, `grafana/loki`, `otel/opentelemetry-collector`.

## Mobile (Expo / React Native) - apps/mobile
- Expo SDK: latest stable (target SDK 52/53) with a custom dev client (native modules require dev/EAS builds, not Expo Go).
- React Native: the version bundled with the chosen Expo SDK.
- Routing: `expo-router` (file-based).
- WebRTC + media:
  - `@livekit/react-native` (LiveKit RN client) + `@livekit/react-native-webrtc`.
  - (Underlying `react-native-webrtc` ~124.x via the LiveKit package.)
- Realtime chat client: `centrifuge` (JS, v5.x) over WebSocket.
- Native call UI:
  - iOS: `react-native-callkeep` (CallKit) + `react-native-voip-push-notification` (PushKit VoIP).
  - Android: `@notifee/react-native` (full-screen incoming-call notification) + ConnectionService via callkeep; FCM via `@react-native-firebase/messaging`.
- Auth/push base: `@react-native-firebase/app` + `@react-native-firebase/messaging`.
- State: `zustand` v5.x. Server state/cache: `@tanstack/react-query` v5.x.
- Secure storage: `expo-secure-store` (JWT refresh token).
- API client: generated from Protobuf via `connect-es` (`@connectrpc/connect` + `@connectrpc/connect-web`) or generated TS client.
- Testing: `jest` + `@testing-library/react-native`; e2e `detox` (auth -> call happy path).

## Analysis plane (Python) - services/analysis
This plane handles STT + AI analysis (see architecture/ai-call-analysis.md). Python is used here deliberately (ML tooling).
- Python: 3.12.
- Realtime audio: `livekit-agents` (Python) - hidden participant subscribes to room audio.
- STT: `faster-whisper` (Whisper large-v3) on GPU (CTranslate2 backend). Managed alternatives: Sarvam AI (Indian languages) / Deepgram.
- LLM analysis: self-hosted open model (e.g. Llama-3.x-Instruct via `vllm`) or a privacy-reviewed API on scrubbed text.
- Queue client: `nats-py` (JetStream).
- RPC back to Go control plane: `grpcio` + generated stubs from the same Protobuf.
- PII scrubbing: `presidio-analyzer` (or a custom regex/NER pass) before storage/LLM.
- Serving: `uvicorn` + `fastapi` for any HTTP health/admin endpoints; workers are queue consumers.

## Codegen / tooling
- `buf` (CLI) for Protobuf lint + generate (Go via `protoc-gen-connect-go`, TS via `protoc-gen-connect-es`).
- `sqlc` for type-safe DB access.
- `terraform` >= 1.7 for IaC.
- `k6` (load) + LiveKit `livekit-cli load-test` (media load).

## Why these (not alternatives)
- Echo + Connect-Go: one Protobuf contract -> gRPC internally and HTTP/JSON for the app + generated clients; avoids hand-written REST + gRPC drift.
- pgx + sqlc: compile-time-checked SQL, no ORM overhead, predictable performance.
- LiveKit RN + Centrifuge JS: official/maintained clients so we do not hand-roll WebRTC signaling or a WS protocol.
- callkeep + voip-push: the only reliable way to ring iOS when backgrounded/locked (PushKit) and to use the native call UI on both platforms.
