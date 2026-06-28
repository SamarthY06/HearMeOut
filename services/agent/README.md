# AI Companion agent

Speech-to-speech AI listener (the "no human is free" fallback). A LiveKit agent
joins the call room as the AI participant and talks to the seeker via **OpenAI
Realtime**. Billing (metered per-minute) is owned by the Go backend
(`internal/aicompanion`), not here.

## Run (on the VM — needs Realtime access)

```bash
cd services/agent
python -m venv .venv && source .venv/bin/activate
pip install -r requirements.txt
export LIVEKIT_URL=... LIVEKIT_API_KEY=... LIVEKIT_API_SECRET=...
export OPENAI_API_KEY=...                 # must have Realtime access
export AI_MODEL=gpt-4o-mini-realtime-preview
python companion.py start
```

The backend opens an `ai`-mode session (`POST /v1/ai/start`), the app "calls" the
AI on the same call UI, and the client meters with `POST /v1/ai/{id}/tick` once a
minute (idempotent; winds the call down when the wallet can't cover the next
minute). `POST /v1/ai/{id}/stop` ends it.

## Safety

- **Never offered for crisis** — the app routes crisis to helplines before the AI
  starts; `companion.py`'s prompt is the in-call backstop (it hands off to iCall /
  AASRA and stops counselling).
- Realtime emits text transcripts → same moderation + transcript pipeline as human
  calls.
- Persistent "You're talking to an AI, not a human" disclosure banner in the app.

## Status

Backend (lifecycle + metered billing) is implemented and unit-tested. The agent
audio path here needs the VM + OpenAI Realtime to validate end-to-end.
