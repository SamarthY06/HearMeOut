# HearMeOut — Master Implementation Plan (v2)

End-to-end plan for: payments (wallet, ₹50/30-min call), reliability (engagement +
re-match), waitlist, scheduling, STT + semantic moderation, async/low-latency
architecture, security hardening, a premium UI/UX overhaul, and the UI-driven test
framework that proves it all. Builds on the shipped matching core
(request→offer→accept, deterministic scorer, feedback, calls, realtime, safety scaffolding).

> **How to read this doc.** It is now **goal-oriented**: Part I states the *goals*
> — the outcomes a real person experiences — each with a **no-mock acceptance
> test** and honest status. Part II (everything from "§0 Principles" onward) is the
> **full implementation detail, unchanged**, which the goals draw on. Nothing from
> the original phase plan was removed; it was re-framed under the goals it serves.

---

# PART I — GOALS (what we're actually trying to achieve)

## North Star
> A person in distress can, **anonymously**, reach a **kind human who is actually
> present**, and have a **real supportive conversation** — by chat or voice, in
> **English or Hindi/Hinglish** — **safely, affordably, within minutes**.

## Rules of done (apply to every goal)
- **No mocking in what we call done.** Real audio on a real call, the real LLM,
  real providers. Mocks are scaffolding for in-progress work, never the finish
  line. (Razorpay is the one explicitly-deferred exception.)
- **Prove it like a user** — end-to-end on-device / on a real call, not just APIs.
- **No revisits** — a goal closes only when its real-world acceptance passes.
- **Per-phase gate:** before coding any phase I pause and answer — am I
  overcomplicating? am I assuming payloads or must I check real docs? is there an
  easy *and* right clean-code way? am I testing the user's actual experience? —
  then present the plan for approval **before** writing code.

## Goals → which phases serve them, acceptance, status

### G1 — "I'm heard fast." (matching & reliability)
*Connected to a present, suitable listener within minutes — or told why — never
stranded or charged for nothing.*
- **Serves / detail:** shipped matching core; **§5 Phase 2 Reliability**, **§6
  Phase 3 Waitlist**, **§8 Phase 5 Scheduling**.
- **No-mock acceptance:** on-device request→match→talk; ghost→auto-refund+re-find;
  waitlist gates seekers, listening skips; **real presence/heartbeat** so
  "available" = actually online.
- **Status:** matching, escrow-gated settlement, ghost-sweep, waitlist — built &
  tested. **Presence heartbeat — TODO.** Scheduling — TODO.

### G2 — "It's safe for me." (trust & safety)  ← current focus
*PII never leaks off-platform; abuse/scams stopped; self-harm met with help (never
punishment) — in chat AND live voice, English + Hinglish.*
- **Serves / detail:** **§7 Phase 4 STT + Moderation** (see the simplification
  note below), **§17 Reports & Admin**, safety items in **§11**.
- **No-mock acceptance:** ONE self-hosted LLM moderates every chat message AND
  every **real Whisper** voice-transcript chunk; on a **real LiveKit call** —
  spoken PII flagged, spoken abuse ends the call, a self-harm cue surfaces a
  helpline; in chat, typed PII masked + abuse terminates; hard self-harm recall
  test (EN + Hinglish).
- **Status:** real Qwen2.5 LLM moderation proven (abuse/self-harm/Hinglish); chat
  redaction UI-proven. **Refactor + real STT in progress (see simplifications).**

### G3 — "My money is safe and fair." (payments)
*Pay only for real connections; money goes to the listener; no double-spend;
failures refund automatically.*
- **Serves / detail:** **§3 Phase 0 Security & money foundation**, **§4 Phase 1
  Payment / Wallet**.
- **No-mock acceptance:** wallet/escrow hold→settle-on-engagement→refund-on-
  failure, no negative/double-spend; **real Razorpay UPI** top-up via signed
  webhook.
- **Status:** wallet/escrow/paywall/earnings — built & tested (on-device).
  **Razorpay — deferred (awaiting test keys).**

### G4 — "The conversation is real and good." (chat + voice)
*Real text chat and real two-party voice; AI companion when no human is free.*
- **Serves / detail:** shipped chat + calls; **§7** (STT), **§16 Phase 7 AI
  Companion**.
- **No-mock acceptance:** real two-party LiveKit call ("On call"); **real audio →
  real STT transcript** feeding G2; AI companion fallback within SLA.
- **Status:** calls & chat real & proven. **Real STT — TODO (with G2).** AI
  companion — later.

### G5 — "It's fast and it scales." (latency & scale)
*Feels instant under load; survives bursts + failures.*
- **Serves / detail:** **§10 Async & latency architecture**.
- **No-mock acceptance:** hot path <300ms; moderation/STT/payouts off it behind a
  durable, self-healing queue; analysis stateless → scales by replicas; LLM behind
  a swappable OpenAI-compatible endpoint (Ollama dev → vLLM on VM).
