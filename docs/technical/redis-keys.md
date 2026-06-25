# Redis Keyspace & Matching - exact

Redis (7.4) holds all hot/ephemeral state so Postgres stays off the hot path and any stateless server replica can serve any request. Use a single logical DB with namespaced keys; split to Redis Cluster at scale (hash tags `{...}` keep related keys on one slot).

## Key conventions
- Namespace prefix: `hmo:`
- Hash tags group keys that must be on the same cluster slot, e.g. `hmo:sess:{<sessionId>}:...`.

## OTP & auth (M1)
- `hmo:otp:<phone_hash_hex>` -> STRING = bcrypt/argon2 hash of the OTP. `SET ... EX 300` (5 min TTL), single-use (`GETDEL` on verify).
- `hmo:otp:attempts:<phone_hash_hex>` -> INT counter, `INCR` + `EXPIRE 900`; block after N.
- `hmo:rl:otp:phone:<phone_hash_hex>` and `hmo:rl:otp:ip:<ip>` -> sliding-window rate-limit counters.
- `hmo:refresh:<jti>` -> STRING(userId), `EX` = refresh TTL; rotation revokes old jti (reuse detection).

## Presence & availability (M3/M4)
- `hmo:online:listeners` -> SET of listener userIds currently online.
- `hmo:listener:<userId>` -> HASH `{ topics, langs, rating, load, capacity, lastSeen }`. Heartbeat refresh; TTL ~30s.
- `hmo:listener:<userId>:hb` -> STRING, `SET ... EX 30` heartbeat; on expiry a sweeper removes the listener from `online:listeners`.
- Index sets for fast filtering:
  - `hmo:idx:topic:<topic>` -> SET of online listener userIds with that topic.
  - `hmo:idx:lang:<lang>`  -> SET of online listener userIds with that language.
  - Candidate set = `SINTER online:listeners idx:topic:<t> idx:lang:<l>` minus capacity-full minus blocked.

## Fairness & load
- `hmo:fair:lastbusy` -> ZSET (member = listenerId, score = last-assigned epoch). Lowest score = least-recently-busy = picked first (fairness).
- listener `load` (current active sessions) stored in the listener HASH; compared to `capacity`.

## Sessions & ring (M2/M4/M5)
- `hmo:sess:{<sessionId>}` -> HASH `{ seekerId, listenerId, mode, status, createdAt }` (mirror of authoritative state; Postgres is durable record).
- `hmo:ring:{<sessionId>}` -> STRING, `EX 20` (ring timeout). On expiry -> fallback to next candidate.
- `hmo:queue:waiting` -> LIST/STREAM of queued seeker requests when no listener is free (with ETA computed from supply).

## Chat (M3) - ephemeral messages
- `hmo:chat:{<sessionId>}` -> LIST of JSON messages (`RPUSH`), capped via `LTRIM` to last N (history-on-join). TTL set on the key; deleted on session end + short grace.
- `hmo:chat:{<sessionId>}:seen` -> per-user last-read pointer (optional).

## Call telemetry (M5)
- `hmo:call:{<sessionId>}:stats` -> HASH of latest getStats summary (setupMs, iceState, jitterMs, lossPct, mos). Short TTL; also forwarded to Prometheus.

## Atomic dispatch (Lua) - prevents double-assignment
Run server-side via `EVAL`/`EVALSHA`. Picks the best free candidate atomically and reserves it.

```lua
-- KEYS[1] = candidate set key (precomputed SINTERSTORE result), e.g. hmo:cand:<reqId>
-- KEYS[2] = hmo:fair:lastbusy (ZSET)
-- ARGV[1] = sessionId
-- ARGV[2] = now epoch
-- ARGV[3] = ring ttl seconds
-- Returns: chosen listenerId or '' if none free

local members = redis.call('SMEMBERS', KEYS[1])
-- order candidates by least-recently-busy
table.sort(members, function(a, b)
  local sa = tonumber(redis.call('ZSCORE', KEYS[2], a) or 0)
  local sb = tonumber(redis.call('ZSCORE', KEYS[2], b) or 0)
  return sa < sb
end)

for _, lid in ipairs(members) do
  local hkey = 'hmo:listener:' .. lid
  local load = tonumber(redis.call('HGET', hkey, 'load') or 0)
  local cap  = tonumber(redis.call('HGET', hkey, 'capacity') or 1)
  if load < cap then
    -- reserve: bump load, mark last-busy, set ring with timeout
    redis.call('HINCRBY', hkey, 'load', 1)
    redis.call('ZADD', KEYS[2], tonumber(ARGV[2]), lid)
    redis.call('SET', 'hmo:ring:{' .. ARGV[1] .. '}', lid, 'EX', tonumber(ARGV[3]))
    return lid
  end
end
return ''
```

On decline/timeout: decrement `load` (`HINCRBY ... -1`), remove ring key, re-run dispatch excluding that listener. On accept: keep `load`, transition session to `active`, persist to Postgres.

## Why Lua here
The candidate scan + capacity check + reservation must be atomic, or two seekers could grab the same listener. A single `EVAL` runs to completion without interleaving, guaranteeing no double-assignment without distributed locks.
