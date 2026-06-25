# M4 - Matching & Dispatch

## Objective
Reliably connect a Seeker to a free, verified Listener, with fairness, capacity limits, and backpressure (no thundering herd). Support "same Listener again" and "switch to a different one".

## Why it matters
Listeners are the scarce resource. Naive "list + everyone requests" causes unfairness, double-booking, and overload. Dispatch quality directly determines whether a Seeker actually gets to talk.

## Dependencies
- M2 (sessions, listener catalog), M3 (presence, signaling channels).

## Scope
In: online-listener registry, candidate filtering/ranking, dispatch queue, ring/accept/decline/timeout/fallback, concurrency safety.
Out: the actual media call (M5), UI (M6).

## Task breakdown
1. Online Listener registry in Redis: `online:listeners` set + per-listener hash `{topics, langs, load, lastSeen}` with heartbeat TTL.
2. Candidate filtering: topic/language match, verified only, not at capacity; exclude previous Listener (switch) or prefer previous (affinity).
3. Ranking: affinity > rating > least-recently-busy (fairness) > lowest current load.
4. Dispatch queue with bounded per-Listener concurrency; if no Listener free, enqueue with an ETA.
5. Ring protocol: publish ring to the Listener's `user:{uuid}` channel; handle accept/decline/timeout (~20s); on decline/timeout, fall to the next candidate.
6. Concurrency safety: atomic Redis ops (Lua) so a Listener is never double-assigned; server-authoritative, idempotent session state.

## Technical design notes
- See architecture/lld.md (matching algorithm) and scaling-and-capacity.md (dispatch at scale).
- All state in Redis so any server replica can advance any request.
- Ring timeout + fallback ties into M5 call setup and into chat-mode requests alike.

## Deliverables
- Matching/dispatch service + tests under concurrency (race + fairness tests).

## Exit criteria
- A Seeker reliably reaches a free Listener.
- No double assignment under concurrent load.
- Fairness, timeouts, and fallback verified by tests.
- When no Listener is free, the Seeker is queued with an ETA (graceful, not a failure).

## Risks
- Race conditions under load - cover with Lua atomicity + concurrency tests.
- Starvation/unfairness - validate least-recently-busy ranking.