- **Status:** queue + async moderation built, load-tested, self-healing. Ongoing
  guardrail for every new feature.

### G6 — "We can run it in production." (operability)
*No mocked providers in the prod path; observable; compliant.*
- **Serves / detail:** **§3/§11 Security**, **§18 Data/Logs/Observability**, **§19
  i18n**, **§20 Engineering excellence**.
- **No-mock acceptance:** real SMS OTP, real push (FCM), migration runner, audit
  log, metrics/traces/SLOs, secrets rotated, DPDP basics.
- **Status:** migration runner ✅, metrics scaffold ✅. **Real SMS + push — TODO
  (need provider creds).** Hardening — ongoing.

> **Design system (§2)** is cross-cutting — it's the *feel* of every goal above.

## Architecture decisions / simplifications (amend §7 and §10)
1. **Moderation = ONE LLM, ONE pipeline.** Collapse the layered design (Presidio +
   spaCy + regex recognizers + crisis-floor + two-tier) into a single self-hosted
   LLM that classifies + redacts (PII, abuse, scam, self-harm, off-mission;
   multilingual incl. romanized Hindi). **Self-harm via explicit prompt + hard
   recall testing, not a keyword lexicon.** *Why: the layering existed mostly to
   prop up a weak small model; simpler is more correct + maintainable.*
2. **Unify chat + voice.** Typed chat and voice STT-transcripts both → same queue →
   same LLM → same actions. Voice can't be pre-masked (live audio), so **both are
   async deliver-then-react (~1s)** — accepted. Removes the sync Tier-1 pre-mask.
3. **Real Whisper STT** replaces the mock; tested on a real call.
4. **Self-hosted by default**; keep a thin fallback only for resilience. Analysis
   service = stateless compute (`/moderate` LLM + Whisper agent), Go owns actions.

## No-mock inventory & credentials needed
| Capability | State | To make real |
|---|---|---|
| Matching / wallet / waitlist / reliability / chat / calls | **real** | — |
| Moderation LLM (Qwen, self-hosted) | **real** | — |
| **STT (Whisper)** | **MOCK** | `faster-whisper` — no creds; doing in G2 |
| **SMS OTP** | **MOCK** | provider key (MSG91/Twilio) — **need from user** |
| **Push (FCM)** | **MOCK** | FCM service-account JSON — **need from user** |
| **Payments (Razorpay)** | wired, not live | test keys — **deferred (user holds)** |

Provided & in use: LiveKit Cloud, OpenAI key, conversation-encryption key.

---

# PART II — IMPLEMENTATION DETAIL (full, unchanged — by phase, serving the goals above)

---

## 0. Principles (apply to every phase)

1. **Hot path < 300 ms.** Only what renders the user's next action is synchronous; everything else is a background job. (Latency budgets in §10.)
2. **Server-authoritative money.** Clients never compute balances/prices. Atomic, idempotent, immutable ledger. (§4, §11.)
3. **Privacy-first moderation.** Sensitive transcripts never leave our infra; self-hosted models. (§7.)
4. **Config-driven knobs.** Fees, caps, timeouts, model names = server config, so we tune without redeploys and tests can shrink timers. (§13.)
5. **Calm-premium design.** Steal Hinge/Bumble *craft & motion*, not their gamified tone. Tone = Calm × Apple. (§2.)
6. **Prove it on-device.** Every feature gets a UI-driven e2e flow + dev stubs for money/time/audio. (§12.)
7. **Security is a track, not a task.** Rotate secrets before money; harden each surface as it lands. (§11.)

---

## 1. Phase map

| Phase | Deliverable | Depends on |
|---|---|---|
| **A. Design system** | Tokens, motion, component refresh, signature screens | — (do first; features ship in new look) |
| **0. Security & money foundation** | Secret manager, rate limits, admin 2FA, DB isolation, idempotency, wallet schema | A |
| **1. Payment / wallet** | Razorpay top-up, escrow, settlement, listener payouts | 0 |
| **2. Reliability** | Presence/heartbeat, engagement window, re-match, ghost penalty | 1 |
| **3. Waitlist** | Seeker gating, listener-skip, admission service | 0 |
| **4. STT + Moderation** | faster-whisper + Presidio + small LLM, two-tier, encrypted transcripts | 0 (async layer) |
| **5. Scheduling** | Propose/accept time, reminders, connect-at-time | 1, 2 |
| **6. Outcome instrumentation** | Outcome metrics → scorer weights (the moat) | 1 |
| **7. AI companion** | Speech-to-speech fallback (LiveKit Agent + OpenAI Realtime), metered billing | 1, 4 |
| **X. Async & latency** | Worker/queue, two-tier moderation, budgets | cross-cutting |
| **R. Reports + Admin console** | Report flow + web admin moderation w/ transcript review | 4 |
| **D. Data/Logs/Observability** | Migration runner, audit log, tracing, SLOs, alerting | cross-cutting |
| **i18n** | English + Hindi (app + models + helplines) | A |
| **E. Engineering/delivery** | CI/CD, tests pyramid, feature flags, resilience, DPDP | cross-cutting |

