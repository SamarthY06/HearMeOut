# Backend hardening audit, 2026-09

**Method.** Four auditor agents each enumerated normal, edge and failure scenarios for one dimension (concurrency, resource/FD leaks, error handling, scaling) and checked them against the code. A paired adversarial verifier re-read every cited line and tried to refute each finding, dropping anything already handled, unreachable, or theoretical. 25 findings survived (21 distinct fixes). Scope: the Go backend (`services/server`).

**Outcome.** Every Tier 1 (money) and Tier 2 (scaling) finding is fixed; Tier 3 is fixed except one low item, deferred below with reasons. Each money fix has a test that reproduces the original race, and those tests were mutation-checked: the old behavior was re-introduced and the test failed. Final state: `go test -race -p 1 ./services/server/...` passes 31/31 packages with no data races. Deployed to prod on 2026-09-29 (schema 0035).

## Resolution

| # | Sev | Finding | Status |
|---|-----|---------|--------|
| 1 | Critical | `Withdraw` debited the wallet and inserted the payout row in two transactions | Fixed: one tx, wallet row locked, withdrawable recomputed under the lock (`310a93c`) |
| 2 | Critical | Razorpay retry returned noop on a paid-but-uncredited intent | Fixed: re-drives the idempotent credit, writes detached from client cancel, plus a reconciler (`310a93c`, `255d7a5`) |
| 3 | High | Teardown swallowed Settle/Release errors; no reconciler | Fixed: retried detached resolution + `ReconcileEscrows` backstop (`310a93c`) |
| 4 | High | `Accept` rekeyed the fee after going visible, error discarded | Fixed: fund + record before visible, abort cleanly on failure (`310a93c`) |
| 5 | Medium | `StartCall` held the fee, then swallowed the active-call write error | Fixed: undo the escalation on failure (`310a93c`) |
| 6 | Medium | `Cancel` raced `Accept`: refunded seeker on a live paid call | Fixed: the per-request claim owns the outcome for Accept, Cancel and timeout (`310a93c`); app opens the session on `already_matched` (`14fe69d`) |
| 7 | High | DB pool fixed at 20, no lifetime | Fixed: env-tunable, default 40, lifetime 30m (`b5249c8`) |
| 8 | High | Default HTTP transport (2 idle conns/host) | Fixed: tuned transports for Centrifugo and FCM (`b5249c8`). FD limit verified at 524,288 on prod, no change needed |
| 9 | High | Seek published offers serially, one UPDATE per listener | Fixed: concurrent publish, one batched UPDATE (`255d7a5`) |
| 10 | Medium | Unbounded push goroutine fan-out | Fixed: bounded in-flight pushes, excess shed and counted (`b5249c8`) |
| 11 | Medium | Sweeper did one GET per active request | Fixed: batched MGET; transport errors skip the tick instead of unmarking (`255d7a5`) |
| 12 | Medium | Matcher loaded and scored the whole online pool per seek | Fixed: filter-aware bounded loading with top-up, parsed-prefs LRU (`b393936`, wired in `255d7a5`) |
| 13 | Medium | 4 moderation workers | Fixed: default 8, plus a dedicated Redis client so blocking queue reads can't starve the shared pool (`b5249c8`) |
| 14 | Medium | Background loops had no panic recovery | Fixed: supervised with recover + backoff (`b5249c8`) |
| 15 | Low | Loops ignored shutdown | Fixed: stop after HTTP drains, bounded wait before pools close (`b5249c8`) |
| 16 | Low | Concurrent End double-counted reliability counters | Fixed: counters only for the caller that performed the end (`310a93c`) |
| 17 | Low | `matchReq` read-modify-write without CAS | **Deferred.** No money impact now that the claim decides every outcome; a lost update only costs about one wave window of delay and self-heals |
| 18 | Low | `Accept` left the claim set after a post-claim error | Fixed: claim released on every abort path (`310a93c`) |
| 19 | Low | Admin rate-limiter map never evicted | Fixed: janitor evicts stale keys (`b5249c8`) |
| 20 | Low | HTTP server had only a header timeout | Fixed: 120s read/write/idle; 5m on the two verification upload paths (`b5249c8`) |
| 21 | Low | `AffinityListeners` unbounded, unindexed | Fixed: 50 most recent, partial index 0034 (`b393936`) |

