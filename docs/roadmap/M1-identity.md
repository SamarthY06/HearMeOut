# M1 - Identity & Anonymous Auth

## Objective
Let a device log in anonymously via phone OTP, receive JWTs, and get an anonymous identity (UUID + alias). The phone number is used only for login and is never exposed.

## Why it matters
Every other feature needs an authenticated, anonymous identity. Auth is also the first abuse surface (SMS bombing, brute force), so it must be hardened from the start.

## Dependencies
- M0 (server skeleton, Redis, Postgres, config/secrets, CI).
- SMS provider account (MSG91 + Twilio fallback). DLT registration can proceed in parallel (sandbox/test until live).

## Scope
In: OTP request/verify, anonymous identity creation, JWT issue/refresh, rate limiting, role selection.
Out: profiles/listener catalog details (M2), realtime (M3).

## Task breakdown
1. `auth` module in `services/server` with Connect-Go endpoints: `RequestOtp`, `VerifyOtp`, `RefreshToken`.
2. SMS integration: provider interface + MSG91 client + Twilio fallback + circuit breaker.
3. OTP store in Redis: hashed OTP with TTL (~5 min), attempt counter, single-use consumption.
4. Rate limiting: per-phone + per-IP limits, exponential backoff, max attempts (anti brute-force, anti SMS-cost abuse).
5. Identity creation: `accounts` (phone_hash via HMAC), `profiles` (random alias generation), role ('seeker'|'listener') selection.
6. JWT: access (~15 min) + rotating refresh; signing key management; auth middleware; helpers to mint channel/room tokens (used in M3/M5).
7. Audit logging for auth events; replay protection.

## Technical design notes
- phone_hash = HMAC(phone, server_secret); raw phone never stored or returned.
- Alias generated from a curated wordlist + number; uniqueness not required (display-only) but avoid collisions within a session.
- Refresh-token rotation with reuse detection (revoke family on reuse).
- See architecture/security-and-anonymity.md for the full token model.

## Deliverables
- Working anonymous auth API + unit/integration tests.
- Rate-limit + abuse protections verified.

## Exit criteria
- A device requests an OTP, verifies it, receives access + refresh JWTs, and an identity (UUID + alias) is persisted.
- Rate limits and backoff demonstrably enforced.
- Integration tests pass in CI (ephemeral Redis/Postgres).

## Risks
- DLT not live yet - use provider sandbox/test mode; do not block M1 on DLT.
- SMS cost/abuse - ensure limits are correct before any public exposure.
