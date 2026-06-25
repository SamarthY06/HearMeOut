# AI Call & Chat Analysis Pipeline

Transcribe and analyze conversations with AI for safety (crisis/abuse), quality (Listener coaching), and product insight - on anonymized data, inside our own infra. This is the "analysis plane" (fourth plane, alongside control/signaling/media).

## Goals
- Real-time safety: detect crisis/self-harm/abuse signals during a live conversation and act (surface helplines, alert a safety queue).
- Post-session quality: score sessions, give Listeners feedback, flag policy issues.
- Privacy: anonymized, self-hosted, encrypted, retention-limited; no real identity ever attached.

## Where Python fits
This plane is Python (the right tool for ML/STT/LLM). The Go control plane stays as-is. Python workers consume jobs from a queue and call back into the control plane via gRPC.

## High-level flow
```mermaid
flowchart LR
    LK[LiveKit room audio] --> AG[LiveKit Agent - Python, hidden participant]
    AG -->|audio frames| STT[STT - faster-whisper]
    STT -->|partial transcript| RT[Realtime safety classifier]
    RT -->|high risk| SAFE[Safety action: helpline + alert queue]
    AG -->|on call end| Q[(NATS JetStream queue)]
    CHAT[Chat messages] --> Q
    Q --> AN[Analysis worker - LLM]
    AN --> RESULTS[(analysis results, anonymized)]
    AN -->|flags| SAFE
    RESULTS --> GO[Go control plane via gRPC]
```

## Components & stack
- LiveKit Agents (Python, `livekit-agents`): a hidden participant joins the room and subscribes to both audio tracks. This is the supported way to get real-time audio without breaking the SFU/relay model. Disclosed in consent.
- STT: self-hosted `faster-whisper` (Whisper large-v3) on a GPU worker. Handles Hindi, English, and Hinglish code-switching (critical for India). Managed alternatives if we defer GPU ops: Sarvam AI (Indian-language specialist) or Deepgram.
- Realtime classifier: a lightweight model/ruleset over streaming partial transcripts for immediate crisis/self-harm/abuse detection (low latency, high recall, errs toward surfacing help).
- Deep analysis: an LLM (self-hosted open model, e.g. Llama-3.x-Instruct on the GPU worker, or a privacy-reviewed API with anonymized text) produces: risk assessment, sentiment/mood arc, abuse/policy flags, a short anonymized summary, and Listener quality/coaching signals.
- Queue: NATS JetStream for post-session jobs + result fan-out (Redis Streams acceptable at MVP).
- Storage: transcripts encrypted at rest (AES-256) keyed to opaque sessionId only; raw audio deleted immediately after STT by default; results retained with TTL.

## Real-time path (during the call) - for safety
1. On call start, the control plane dispatches a LiveKit Agent into the room (room = sessionId).
2. Agent streams both participants' audio to faster-whisper (chunked, e.g. 2-5s windows) -> partial transcripts.
3. Streaming transcripts hit the realtime classifier. On a high-risk signal:
   - surface helpline UI to the Seeker (and optionally guidance to the Listener) via Centrifugo `user:<id>`,
   - raise a safety event to a human-reviewed queue,
   - never auto-terminate abruptly (handle gently).
4. Latency target for safety detection: a few seconds (acceptable; not on the audio path itself, so call latency is unaffected).

## Batch path (after the call) - for quality & insight
1. Agent finalizes the full transcript on call end, enqueues an analysis job (sessionId, transcript ref, mode, duration).
2. Analysis worker runs the LLM: quality score, sentiment arc, flags, anonymized summary, Listener coaching notes.
3. Results written (anonymized) and pushed to the Go control plane via gRPC -> update Listener rating signals, safety review queue, analytics.

## Chat analysis
- Chat messages (server has access under the decided encryption model) are enqueued for the same realtime classifier + batch LLM analysis. Same anonymization + retention rules.

## Privacy & anonymization (mandatory)
- Inputs are keyed to opaque UUIDs/sessionId only - no phone, name, or IP enters the pipeline.
- PII scrubbing pass on transcripts (strip any spoken phone numbers/names) before storage/LLM.
- Self-hosted models keep data inside our infra; if any managed API is used, only scrubbed/anonymized text is sent and a DPA is required.
- Retention: raw audio deleted post-STT; transcripts + results auto-deleted after the configured window; user account deletion purges everything.
- Consent gating: analysis only runs after the user has accepted the AI-processing consent (see design/privacy-and-encryption-ux.md). No consent -> no call (or chat-only with the same disclosure).

## Infrastructure & cost
- Needs a GPU worker (the one cost bump vs the rest of the stack). Options: a single GPU VM in ap-south-1 (or E2E Networks GPU), autoscaled; or start with a managed STT/LLM API to defer GPU ops, then bring in-house for cost/privacy at scale.
- Workers are stateless consumers; scale by queue depth.
- This plane is async/elastic - it must never add latency to the live call media path.

## Build phasing
- Phase 1 (with M5/M7): real-time crisis detection only (STT + classifier + helpline/alert). This is the safety-critical minimum.
- Phase 2: batch quality analysis, Listener coaching, sentiment, analytics dashboards.
- Phase 3: self-hosted LLM, multilingual tuning, abuse-pattern models.
