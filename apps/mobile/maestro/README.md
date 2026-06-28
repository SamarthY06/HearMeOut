# UI end-to-end tests (Maestro)

On-device, real-tap UI tests driven by [Maestro]. The seeker is driven by
Maestro; listeners are headless bots (`listener_bot.mjs`). The harness
(`matching_test.sh`) boots the Android emulator, seeds + funds a seeker, starts
the bots, runs the flow, and captures screenshots.

> **Run these on the VM or any 8GB+ machine.** A 2-core/4GB laptop makes the
> emulator + self-hosted LLM flaky — that's an environment limit, not the app.

## Prereqs (once)

- Android SDK + an emulator AVD named `hmo_test` (or edit `matching_test.sh`)
- JDK 17, Node 20, the backend stack up (`docker compose up -d`)
- `curl -Ls "https://get.maestro.mobile.dev" | bash`

## Run a flow

```bash
cd apps/mobile/maestro
FLOW=<flow>.yaml bash matching_test.sh
```

Screenshots land in this folder; `===== E2E PASSED =====` on success.

## Flows

| Flow | What it proves | Setup |
|---|---|---|
| `scenario_flow.yaml` | Full journey: signup → onboarding → match → chat → call → feedback | default |
| `matching_flow.yaml` | Match → chat → call (pre-created seeker) | default |
| `moderation_terminate_flow.yaml` | Abuse → self-hosted LLM ends the session | `SAFETY_PROVIDER=local` + analysis up |
| `journey_safety_flow.yaml` | PII redaction + abuse termination in one boot | local safety |
| `report_flow.yaml` | In-session ⋮ → report + block → acknowledgement | default |
| `schedule_flow.yaml` | Match → end → "Your people" → propose a time | default |
| `ai_companion_flow.yaml` | No human free → AI offer → disclosure banner | `BOTS=""` + `AI_ENABLED=true` + agent |
| `i18n_flow.yaml` | Switch English → हिन्दी, home re-renders in Hindi | `BOTS=""` (no bot needed) |
| `edge_no_listener_flow.yaml` | Graceful "no one is free" | `BOTS=""` |
| `waitlist_flow.yaml` | Waitlist gate → admitted | `WAITLIST_GATE=1` |
| `payment_flow.yaml` | Wallet / top-up UI | `FUND_SEEKER=0` |

## Harness knobs (env)

- `FLOW` — which flow (default `matching_flow.yaml`)
- `BOTS` — `phone|gender|alias|behavior|rating|sessions` (e.g. `accept`, `decline`, `idle`, `presence_ghost`); `BOTS=""` for none
- `PRECREATE_SEEKER` (default 1) — `0` signs up via the wizard
- `FUND_SEEKER` (default 1) — `0` to test the paywall
- `WAITLIST_GATE` (default 0) — exercise the waitlist gate

## Recommended VM smoke suite (run in order)

```bash
FLOW=scenario_flow.yaml            bash matching_test.sh   # core journey
FLOW=report_flow.yaml              bash matching_test.sh   # safety: report+block
FLOW=schedule_flow.yaml            bash matching_test.sh   # talk later
BOTS="" FLOW=i18n_flow.yaml        bash matching_test.sh   # english<->hindi
SAFETY_PROVIDER=local FLOW=journey_safety_flow.yaml bash matching_test.sh  # moderation
BOTS="" AI_ENABLED=true FLOW=ai_companion_flow.yaml bash matching_test.sh  # AI fallback (needs agent)
```

[Maestro]: https://maestro.mobile.dev
