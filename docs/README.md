# Hear Me Out - Documentation

Hear Me Out is an anonymous, India-first mobile app that connects people who need to talk (Seekers) with verified, non-clinical Listeners over in-app text chat and WebRTC voice calls. No phone numbers, names, or photos are ever exchanged; anonymity is enforced at the architecture level.

This `docs/` folder is the single source of truth for what we are building and how. Read it top to bottom before writing code.

## How the docs are organized

- Product
  - [Product Vision](./product-vision.md) - the problem, users, what we are and are not, differentiation, competitors.
- Design (UI/UX)
  - [Design Language](./design/design-language.md) - principles, role naming, visual system, tone.
  - [Screens & Flows](./design/screens-and-flows.md) - every screen, journeys, the connections map + reconnect.
  - [Privacy & Encryption UX](./design/privacy-and-encryption-ux.md) - how chats are encrypted/anonymous + the E2EE decision.
- Architecture
  - [High-Level Design (HLD)](./architecture/hld.md) - system context, components, deployment topology, cost model.
  - [Low-Level Design (LLD)](./architecture/lld.md) - data model, APIs, channels, matching, session state machine.
  - [Tech Stack Decisions](./architecture/tech-stack-decisions.md) - language, gRPC, monolith vs microservices, WebRTC (with rationale).
  - [Latency & Call Reliability](./architecture/latency-and-reliability.md) - latency budget and "will the call go through" engineering.
  - [Scaling & Capacity](./architecture/scaling-and-capacity.md) - how we take lots of requests.
  - [Security & Anonymity](./architecture/security-and-anonymity.md) - the anonymity guarantees and how we enforce them.
  - [AI Call & Chat Analysis](./architecture/ai-call-analysis.md) - the STT + AI analysis pipeline (the "analysis plane").
  - [Repository Structure](./architecture/repo-structure.md) - monorepo layout and conventions.
- Technical reference (concrete artifacts - configs, schema, contracts)
  - [Dependencies](./technical/dependencies.md) - exact packages, versions, and images.
  - [Database Schema](./technical/database-schema.md) - full Postgres DDL.
  - [API Contracts](./technical/api-contracts.md) - Protobuf/Connect-Go services + JWT claims + payloads.
  - [Redis Keyspace & Matching](./technical/redis-keys.md) - key layout + atomic dispatch Lua.
  - [Realtime (Centrifugo)](./technical/realtime-centrifugo.md) - config, channels, message payloads.
  - [WebRTC Config](./technical/webrtc-config.md) - LiveKit yaml, coturn conf, relay-only ICE, Opus, push payloads, telemetry.
  - [Local Dev](./technical/local-dev.md) - docker-compose, Makefile, env, commands.
- Operations
  - [Infrastructure & Containers](./operations/infrastructure-and-containers.md) - containerization and orchestration.
  - [Subscriptions & Accounts](./operations/subscriptions-and-accounts.md) - every external account needed and lead times.
- Roadmap
  - [Roadmap Overview](./roadmap/README.md) - milestones M0-M10 at a glance + dependencies.
  - [M0 Foundations](./roadmap/M0-foundations.md)
  - [M1 Identity & Anonymous Auth](./roadmap/M1-identity.md)
  - [M2 Core Domain & API](./roadmap/M2-core-api.md)
  - [M3 Realtime Presence & Chat](./roadmap/M3-realtime-chat.md)
  - [M4 Matching & Dispatch](./roadmap/M4-matching.md)
  - [M5 Media & Calling](./roadmap/M5-media-calling.md)
  - [M6 Mobile App](./roadmap/M6-mobile.md)
  - [M7 Safety & Trust](./roadmap/M7-safety.md)
  - [M8 Listener Verification](./roadmap/M8-verification.md)
  - [M9 Hardening & Scale](./roadmap/M9-hardening.md)
  - [M10 Launch & Pilot](./roadmap/M10-launch.md)

## Glossary

- Seeker: the person who needs to talk (the one seeking support). Anonymous.
- Listener: the verified guide who listens/supports. Non-clinical (not a therapist). Anonymous to the Seeker.
- Session: a single chat or call interaction between a Seeker and a Listener.
- Alias: a random display name (e.g. "Quiet Fox 42") shown instead of any real identity.
- SFU: Selective Forwarding Unit - the media server (LiveKit) that relays audio.
- TURN: relay server (coturn) that forwards media so peers never see each other's IP.
- Forced relay: all media goes through TURN/SFU; no direct peer-to-peer connection (protects anonymity).

## Status

Planning complete. Architecture and stack are decided (Go backend, self-hosted real-time, India region). Execution proceeds milestone by milestone starting at M0.