**Found during the fixes, beyond the audit:**
- A ghosted listener on a chat escalated to a call stranded the seeker's fee (held under a `call:` ref the ghost path never released). Fixed and tested.
- Concurrent `EndCall` from both parties counted the session twice; now takes the active-call record atomically (`GETDEL`).
- `TerminateForSafety` had the same double-count; fixed with the End flag.
- Raising moderation workers would have exhausted the shared Redis pool; the queues now have their own client.

**Not covered by this audit:** the mobile and admin apps (single-threaded UIs), and live behavior of a real voice call on prod, which still needs a two-device end-to-end pass.

---

# Original verified report


## Honest bottom line

The backend is **largely sound in its hard parts** and does not need a rewrite. The matching state machine is genuinely well-built: `claimForMatch` is a real single-winner SETNX tiebreak, escrow `Release` is idempotent, `Settle`/`Release` take the row `FOR UPDATE`, `RecordOutcome` is an upsert, and the wave/fan-out matcher is coherent. Most of the "PLAUSIBLE/low" findings are exactly that, bounded, self-healing state drift with no money impact, and I have not inflated them.

There is, however, **one real and systematic architectural flaw**, and it is where the money is: **every money-critical operation is done as two separate transactions/steps, the second step's error is swallowed, and there is no reconciler backstop anywhere.** This single pattern is the root cause of the 5 confirmed money-loss findings (`Withdraw`, the Razorpay credit, `EndCall` settle, `Accept` rekey, `StartCall` hold). The codebase already contains the correct pattern, `PayEarnings` and `RefundPayout` do `moveTx` + INSERT inside one `tx`, so `Withdraw` and the payments webhook are simply not using the idiom the same repo already established. Fixing this one class of bug (make each money op a single transaction, and add a held-escrow reconciler as defense in depth) closes the entire critical/high money cluster.

The remainder is ordinary pre-scale hardening the user explicitly asked for: the pool ceiling of 20, untuned outbound HTTP transports, a synchronous publish on the seek hot path, and unbounded push goroutines. None of these corrupt data; they cap throughput and can churn FDs under load. They are worth doing before a real traffic ramp but are not emergencies at single-VM launch scale.

Two things the source findings slightly over-stated, corrected here: (a) an unrecovered goroutine panic **crashes the whole process**, it does not "keep serving while settlement dies"; (b) the admin rate-limiter leak cannot be farmed by XFF spoofing because `clientIP` takes the rightmost trusted-proxy entry.

---

## Tier 1: Money loss / data corruption (fix before release)

**All five share one fix pattern: make the two steps a single transaction, and stop discarding the second step's error.**

### 1. `Withdraw()` is two transactions, not one: CRITICAL
`payout_method.go:81`, `r.move()` opens and **commits** its own tx (balance→0, ledger `payout` -bal), and only then does the separate `r.pool.Exec` at :84 INSERT the `listener_payouts` row. A crash / pool reset / transient INSERT error in that window leaves the wallet debited with **no payout row**: `WithdrawableBalance` now nets to 0 (the `payout` ledger entry already exists), so the listener can never re-withdraw, and the operator's `PendingPayouts` view has nothing to pay and nothing to refund. The money is gone with zero trace. Secondary: `idem` is `"payout:"+accountID+":"+uuid.NewString()`, a fresh UUID per call, so it is not idempotent and two concurrent instant withdrawals can each pass `requireFunds` and write two payout rows (double cash-out) when the listener also holds top-up balance. The doc comment claims "Atomic.", it is not.
**Fix:** rewrite `Withdraw` to mirror `PayEarnings`: `Begin` → `SELECT balance_paise FOR UPDATE` → compute net inside the tx → `moveTx(tx, kindPayout, -bal, idem)` → INSERT `listener_payouts` in the **same** tx → `Commit`. Make `idem` deterministic (e.g. `payout:<accountID>:<day-or-pending-guard>`) so retries/concurrent calls are no-ops.

