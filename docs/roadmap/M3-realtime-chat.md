# M3 - Realtime Presence & Chat

## Objective
Provide real-time text chat, presence (who is online), and session signaling via Centrifugo, with ephemeral message storage.

## Why it matters
Chat is a first-class product surface (Seekers who prefer typing for privacy) and the signaling backbone for matching (M4) and call ringing (M5).

## Dependencies
- M0 (Centrifugo + Redis), M1 (identity/JWT), M2 (sessions, membership).

## Scope
In: Centrifugo deploy/config, channel auth, chat messaging, presence, typing, ephemeral storage, moderation hook.
Out: matching/dispatch logic (M4), media (M5).

## Task breakdown
1. Deploy + configure Centrifugo: Redis broker, JWT channel auth, channels `user:{uuid}`, `session:{sessionId}`, `presence:listeners`.
2. Server-issued subscribe tokens scoped to membership (a user can only join their own + their active session channels).
3. Chat: message contract `{sessionId, senderAlias, body, ts, clientMsgId}`; server membership validation; moderation hook (M7 fills rules); fan-out; Redis TTL store; history-on-join (last N messages); typing indicators.
4. Presence: listener online/offline heartbeat -> Redis; presence events published; stale cleanup via TTL.
5. Define the client protocol (events, payloads) so the mobile app (M6) has a clear contract.

## Technical design notes
- Messages are ephemeral: stored in Redis with TTL, deleted on session end + short grace. No durable message table by default (see security doc).
- `presence:listeners` is server-driven (the server publishes curated availability) to avoid leaking the full online set.
- Idempotency via `clientMsgId` to dedupe on reconnect.

## Deliverables
- Working real-time chat + presence between two clients (via a test harness/CLI before the app exists).
- Channel auth enforced.

## Exit criteria
- Two clients exchange messages in real time.
- Messages expire per TTL.
- Presence is accurate and self-heals on disconnect.
- Unauthorized channel subscription is rejected.

## Risks
- WebSocket reconnect storms - ensure backoff + idempotent reconciliation.
- Privacy leak via presence - keep online lists server-curated.