Recommended start: **A + 0 in parallel**, then **1**, then 2/3/4 fan out.

---

## 2. Track A — Design system overhaul ("Quietly premium")

**Why it reads "nursery":** flat surfaces, uniform type weight, zero depth, zero motion. Fix = hierarchy + depth + motion + restraint.

### 2.1 Foundations (`apps/mobile/src/theme/`)
- `tokens.ts` — single source of truth:
  - **Type scale** (display/title/heading/body/caption) with a humanist typeface (SF-feel; e.g. Inter or a licensed face), real line-heights, weights.
  - **Color**: layered dark surfaces (bg / surface / surfaceRaised / overlay), softened accents (calm teal primary, muted coral for calls, success/danger), **gradient tokens** (calming backgrounds), semantic tokens.
  - **Spacing / radius / elevation** scales; **blur** levels; **motion** tokens (durations, spring configs).
- `motion.ts` — shared spring presets (gentle, snappy, bouncy) + transition helpers.
- Optional light/"daytime" theme later.

### 2.2 Motion & interaction tech (deps to add)
`react-native-reanimated@3`, `react-native-gesture-handler`, `moti`, `@shopify/react-native-skia`, `expo-haptics`, `expo-blur`, `expo-linear-gradient`, shared-element transitions (expo-router shared transitions).

### 2.3 Component refresh (`apps/mobile/src/components/`)
Rebuild with depth + press states + haptics + spring:
`Button` (tactile press-scale + haptic), `Sheet` (gesture-draggable bottom sheet base), `Card` (elevation/blur), `Chip`, `TextField`, `Avatar`, `Badge`, `SegmentedControl`, `Skeleton` (loaders), `Toast`, `ProgressDots`. New: `BreathingOrb` (Skia), `AudioWaveform` (Skia), `SwipeCard` (offer card), `MoneyText`.

### 2.4 Signature screens (redesign, in order of impact)
1. **Searching** → `BreathingOrb` calm pulse (not a spinner).
2. **Offer card (listener)** → `SwipeCard`, drag-to-accept/pass + haptics.
3. **Session / Call** → glass call-bar, `AudioWaveform`, elegant timer, tactile mute.
4. **Onboarding** → animated progress, spring step transitions, warm welcome.
5. **Match reveal** → gentle shared-element transition into session.
6. **Home** → warmer hierarchy, depth, less flat.
7. **Feedback / resolved** → small affirmation moment.
8. **Wallet/top-up** → clean, trustworthy money UI.

**Testing caveat:** Maestro asserts flows, not motion. Animations verified via screenshots + manual review (called out in §12).

---

## 3. Phase 0 — Security & money foundation

### 3.1 Secrets (🔴 before any real money)
- Replace ALL dev defaults (`JWT_SIGNING_KEY=devsigningkey`, `PHONE_HMAC_SECRET=devhmacsecret`, `devturnsecret`, LiveKit `devkey`, Centrifugo `devsecret`, admin `changeme`).
- Introduce secret manager (Doppler/Vault/cloud KMS); per-env unique values; `config.go` reads from it; nothing secret in compose/.env for prod.

### 3.2 Platform hardening
- `internal/platform/httpserver/ratelimit.go` — token-bucket rate limit middleware (per-IP + per-account) on auth, request, wallet, messages.
- Admin plane: 2FA + IP allowlist (`internal/admin`).
- Network: Postgres/Redis off public interfaces (compose + prod); TLS everywhere.
- `internal/platform/idempotency/` — idempotency-key middleware + store (Redis) for all money mutations.

### 3.3 Wallet schema (migration `0011_wallet.up.sql`)
```
wallets(account_id PK→accounts, balance_paise BIGINT NOT NULL DEFAULT 0, updated_at)
wallet_ledger(id PK, account_id, kind TEXT  -- topup|escrow_hold|escrow_release|settle_in|settle_out|payout|adjust
  , amount_paise BIGINT, balance_after BIGINT, ref_type TEXT, ref_id TEXT
  , idempotency_key TEXT UNIQUE, created_at)   -- immutable, append-only
payment_intents(id PK, account_id, amount_paise, status TEXT -- created|paid|failed
  , razorpay_order_id, razorpay_payment_id, idempotency_key UNIQUE, created_at, updated_at)
listener_payouts(id PK, listener_id, amount_paise, status -- pending|processing|paid|failed
  , razorpay_payout_id, period, created_at, updated_at)
escrows(id PK, request_id/session_id, seeker_id, listener_id, amount_paise
  , state -- held|settled|released, created_at, updated_at)
```
All balance math in Postgres transactions with `SELECT ... FOR UPDATE`; never trust client.