### 2. Razorpay webhook under-credits permanently on retry: CRITICAL
`payments/handler.go:129/139`, `MarkPaid` commits `created→paid` in its own tx, then `wallet.Topup` runs as a **separate** call. If `Topup` fails (DB blip, pool exhaustion, or `r.Context()` cancelled because Razorpay's webhook client timed out mid-request), the handler 500s and Razorpay retries, but on retry `ByOrder` returns `status='paid'`, so the guard at :116 returns `{"status":"noop"}` **without ever crediting**. The user paid real money, the intent says paid, no `topup:` ledger row is ever written, and there is no reconciler over paid-but-uncredited intents. Double-credit on replay is correctly prevented; the confirmed defect is permanent **under**-credit.
**Fix:** add `MarkPaidTx(tx)` and call `moveTx` for the topup in the **same** transaction, committing together. Or, since `Topup` is already idempotent on `topup:<payID>`, on retry when `status=='paid'` re-drive `Topup` (guarded by absence of the topup ledger row) instead of returning noop at :116.

### 3. Escrow teardown swallows Settle/Release errors with no reconciler: HIGH
`session/service.go:1421` (`EndCall` Settle), plus `ghostSession` :983, `failRequest` :691, `Cancel` :902, every terminal path drops the `Settle`/`Release` error, then deletes the Redis active-call record / flips the session or request to a terminal state that nothing re-selects. A single transient DB error on `Settle` leaves the escrow `state='held'` **forever**: listener unpaid, seeker unrefunded, and there is no sweeper over held escrows anywhere (confirmed by grep). The "best-effort, never block teardown" design destroys the only reference to the money before the move is guaranteed.
**Fix (defense-in-depth, also backstops #4 and #5):** extend `RunSweeper` with a reconciler that selects escrows still `state='held'` whose session/request is terminal past a grace window and re-drives `Settle` (if engaged) or `Release`. Best: settle/release in the **same tx** as the End/SetMode state transition.

### 4. `Accept` rekey is outside the session tx and its error is discarded: HIGH
`session/service.go:765`, `_ = s.escrow.Rekey(ctx,"request",req.ID,"session",sess.ID)` after `repo.Create` at :733. If `Rekey` fails or the process crashes between :733 and :765, the escrow stays keyed to `ref_type='request'` but the request is now `status='matched'`, which no `failRequest`/`Cancel` path re-touches; `EndCall`'s `Settle` looks up `ref_type='session'`/`'call'` and gets `ErrNoEscrow` (also swallowed). Seeker's fee sits held under the stale request key forever; listener works for free.
**Fix:** check the `Rekey` error and roll back the accept (release the claim, as the other error paths do) on failure, or create the session and rekey in one transaction. The #3 reconciler should also recognize escrows keyed to a request whose session is live.

### 5. `StartCall` holds the fee before persisting the (runtime-only) active-call ref: MEDIUM (money loss)
`session/service.go:1345`, `callRef = sessionID+':'+UnixNano()` is a runtime value; the fee is held (committed) at :1345, then `setActiveCall` at :1364 **swallows its Redis error**. If that Redis write fails or the process crashes in between, the escrow is held under `ref_id='<session>:<nanos>'`, a string that exists nowhere persisted, so `EndCall` returns `hasCall=false` and never settles/releases it.
**Fix:** persist the active-call record in the same commit as the Hold, or derive `callRef` deterministically from persisted state (session id + a stored call counter) so `EndCall` can reconstruct it; and stop swallowing the `setActiveCall` error, on failure, release the hold and abort.

### 6. `Cancel` vs `Accept` race → free paid call: MEDIUM (money loss)
`session/service.go:902`, `Cancel` has no `req.Status` guard and unconditionally `Release`s the request escrow. If a seeker taps Cancel in the window after `Accept` passed `claimForMatch`+`repo.Create` but before `Rekey`, `Release` refunds the seeker and `Accept`'s subsequent `Rekey` (`WHERE state='held'`) matches 0 rows with the error discarded, seeker refunded **and** listener delivers a real paid call for free.
**Fix:** gate `Cancel` on the single-winner claim (refuse when `req.Status=='matched'`, or check `claimForMatch` before releasing), and in `Accept` treat a 0-rows `Rekey` as failure and roll back rather than proceeding unfunded.

> **Note (context cancellation amplifier):** running the committed second step on `r.Context()` (handler.go:139, payout_method.go:84, service.go:1421) turns a rare DB fault into a routine client-timeout. The single-transaction fixes above eliminate this window entirely; if any two-step path is kept, run step 2 on `context.WithoutCancel(ctx)` with its own timeout.

---

## Tier 2: Scaling limits that bite under load (fix before a traffic ramp)

### 7. DB pool hardcoded at 20, not env-tunable, no MaxConnLifetime: HIGH
`platform/db/db.go:23`, 20 connections shared between all HTTP handlers (a seek is ~7 queries) and ~14 always-running worker goroutines (4 chat-mod + 4 transcript-mod + sweeper + schedule/admission/payout). A few hundred concurrent seeks blocks on `Acquire` and p99 blows past the 300ms budget. No `MaxConnLifetime` means connections are never cycled (breaks behind PgBouncer/failover).
**Fix:** read pool size from `DB_MAX_CONNS` (default ~40–100, sized vs Postgres `max_connections` minus worker count), add `MaxConnLifetime` (~30–60m) and a small `MinConns`.

### 8. Outbound HTTP clients use the default transport (2 idle conns/host): HIGH
`platform/events/events.go:28` (Centrifugo, the hottest path, every offer/message/presence/match publishes synchronously) and `push/fcm.go:35`, both use no custom transport, inheriting `MaxIdleConnsPerHost=2` and unlimited `MaxConnsPerHost`. Above ~2 concurrent publishes the transport opens and discards a fresh TCP+TLS conn per publish, churning sockets into TIME_WAIT and adding a full handshake to every publish under load.
**Fix:** give the Centrifugo and FCM clients a shared tuned `*http.Transport` (`MaxIdleConns`~100, `MaxIdleConnsPerHost`~100, `IdleConnTimeout`~90s, a `MaxConnsPerHost` cap ~32); raise the process `nofile` ulimit in the unit file.

### 9. Seek hot path serializes synchronous Centrifugo publishes + a DB UPDATE per listener: HIGH
`session/service.go:632`, `Request` → `dispatchWave` runs synchronously on the request goroutine, looping the wave with a Postgres `IncrementOffered` then a synchronous `publishOffer` (5s timeout) per listener. A wave of 5 serializes 5 round-trips + 5 UPDATEs before `Request` returns; a degraded Centrifugo makes one seek take up to ~25s while holding pool connections.
**Fix:** return `RequestResult` as soon as the wave is reserved; fan the per-listener publishes out concurrently (bounded errgroup) or off the request goroutine; batch the counter into one `UPDATE ... WHERE account_id = ANY($ids)`.

### 10. Unbounded push goroutine fan-out + FCM has no MaxConnsPerHost: MEDIUM
`realtime/service.go:456` (per chat message) and `session/service.go:283` (per offer/match) both `go func(){ WithTimeout(Background,10s); NotifyAccount() }()` with no semaphore, and `NotifyAccount` does synchronous per-device HTTP. Under a message burst with elevated FCM latency, goroutines accumulate at ~rate×10s and each holds an FCM socket (capped at 2 idle/host), climbing FDs and memory with no ceiling. (This merges the two duplicate push findings and overlaps the FCM half of #8.)
**Fix:** route best-effort pushes through a fixed-size buffered semaphore or small worker pool in `push.Pusher` (acquire/defer-release, shed-with-metric when full); `notifyRecipient`/`pushNotify` enqueue instead of spawning unbounded.

### 11. Sweeper: SMEMBERS + sequential GET per request every 3s: MEDIUM
`session/service.go:909`, single goroutine, serial `get` per active id each tick; `GhostCandidates` drains only `LIMIT 100`/tick. At thousands of in-flight searches a sweep can exceed 3s, stretching the period so offer escalation, request timeouts and held-fee releases all lag.
**Fix:** pipeline the per-id reads (MGET/pipeline); drive expiry off a Redis ZSET scored by deadline (`ZRANGEBYSCORE`) instead of scanning the whole set; raise/loop the ghost LIMIT.

### 12. Matcher loads and scores the entire online pool per seek: MEDIUM
`session/match.go:192`, `ZRANGE availableSetKey 0 -1` (no cap) → HMGET every id's prefs → JSON-unmarshal one `Prefs` per candidate → score+sample all. Cost scales as `online_pool × seek_rate`; ~1000 online × ~100 seeks ≈ 100k unmarshals/burst.
**Fix:** pre-filter in Redis before loading prefs (secondary ZSETs by language/topic/gender, or a Lua-side sample) so only a bounded candidate set is loaded and scored; cache parsed prefs.

### 13. Moderation worker pool (default 4) can't keep peak volume: MEDIUM
`platform/config/config.go:153`, 4 chat + 4 transcript workers, each strictly sequential, each LLM scan up to ~30s → sustained throughput capped at ~4 concurrent scans, so terminate-grade content can be caught minutes late under hundreds of concurrent chats. Degrades to latency, not crash (stream sheds oldest at MaxLen 100000).
**Fix:** size workers to peak `rate × scan-latency` (dozens) and/or add a bounded semaphore fanning scans within each worker; expose and alert on `queue.Depth()`; document per-replica math.

---

## Tier 3: Resilience / correctness gaps (cheap, do opportunistically)

### 14. Background workers have no panic recovery: MEDIUM (crash)
`cmd/server/main.go:232/238`, `RunSweeper` and `RunWorker` are bare `go` with for/select loops and no `recover`; `recoverMiddleware` only wraps HTTP handlers. Any panic in `Sweep`/`ghostSession`/`Tick` aborts **the whole process** (not just settlement). No concrete trigger identified today, so this is a resilience gap, not a demonstrated crash.
**Fix:** wrap each loop's per-iteration body in a `func` with `defer/recover` that logs and skips the bad iteration.

### 15. Workers launched with `context.Background()` instead of the cancellable ctx: LOW
`cmd/server/main.go:232/238` and the two moderation pools (:350/:435) pass `context.Background()`, so `RunSweeper`'s `<-ctx.Done()` is unreachable and they keep hitting the pool/Redis during drain (`runWeeklyPayoutWorker`/`runAdmissionWorker` correctly use `ctx`, proving the omission). Shutdown-only impact.
**Fix:** pass the cancellable `ctx` to all four.

### 16. `End`/`ghostSession` double-apply reliability counters on a lost race: LOW
`session/service.go:1181/1190`, `repo.End` falls back to `Get` on `ErrNoRows`, so both concurrent enders see `status=='ended'` and both run the non-idempotent `IncrementSessionCount`/`IncrementGhostCount` (`col = col + 1`). Skews the matcher's accept/ghost-rate ranking; no money impact (escrow is idempotent).
**Fix:** have `repo.End` return a `flipped` bool (RETURNING vs Get fallback) and gate the increments on `flipped==true` in both `End` and `ghostSession`.

### 17. `matchReq` read-modify-write with plain SET, no CAS: LOW
`session/request.go:104`, Decline/Sweep/Accept all `get→mutate→save` the same key with no WATCH/MULTI/Lua; last-writer-wins loses a Decline update (whole-wave-declined fast path may miss, adding ~one waveWindow of delay) or briefly resurrects an offered record. Self-heals via `claimForMatch`; no money loss.
**Fix:** wrap mutations in WATCH-MULTI-EXEC / Lua CAS, or model `Outstanding` as a Redis set with atomic SREM + SCARD.

### 18. `Accept` leaves the `reqWon` claim set on a post-claim error: LOW
`session/service.go:735`, on `repo.Create` failure after `claimForMatch` won, only the pool claim is rolled back; `reqWon:<id>` (TTL 10min) stays set, so every later `Accept` returns `ErrOfferGone` until the 120s request Deadline sweeper fails+releases it. Money safe, wedge not permanent.
**Fix:** add `releaseMatchClaim(ctx,id)` (DEL `reqWonPrefix+id`) and call it on the post-claim error paths (:726, :735) alongside `SetAvailability(true)`.

### 19. Admin login rate-limiter map never evicts: LOW
`admin/handler.go:783`, `allow` prunes a key's slice in place but never `delete`s the key and has no janitor, so each distinct source IP leaves a permanent entry for the process lifetime. Bounded and small (rightmost-XFF `clientIP` can't be spoof-farmed; admin-only route; ~100 bytes/entry), not the security hole it might look like.
**Fix:** add a `time.Ticker(window)` janitor that deletes keys whose timestamps are all stale (do **not** rely on delete-when-empty inside `allow`, it never runs again for a one-time IP), or route admin login through the existing Redis TTL limiter.

### 20. HTTP server sets only `ReadHeaderTimeout`: LOW
`platform/httpserver/server.go:85`, no `ReadTimeout`/`WriteTimeout`/`IdleTimeout`, so a slow-body/slow-read client can pin a connection + handler goroutine (+ any DB conn it holds) indefinitely. Header-slowloris is already blunted.
**Fix:** set `ReadTimeout`, `WriteTimeout` (above the longest non-streaming handler), and `IdleTimeout`.

### 21. `AffinityListeners` runs per seek with no LIMIT: LOW
`session/repo.go:511`, `SELECT DISTINCT listener_id FROM outcomes WHERE seeker_id=$1 AND would_reconnect=true` with no LIMIT and (likely) no composite index; a long-tenured seeker returns an unbounded set per seek. Bounded by one user's history.
**Fix:** cap to the most recent/highest-signal N and add a composite index on `outcomes(seeker_id) WHERE would_reconnect=true`.