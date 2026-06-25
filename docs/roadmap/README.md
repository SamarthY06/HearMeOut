# Roadmap Overview (M0 - M10)

This roadmap sequences the build so each milestone is independently demoable, has clear exit criteria, and unblocks the next. We will execute strictly in order, but the docs for all milestones are written up front so there is zero ambiguity once coding starts.

Each milestone doc follows the same structure: Objective, Why it matters, Dependencies, Scope (in/out), Task breakdown, Technical design, Deliverables, Exit criteria, Risks.

## Milestones at a glance
- M0 - Foundations: monorepo, infra (ap-south-1), CI/CD, observability, local dev. [details](./M0-foundations.md)
- M1 - Identity & Anonymous Auth: phone OTP, anonymous identity, JWT. [details](./M1-identity.md)
- M2 - Core Domain & API: profiles, listeners, sessions; Postgres schema; Connect-Go APIs. [details](./M2-core-api.md)
- M3 - Realtime Presence & Chat: Centrifugo channels, presence, ephemeral chat. [details](./M3-realtime-chat.md)
- M4 - Matching & Dispatch: capacity-aware queue, ring/accept/fallback. [details](./M4-matching.md)
- M5 - Media & Calling: LiveKit + coturn forced relay, push-wake, ICE resilience, telemetry. [details](./M5-media-calling.md)
- M6 - Mobile App: Expo app wiring M1-M5 into Seeker/Listener journeys. [details](./M6-mobile.md)
- M7 - Safety & Trust: crisis handling, reporting/blocking, disclaimers. [details](./M7-safety.md)
- M8 - Listener Verification: verification pipeline + matching gate. [details](./M8-verification.md)
- M9 - Hardening & Scale: load/chaos testing, autoscaling, call-quality SLOs, DR. [details](./M9-hardening.md)
- M10 - Launch & Pilot: app stores, DLT, legal, Gurgaon pilot. [details](./M10-launch.md)

## Dependency graph
```mermaid
flowchart LR
    M0[M0 Foundations] --> M1[M1 Identity]
    M1 --> M2[M2 Core API]
    M2 --> M3[M3 Realtime chat]
    M2 --> M4[M4 Matching]
    M3 --> M4
    M2 --> M5[M5 Media calling]
    M3 --> M5
    M4 --> M5
    M1 --> M6[M6 Mobile]
    M2 --> M6
    M3 --> M6
    M4 --> M6
    M5 --> M6
    M3 --> M7[M7 Safety]
    M6 --> M7
    M2 --> M8[M8 Verification]
    M4 --> M8
    M6 --> M9[M9 Hardening]
    M9 --> M10[M10 Launch]
    M7 --> M10
    M8 --> M10
```

## Parallel non-engineering tracks (start early - long lead times)
These do not block coding but block launch, so kick them off in parallel from M0:
- Register a business entity (needed for DLT, payment KYC, org dev accounts).
- Start TRAI DLT registration for OTP SMS (sender + templates).
- Create Apple Developer ($99/yr) and Google Play ($25 one-time) accounts.
- Draft Terms of Service + Privacy Policy (DPDP Act, India).
- Begin recruiting initial Gurgaon Listeners for the pilot.

## Definition of Done (applies to every milestone)
- Code reviewed + merged via PR with green CI (lint, typecheck, tests, scan).
- Tests written (unit + integration where relevant).
- Observability: metrics/logs/traces for new paths.
- Docs updated if behavior diverges from these specs.
- Exit criteria demonstrably met.