---

## 4. Phase 1 — Payment / Wallet

### 4.1 Backend (`internal/wallet/`)
- `types.go` — Wallet, LedgerEntry, Escrow, OfferView fee config.
- `repo.go` — atomic ledger ops (`Credit`, `Debit`, `Hold`, `ReleaseHold`, `Settle`), `FOR UPDATE`, idempotent.
- `service.go` — `Topup`, `Balance`, `HoldForSession`, `SettleToListener`, `ReleaseToSeeker`, `ListenerEarnings`.
- `razorpay.go` — order creation, payout (RazorpayX/Route) client.
- `webhook.go` — `POST /v1/payments/webhook` with **signature verification** → mark `payment_intents` paid → credit wallet (idempotent).
- `handler.go` — endpoints:
  - `POST /v1/wallet/topup` → returns Razorpay order (amount = fee + 2% gateway, seeker-borne).
  - `GET /v1/wallet` → balance + recent ledger.
  - `GET /v1/wallet/earnings` (listener) → earnings + payout status.
  - `POST /v1/wallet/dev-topup` (**dev only**, behind env flag) → credit without real payment (for e2e).

### 4.2 Session integration (modify `internal/session/`)
- `service.go Request()` — before dispatch: `wallet.HoldForSession(seeker, fee)`; if insufficient → `ErrInsufficientBalance` (mobile routes to top-up). **Crisis bypass** skips the hold.
- Settlement engine (new `internal/session/settlement.go` or in service):
  - On **resolve** (`POST /v1/sessions/{id}/resolve`) → `SettleToListener`.
  - On **30-min cap** (sweeper) → auto-settle.
  - On **seeker-ended-after-≥min_bill** → settle.
  - On **listener ghost/early-drop** → `ReleaseToSeeker`.
- 30-min call cap + "extend ₹50" (`POST /v1/sessions/{id}/extend`).

### 4.3 Config knobs (§13): `SESSION_FEE_PAISE=5000`, `PLATFORM_CUT_BPS=0`, `CALL_CAP_SEC=1800`, `MIN_BILL_SEC=300`, `GATEWAY_FEE_BPS=200`.

### 4.4 Mobile
- `src/app/(app)/wallet.tsx` — balance + ledger + top-up.
- `src/components/TopupSheet.tsx` — Razorpay checkout (react-native razorpay) / UPI.
- `src/lib/api.ts` — `wallet`, `topup`, `earnings`, `resolveSession`, `extendSession`, `devTopup`.
- Home/intake: show "₹50 / 30-min call"; balance gate → top-up sheet if low (crisis bypass).
- Session: **"Mark resolved"** button; 30-min timer + "extend" prompt.

### 4.5 Async / security / tests
- Async: webhook confirms top-up; **payouts batched** (worker, §10). Settlement ledger write is fast/sync; bank payout async.
- Security: webhook signature, idempotency keys, atomic ledger, no negative balance, reconciliation job, audit ledger (§11).
- Tests: top-up (dev-topup) → balance; escrow on request; settle on resolve/30min/≥min; release on ghost; insufficient → top-up gate. (§12.)

---

## 5. Phase 2 — Reliability (engagement + re-match + presence)

### 5.1 Presence / heartbeat
- `internal/session/presence.go` — listener heartbeat (`POST /v1/listener/heartbeat` every ~15s while online) + Centrifugo presence; `last_seen` in Redis; auto-offline if stale.

