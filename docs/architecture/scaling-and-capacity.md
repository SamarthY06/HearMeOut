# Scaling & Capacity (taking lots of requests)

## Capacity model (Listeners are the scarce resource)
- Set explicit targets to design and load-test against, e.g.: N concurrent active calls, M concurrent chat sessions, K auth/match requests per second. Size each tier to the target, then load test to confirm and find the real ceiling.
- The bottleneck is rarely the API; it is (a) available Listeners and (b) media-node bandwidth/CPU. Plan media capacity per concurrent-call target and pre-warm for peaks (e.g. late-night).

## Per-tier scaling
- Control plane (Go): stateless, horizontal behind LB; autoscale on CPU/RPS; fast cold start.
- Signaling (Centrifugo): cluster with Redis broker; scale by adding nodes.
- Media (LiveKit + coturn): add nodes; distributed mode via Redis; health/region-aware room placement; coturn pool sized to concurrent relayed legs.
- Redis: start single, move to Redis Cluster; separate logical concerns (presence vs queues vs cache) to avoid hot-keying.
- Postgres: vertical -> read replicas + PgBouncer -> partition sessions by month -> shard only if truly needed.
- Async: NATS JetStream / Redis Streams for notifications, telemetry, verification, analytics; smooths spikes with backpressure.

## Dispatch / matching at scale
- Capacity-aware queue: bounded per-Listener concurrency; fair dispatch (least-recently-busy + rating + affinity); ring timeout with fallback; if no Listener is free, queue with an ETA (never a thundering herd).
- Atomic Redis operations (Lua scripts) guarantee a Listener is never double-assigned under concurrency.

## Resilience patterns
- Rate limiting + quotas at the edge.
- Circuit breakers around SMS / push / external APIs.
- Graceful degradation: chat stays up even if calling is degraded.
- Idempotency keys on session operations.
- Health/readiness probes everywhere.

## Load, soak & chaos testing (before launch - see M9)
- k6 for HTTP + WebSocket (auth, matching, chat fan-out).
- LiveKit load tester for concurrent relayed audio sessions.
- Soak tests (sustained load over hours) + spike tests.
- Basic chaos: kill a media node, drop a Redis replica - verify failover and auto-recovery.

## Cost-vs-scale notes
- Audio-only keeps media bandwidth tiny, so scaling calls is cheap relative to video.
- Ephemeral messages (Redis TTL) keep storage and DB write load low.
- Single in-region deployment avoids cross-region egress until multi-region is justified by the user base.
