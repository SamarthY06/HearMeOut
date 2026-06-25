# Tech Stack Decisions (ADR-style)

Decisions below are final unless explicitly revisited. Each records the choice and the reasoning.

## Backend language: Go (decided)
- Why: goroutine concurrency for tens of thousands of simultaneous connections; low, predictable GC pauses (good tail latency); small memory footprint (cheaper instances); and the entire real-time ecosystem we depend on is Go (LiveKit, Centrifugo, NATS) - one language, one toolchain.
- Not Python on hot paths: the GIL, higher per-request memory, and weaker concurrency make it a poor fit for low-latency real-time at scale. Python is reserved for ML/moderation/analytics workers (Phase 2+), isolated behind a queue.
- Not Node on hot paths: workable, but Go wins on CPU/memory efficiency and tail latency for this workload.
- Web framework: Echo or Fiber for HTTP; Connect-Go for typed services.

## API & inter-service communication
- Define services with Protobuf, expose via Connect-Go: one definition yields gRPC (internal, fast, typed) AND HTTP/JSON (edge, simple for the mobile client + codegen). Avoids maintaining REST and gRPC separately.
- Internal sync calls (once services split): gRPC. Internal async/events: NATS JetStream (or Redis Streams at MVP) for decoupling + backpressure.
- Edge: the mobile app talks HTTP/JSON + WSS (Centrifugo) only; never direct gRPC.

## Services topology: modular monolith now, microservices-ready (decided)
- Control plane = one Go binary (modular monolith) with strict module seams (auth, profiles, listeners, sessions, matching, calls, reports, verification, moderation).
- Signaling/chat plane = Centrifugo (separate process).
- Media plane = LiveKit + coturn (separate, scales independently).
- Why not full microservices at MVP: network hops, distributed-transaction complexity, and ops cost without the scale to justify them. Connect-Go interfaces + clean seams make later extraction mechanical.
- Extraction triggers: sustained CPU/latency pressure isolated to one module, independent scaling needs (matching/dispatch is the first candidate), or team ownership boundaries.

## WebRTC stack (decided: self-hosted)
- SFU: LiveKit (Go), self-hosted on dedicated India VMs, audio-only profile. Chosen over raw P2P (no central control/anonymity/observability), over mediasoup (more glue code), and over MCU (high CPU). Gives a uniform media path, recording hooks, and an easy path to video/group later.
- TURN: coturn pool, forced relay (anonymity), ephemeral HMAC credentials, UDP primary + TURN/TLS:443 fallback.
- Codec: Opus with FEC + DTX; audio-only keeps a leg at ~20-40 kbps.

## Data & messaging
- PostgreSQL (managed, ap-south-1) for durable minimal data; PgBouncer pooling; golang-migrate for migrations; sqlc for type-safe queries.
- Redis for presence, matching, ephemeral messages, rate limits.
- Cloudflare R2 for objects (zero egress).
- NATS JetStream for events at scale.

## Mobile & web
- Mobile: TypeScript + React Native (Expo, dev client). Start from the official LiveKit RN sample + a Centrifugo chat client.
- Admin web (Phase 2): TypeScript + Next.js.

## Infrastructure
- Cloudflare (edge/CDN/WAF/TLS/R2), India-region cloud (DigitalOcean Bangalore / AWS Mumbai / E2E Networks).
- Docker for all services; docker-compose for local + MVP; managed Kubernetes for the control plane at scale; media plane stays on VMs (host networking for UDP).
- Terraform for IaC; GitHub Actions for CI/CD.

## Why not the "easy" managed path (Stream/100ms/Supabase)
Managed chat/video SDKs are fastest to start but bill per-minute/per-message and get expensive at scale; they also reduce control over latency and anonymity (relay behavior, data residency). Given priorities (low cost, low latency, scale, strong anonymity), self-hosting open-source on Indian infra wins. We still start from official sample apps to avoid reinventing the wheel.