### 5.2 Engagement window
- Extend the **sweeper** (already built): when a session is created (accepted) but no engagement (listener first message / call connect) within `ENGAGEMENT_WINDOW_SEC` → mark `stalled` → publish `listener_unresponsive` to seeker.
- Ghost → `internal/session/reliability.go`: drop listener reliability score (feeds scorer's acceptance-likelihood), auto-offline, repeat → suspend (`accounts.status=suspended`).

### 5.3 Re-match
- `POST /v1/sessions/{id}/leave` (seeker) → release escrow to wallet, re-enter matching. (Distinct from `end`/`resolve`.)

### 5.4 Mobile
- Session screen: on `listener_unresponsive` → prompt **"Find someone else"** (→ re-match) / **"Schedule"** (→ Phase 5).
- `src/components/UnresponsivePrompt.tsx`.

### 5.5 Tests: listener bot accepts then ghosts → seeker re-matches → ₹ preserved; ghost penalty applied (assert reliability/score). (§12.)

---

## 6. Phase 3 — Waitlist

### 6.1 Schema (migration `0014_waitlist.up.sql`)
- `accounts.status` enum add `waitlisted`, `suspended`.
- `waitlist(account_id PK, joined_at, position, source -- organic|referral, admitted_at NULL)`.
- `admission_settings(singleton: max_active_seekers, target_ratio, batch_size, auto_admit BOOL)`.

### 6.2 Service (`internal/waitlist/`)
- `service.go` — `Join`, `Position`, `Admit(n)`, `AutoAdmitTick` (maintain seeker:listener ratio + capacity).
- `handler.go` — `GET /v1/waitlist/status`; admin `POST /v1/admin/waitlist/admit`.
- Admission **worker** (§10) runs `AutoAdmitTick`.
- **Listener-skip:** the *seek* action checks waitlist; listening never does (dual-mode). New accounts → `waitlisted`; becoming/acting as listener is always allowed.

### 6.3 Mobile
- `src/app/(app)/waitlist.tsx` — position, "you're #N", become-a-listener CTA (skip + contribute supply), referral jump.
- AppLayout redirect: waitlisted + seeking → waitlist screen (mirrors onboarding/verification redirects).
- Push on admit (`devices`/`push`).

### 6.4 Tests: new seeker → waitlist screen → admit → home; listener path skips entirely. (§12.)

---

## 7. Phase 4 — STT + Moderation (private, semantic, real-time)

### 7.1 STT pipeline
- **LiveKit Agent** (`services/agent/`, Python, `livekit-agents`) joins each call room → subscribes audio → ~5–10s chunks → **faster-whisper (small, int8, CPU)** → transcript chunks → moderation + encrypted store.
- Chat already text → straight into moderation.

### 7.2 Moderation engine (layered, self-hosted)
- `services/analysis/` (extend existing) hosts:
  1. **PII** — Microsoft **Presidio** + India recognizers (Indian mobile, Aadhaar, UPI VPA, PAN, address). Fast, CPU.
  2. **Abuse** — small classifier (Detoxify/toxic-bert) or OpenAI *free* Moderation as optional signal.
  3. **Nuance/off-purpose** — small **multilingual** instruct LLM via **Ollama/llama.cpp** (GGUF Q4): **Qwen2.5-1.5B** (Hindi/Hinglish) + optional **Llama Guard 3 1B** (English cross-check). Constrained JSON: `{pii,bullying,off_purpose,unsafe,severity,reason}`. **Benchmark on real Hinglish first.**
- Go side: `internal/safety/local_scanner.go` implements existing `Scanner` interface → calls analysis service. Keeps OpenAI scanner as optional fallback.

### 7.3 Two-tier (latency)
- **Sync fast filter** (<100 ms) in `SendMessage` / chunk intake: Presidio PII redact (never deliver a phone number) + obvious-abuse block.
- **Async deep** (Qwen, 0.5–2s) via worker → flag → `TerminateForSafety` + flagged transcript (encrypted, existing `chatlog`/`transcript` + `CONVERSATION_ENCRYPTION_KEY`).

### 7.4 Infra (docker-compose)
- `ollama` service (or in analysis), Presidio deps in analysis, `agent` service, model volume. Config: `MODERATION_LLM=qwen2.5:1.5b`, `STT_ENGINE=faster-whisper`.

### 7.5 Governance (§11): encrypt at rest+transit, safety/admin-only access, **retention + auto-purge job**, consent in terms.

### 7.6 Tests: `POST /v1/dev/inject-transcript` (dev) → rule-breaking text → session auto-terminates + flagged; assert **PII redacted synchronously** in chat while **semantic flag fires async**. (§12.)

---

## 8. Phase 5 — Scheduling (fallback)

- Schema `0015_scheduling.up.sql`: `scheduled_sessions(id, seeker_id, listener_id, scheduled_at, mode, status -- proposed|accepted|cancelled|fulfilled|no_show)`.
- `internal/session/schedule.go` — `Propose`, `Accept`, `Cancel`; scheduler worker fires reminder + creates session/offer at time.
- Endpoints: `POST /v1/sessions/{id}/schedule/propose`, `/accept`, `/cancel`.
- Push reminders (`push`); escrow stays in wallet until fulfilled; no-show → release + re-match.
- Mobile: in-session "propose a time" → seeker accept; reminder push → join. `src/components/ScheduleSheet.tsx`.
- Tests: propose → accept → (fast clock) reminder → connect; no-show path. (§12.)

---

## 9. Phase 6 — Outcome instrumentation (the moat)

- Extend `session_feedback` + new `outcomes(session_id, helped BOOL, would_reconnect BOOL, match_quality, resolved BOOL, duration_sec, ...)`.
- `internal/session/match.go` — feed accept-rate, reliability, affinity, outcomes into scorer; later learn weights (logistic regression offline → config weights). Metrics dashboard (Grafana, exists).
- This is what compounds and can't be copied — prioritize capturing it from day one.

---

## 10. Async & latency architecture (cross-cutting)

### 10.1 Worker/queue
- `internal/platform/jobs/` — Redis Streams + Go worker pool (or Asynq). Generalizes the existing sweeper.
- **Jobs:** moderation-escalation, listener payouts (batched), transcript processing, rating recompute, ghost-penalty, analytics/outcomes, waitlist auto-admit, schedule reminders, reconciliation, retention-purge.

### 10.2 Sync vs async (contract)
| Action | Sync | Async |
|---|---|---|
| Request session | rank+reserve+offer, hold escrow | notify, sweeper, outcome log |
| Send message | fast PII-redact + obvious-block (<100ms) → deliver | deep semantic LLM → flag/terminate |
| Call | mint token | STT+moderation worker (parallel; zero call latency), telemetry |
| Payment | escrow hold, balance | gateway webhook, payouts (batched), reconcile |
| Feedback | record | recompute, reliability, outcomes |

### 10.3 Budgets (asserted in tests): send→deliver <150ms; request→resp <300ms; go-online/top-up-init <300ms.

---

## 11. Security ("hacker-proof") — checklist
- [ ] Rotate all secrets → secret manager (🔴 first).
- [ ] Wallet: atomic row-locked ledger, idempotency keys, **webhook signature**, server-set prices, no negative balance, reconciliation, immutable audit.
- [ ] Transcripts: encrypt at rest+transit, safety/admin-only, short retention + auto-purge, consent.
- [ ] AuthZ: per-endpoint + membership (have), no IDOR (have), OTP limits (have), rate limits (new), admin 2FA + IP allowlist.
- [ ] Anonymity: payment identity at gateway only; relay-only media (prod); transcripts never user-visible.
- [ ] Infra: DB/Redis private, TLS, dependency/vuln scanning, encrypted backups.
- [ ] Abuse: velocity limits, chargeback handling, ₹50 + waitlist economic filters.
- [ ] **`/security-review` + external pen test before launch.**

---

## 12. Test framework (UI-driven e2e + stubs)

### 12.1 Dev rig (new)
- **Money:** `POST /v1/wallet/dev-topup` (env-gated) — credit without real payment; Razorpay test mode for the real path.
- **Time:** config-shrunk timers (`CALL_CAP_SEC`, `ENGAGEMENT_WINDOW_SEC`, schedule) via env so 30-min→30s in tests.
- **Moderation:** `POST /v1/dev/inject-transcript` — feed text without audio.
- **Two-party:** existing headless bots (`listener_bot.mjs`, `seeker_bot.mjs`) + LiveKit `rtc-node`.

### 12.2 Maestro flow matrix (`apps/mobile/maestro/`)
| Feature | Flow |
|---|---|
| Wallet | top-up → balance → request gated |
| Escrow/settle | pay → call → resolve → listener +₹50; 30-min auto; ghost → ₹ back |
| Reliability | accept-then-ghost → "find someone else" → re-match |
| Waitlist | new seeker → waitlist → admit → home; listener skips |
| Scheduling | propose → accept → (fast clock) reminder → connect |
| Moderation | inject rule-breaking → terminate+flag; PII redacted sync |
| Calls | two-party "On call" (have) |
| Both roles | listener_flow / scenario_flow (have) |
| Latency | assert hot-path response times |

### 12.3 Non-UI tests
- Go unit/integration: ledger atomicity/idempotency, webhook-sig, no-IDOR, negative-balance, scorer (have), settlement triggers, waitlist ratio.
- Security review + pen test.

### 12.4 Runner
- Extend `run_all.sh` → full regression: both roles × {chat, call, chat→call} × {pay, ghost/re-match, schedule, waitlist, moderation}. Visual screenshots per signature moment.

---

## 13. Config knobs (all)
`SESSION_FEE_PAISE`, `PLATFORM_CUT_BPS` (0 launch), `GATEWAY_FEE_BPS` (~200), `CALL_CAP_SEC` (1800), `MIN_BILL_SEC` (300), `ENGAGEMENT_WINDOW_SEC` (60), `OFFER_TTL_SEC` (30, have), `REQUEST_TTL_SEC` (have), `MODERATION_LLM` (qwen2.5:1.5b), `STT_ENGINE` (faster-whisper), `WAITLIST_AUTO_ADMIT`, `WAITLIST_TARGET_RATIO`, `RAZORPAY_*`, `DEV_ENDPOINTS_ENABLED`, `AI_ENABLED`, `AI_MODEL` (gpt-4o-mini-realtime), `AI_RATE_PAISE_PER_MIN`, `OPENAI_REALTIME_KEY`, `DEFAULT_LOCALE`, `SUPPORTED_LOCALES=en,hi`, `AUDIT_LOG_ENABLED`, `OTEL_EXPORTER_*`.

---

## 14. File inventory (new ⊕ / modified ✎)

**Backend (Go)**
- ⊕ `internal/wallet/{types,repo,service,razorpay,webhook,handler}.go`
- ⊕ `internal/aicompanion/{service,handler}.go`
- ⊕ `internal/audit/{log,repo}.go`; ✎ `internal/safety` (report flow), `internal/admin` (reports queue, transcript view, user actions)
- ⊕ `cmd/migrate/` (migration runner) — replaces manual psql
- ⊕ `internal/waitlist/{service,repo,handler}.go`
- ⊕ `internal/session/{settlement,reliability,presence,schedule}.go`
- ⊕ `internal/safety/local_scanner.go`
- ⊕ `internal/platform/jobs/{queue,worker}.go`, `internal/platform/httpserver/ratelimit.go`, `internal/platform/idempotency/`
- ✎ `internal/session/{service,request,match,handler}.go` (escrow, engagement, re-match, ghost, scorer)
- ✎ `internal/calls/service.go` (30-min cap), `internal/safety/*` (wire local scanner), `cmd/server/main.go` (wire wallet/waitlist/jobs/agent), `cmd/seed`
- ⊕ migrations `0011_wallet`, `0012_reliability`, `0013_outcomes`, `0014_waitlist`, `0015_scheduling`

**Python**
- ⊕ `services/agent/` (LiveKit Agent — faster-whisper STT **and** OpenAI Realtime AI companion)
- ✎ `services/analysis/` (Presidio + classifier + Ollama/Qwen, STT)

**Web admin**
- ⊕ `apps/admin/` (React dashboard: reports queue, transcript viewer w/ audit, user actions, metrics)

**i18n**
- ⊕ `apps/mobile/src/i18n/{en,hi}.json` + `react-i18next`/`expo-localization` wiring

**Mobile (RN)**
- ✎ `src/theme/` (tokens, motion), `src/components/*` (refresh + new animated)
- ⊕ `src/app/(app)/{wallet,waitlist}.tsx`, `src/components/{TopupSheet,UnresponsivePrompt,ScheduleSheet,BreathingOrb,AudioWaveform,SwipeCard,Skeleton}.tsx`
- ✎ `src/app/(app)/{home,session/[id],searching,browse,profile/[id]}.tsx`, `src/app/(onboard)/wizard.tsx`, `src/lib/{api,types}.ts`

**Infra**
- ✎ `docker-compose.yml` (ollama, agent, worker; presidio in analysis), secret manager wiring; `infra/` configs.

**Tests**
- ⊕ maestro flows: `wallet_flow`, `settlement_flow`, `waitlist_flow`, `schedule_flow`, `moderation_flow`, `reliability_flow`; ✎ `run_all.sh`, bots, harness (dev-topup, fast clocks, inject-transcript).

---

## 15. Suggested milestones
1. **M1:** Design system + Phase 0 (secrets, ledger schema, rate limits). 
2. **M2:** Phase 1 wallet + settlement + dev-topup e2e.
3. **M3:** Phase 2 reliability + re-match e2e.
4. **M4:** Phase 3 waitlist e2e.
5. **M5:** Phase 4 STT + moderation (Qwen benchmark first) + inject-transcript e2e + async worker layer.
6. **M6:** Phase 5 scheduling; Phase 6 outcome instrumentation; full regression + security review + pen test.
7. **M7:** Phase 7 AI companion; Reports + Admin console (§16–17).
8. **M8:** Data/observability hardening, i18n (en/hi), engineering/delivery maturity, DPDP compliance (§18–20).

---

## 16. Phase 7 — AI Companion (speech-to-speech fallback)

**CEO lens:** this is the answer to "what if no human is free?" (our 3–4h SLA fallback) *and* our first **margin** line — human sessions pass 100% through, but the AI carries a markup. Better UX for the distressed user **and** it funds the platform.

- **When offered:** the no-match / "find someone else" / waitlist / unresponsive paths, plus an always-available "Talk to our AI companion now." **Never for crisis** — crisis routes to helplines; the AI is explicitly *not* a crisis/clinical service and says so.
- **Architecture:** reuse LiveKit. A **LiveKit Agent** (`services/agent/`) joins the room as the AI participant, wired to **OpenAI Realtime (speech-to-speech)** (`livekit-agents` has native support). The seeker "calls" the AI on the same call infra/UI. Default **gpt-4o-mini-realtime** (cost/latency balance, en+hi); gpt-4o-realtime for premium. Cheaper **cascaded** path (faster-whisper → text LLM → TTS) noted as a cost lever.
- **Safety/disclosure:** persistent "You're talking to an AI companion, not a human" banner; supportive, non-clinical system prompt; crisis detection → hand off to helplines; full moderation + transcript (Realtime gives us text directly).
- **Billing (metered, user pays):** per-minute from wallet. Est. gpt-4o-mini-realtime ≈ ₹6–10/min → price ≈ ₹15–20/min (or "talk N min" packs); margin funds platform. Live meter; low balance → top-up or graceful wind-down. Config `AI_MODEL`, `AI_RATE_PAISE_PER_MIN`, `AI_ENABLED`.
- **Backend:** `internal/aicompanion/{service,handler}.go` — start/stop AI session, metered idempotent wallet debit per minute, session record (mode `ai`). Migration `0016_ai_mode`: extend `session_mode` enum with `ai`.
- **Mobile:** AI styling on the session screen (or `src/app/(app)/ai-session.tsx`) — calm AI persona/avatar, disclosure banner, **live cost meter**, breathing-orb/waveform, "switch to a human when one's free" CTA. Offered as a card in the no-match fallback.
- **Tests:** no-match → AI offered → connects (Agent) → meter debits wallet → end settles; crisis text → routes to crisis, **not** AI. (Mock OpenAI Realtime in dev.)

---

## 17. Reports & Admin Moderation

**Reporting (both roles):** in-session "⋮ → Report" + post-session. Reason chips (harassment, inappropriate/sexual, made me uncomfortable, spam/ads, asked for money/contact, safety concern, other) + details + optional **Block**. Tables exist (`reports`, `blocks`).
- Backend: `POST /v1/reports`, `POST /v1/blocks`; link report → session → transcript (`internal/safety`).
- Mobile: `src/components/ReportSheet.tsx` from session header + post-session; "Thanks — our team will review."

**Admin moderation console (web)** — the trust bottleneck at scale. `apps/admin/` (React) on the existing admin plane (`internal/admin`, `ADMIN_JWT_KEY`, 2FA + IP allowlist):
- **Reports queue** — triage by severity/recency; open/reviewing/resolved.
- **Conversation viewer** — decrypted transcript (chat + call STT) for the reported session, with inline safety-scanner flags, **full audit logging** (who viewed what/when) + least-privilege access.
- **Actions** — warn / suspend / ban / reverse-adjust wallet / resolve / notes.
- **User view** — history, ratings, prior reports, reliability score.
- Endpoints (admin-auth + audited): `GET /v1/admin/reports`, `GET /v1/admin/sessions/{id}/transcript`, `POST /v1/admin/users/{id}/action`.
- Governance: transcript access is the most sensitive action — audited, retention-bound, DPDP-compliant (§18/§11).

---

## 18. Data, Logs & Observability ("proper DB and logs")

**DB discipline:**
- **Migration runner** (currently applied by hand): adopt `golang-migrate`/`goose` — versioned up/down, run on deploy, `schema_migrations` tracking. Fixes the manual-psql gap.
- Index review; sessions partitioning (have); pooling (have); **PITR backups + tested restores**; read replica when needed; retention jobs (transcripts/logs); strict FK + `ON DELETE` discipline (we hit a missing-CASCADE bug before).

**Logging & audit:**
- Structured logs (slog, have) + **request/correlation IDs**; centralized aggregation (Loki/ELK/cloud).
- **Immutable `audit_log`** (table + stream) for money moves, admin actions, transcript access, account-status changes, auth events. Tamper-evident.

**Observability:**
- Metrics (Prometheus/Grafana, have) + **business/SLO metrics** (match rate, time-to-connect, ghost rate, settle success, AI minutes, moderation flags).
- **Tracing** (OpenTelemetry) request → match → call → settle.
- **Alerting** (match-rate drop, payment failures, moderation backlog, error spikes, SLA breach) → on-call. **SLOs:** time-to-connect, hot-path latency, payment success, uptime.

---

## 19. Internationalization (English + Hindi first)

- **App i18n:** `react-i18next` + `expo-localization`; catalogs `en`, `hi`; switch in Preferences; default by device locale; all copy externalized.
- **Models for en+hi(+Hinglish):** STT (faster-whisper multilingual), moderation (Qwen2.5 multilingual), AI companion (OpenAI Realtime en/hi). Validate Hinglish on real samples.
- **Localized safety content:** crisis resources + **India helplines** in both languages.

---

## 20. Engineering excellence & delivery (how a senior ships this)

- **Testing pyramid:** unit (scorer, ledger, settlement, moderation parsing) + integration (DB/Redis/gateway) + e2e (Maestro, both roles, have) + **load tests (k6)** on match/call/payment; coverage gates in CI.
- **CI/CD:** GitHub Actions — lint (golangci-lint, eslint/tsc), test, build, **vuln scan** (govulncheck, npm audit, Trivy), migration check; **staging** env; canary/blue-green prod; auto-rollback.
- **Feature flags** (config/Unleash) — ship dark, ramp payments/AI/moderation gradually, kill-switch.
- **Resilience:** every external dep (LiveKit, Razorpay, OpenAI, STT) gets timeouts + retries-with-backoff + circuit breakers + a safe fallback (moderation outage → fail-safe + log; payment outage → queue).
- **Idempotency** everywhere money/jobs touch; **secrets/IaC** (secret manager + Terraform); runbooks + on-call + incident process + error budgets.
- **Compliance:** India **DPDP Act** (consent, data rights, retention), PCI offloaded to Razorpay, mental-health duty-of-care + clear "not a medical service" disclaimers.
- **Code quality:** reviews, match existing conventions, ADRs for big calls, keep this doc current.
