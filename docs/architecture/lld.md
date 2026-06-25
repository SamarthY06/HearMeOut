# Low-Level Design (LLD)

## Data model (PostgreSQL) - minimal, privacy-first
- accounts: id (uuid pk), phone_hash (unique HMAC - never store raw phone), role ('seeker'|'listener'), created_at, status. Index on phone_hash.
- profiles: account_id (fk), alias, languages text[], topics text[], city. (No real name/photo.)
- listeners: account_id (fk), bio, verification_status ('pending'|'verified'|'rejected'), rating numeric, total_sessions int. Partial index where verification_status='verified'.
- sessions: id (uuid pk), seeker_id, listener_id, mode ('chat'|'call'), status, started_at, ended_at, duration_sec. Indexes on (listener_id, started_at), (seeker_id, started_at). Partition by month (started_at) once volume grows.
- reports: id, session_id, reporter_id, reason, details, created_at, resolution.
- verifications: account_id, doc_type, doc_ref (R2 key, access-controlled), reviewer_id, decision, decided_at.

Messages are NOT a durable table by default: they live in Redis with a TTL (deleted on session end + short grace). Optional encrypted archive only if a session is reported.

Anonymity rule enforced in serializers: clients only ever receive `{uuid, alias, topics, rating}`. phone_hash and any identifying fields never leave the server.

## APIs (Connect-Go: gRPC internally + HTTP/JSON at the edge)
Auth:
- POST /auth/otp/request, POST /auth/otp/verify, POST /auth/refresh
Catalog & sessions:
- GET /listeners?online=true&topic=&lang= (only verified, only safe fields)
- POST /sessions (request), POST /sessions/:id/accept, POST /sessions/:id/end
- POST /sessions/:id/report, POST /sessions/:id/rate
Calls:
- POST /calls/:sessionId/token (mint LiveKit token + ephemeral TURN credentials, relay-only ICE)
Listener:
- POST /listeners/availability (online/offline)
Verification:
- POST /verifications (upload), admin review endpoints

## Realtime channels (Centrifugo, WSS, JWT-scoped)
- user:{uuid} - personal channel: incoming request/ring, session-active, system events.
- session:{sessionId} - chat messages + typing + presence for an active session (membership validated server-side).
- presence:listeners - availability fan-out (server-driven to avoid leaking who is online).

Chat message contract: `{sessionId, senderAlias, body, ts, clientMsgId}`. Server validates membership, applies moderation hook, fans out, writes to Redis with TTL.

## Matching algorithm
- Online verified Listeners kept in Redis: a set `online:listeners` plus per-listener hash `{topics, langs, load, lastSeen}` with heartbeat TTL.
- Candidate set = filter by topic/language AND not at capacity AND verified.
- Ranking: affinity (same Listener again if requested + available) > rating > least-recently-busy (fairness) > lowest current load.
- "Switch to a different Listener" excludes the previous listenerId.
- Ring with timeout (~20s); on decline/timeout, fall to next candidate; if none free, queue with ETA. Atomic Redis ops (Lua) prevent double-assignment.
- State is in Redis so any server replica can handle any step.

## Session state machine
```mermaid
stateDiagram-v2
    [*] --> Requested
    Requested --> Ringing: routed to listener
    Ringing --> Active: accepted
    Ringing --> Cancelled: timeout/decline/seeker_cancel
    Active --> Ended: either party ends
    Active --> Dropped: connection lost > grace
    Ended --> [*]
    Cancelled --> [*]
    Dropped --> [*]
```

## Core sequences

### Anonymous auth (OTP)
```mermaid
sequenceDiagram
    participant App
    participant Server
    participant Redis
    participant SMS
    App->>Server: requestOtp(phone)
    Server->>Redis: rate-limit check + store hashed OTP (TTL 5m)
    Server->>SMS: send OTP
    App->>Server: verifyOtp(phone, code)
    Server->>Redis: validate + consume OTP
    Server->>Server: find/create anonymous identity (UUID + alias)
    Server-->>App: JWT access (15m) + rotating refresh
```

### Presence, request, accept
```mermaid
sequenceDiagram
    participant Listener
    participant Seeker
    participant Cent as Centrifugo
    participant Server
    Listener->>Cent: go online (presence)
    Cent->>Server: presence event -> add to online set
    Seeker->>Server: list online verified listeners (filter)
    Seeker->>Server: requestSession(listenerId, mode)
    Server->>Cent: publish ring -> listener channel
    Listener->>Server: accept(sessionId)
    Server->>Cent: publish session-active to both
```
