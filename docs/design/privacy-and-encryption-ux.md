# Privacy, Encryption & Anonymity UX

Privacy is the product. This doc covers how chats are encrypted, how anonymity is shown to users, and the one real trade-off to decide.

## What the user is promised (and sees)
- "No name, no number, ever." Phone is used only to sign in (stored hashed), never shown.
- A friendly alias + generated avatar instead of any real identity.
- "Encrypted" lock glyph in chat/call headers, with a one-line plain explanation on first use.
- "Messages disappear when you leave" - chats are ephemeral by design.
- Quick Exit on every screen.

## Encryption model (decided)
Product requirement: calls (and chats) are transcribed and analyzed by our own AI for safety and quality. That rules out true end-to-end encryption (E2EE would mean even we cannot read the content, which would block transcription). So the model is "encrypted against outsiders, processed by our own AI, never tied to a real identity."

What this means concretely:
- Encrypted in transit: TLS 1.3 for chat (WSS) and DTLS/SRTP for audio. Outsiders/eavesdroppers/network attackers cannot read or hack the content.
- Encrypted at rest: chat messages (ephemeral, short Redis TTL) and any audio/transcripts are encrypted at rest (AES-256); R2/Postgres encryption + app-layer encryption for transcripts.
- Anonymous by construction: forced TURN relay (no IP exchange), UUID/alias only - the AI never sees a real name or number.
- Processed by our AI, not by humans: audio -> speech-to-text -> AI analysis happens inside our own infrastructure (self-hosted) on anonymized data. No human reads a transcript unless a user reports a session (report-to-reveal) or a high-risk safety flag requires human review.
- Retention-limited: transcripts/audio are auto-deleted after a short window (e.g. 30 days, configurable) per DPDP minimization; raw audio deleted right after transcription by default.

Why not E2EE: it is incompatible with server-side STT/AI. We instead protect users with strong transport/at-rest encryption, strict anonymization, self-hosted processing (data never leaves our infra), human-access only on report/flag, and clear consent.

See architecture/ai-call-analysis.md for the STT + AI pipeline. Audio calls remain anonymous by construction (forced relay, no IP/number exchange).

## Consent & transparency (required, because we analyze content)
Because we process call/chat content with AI, consent and honesty are mandatory (and a DPDP requirement):
- First-run + before the first call: a clear, plain-language consent: "To keep you safe and improve support, our AI listens to and analyzes conversations. It's anonymous - never linked to your name or number - encrypted, and auto-deleted. No human reads it unless you report a problem."
- Persistent, subtle indicator during chat/call: a small "AI safety on" glyph next to the encryption lock, tappable for the full explanation.
- Settings: explain what is analyzed, retention period, and how to delete data / account.
- Microcopy must NOT claim "end-to-end encrypted" or "no one can ever read this" - that would be false given AI processing. Use: "Encrypted & anonymous. Analyzed by our safety AI, never by people."

## Anonymity surfaces (how it's made visible and trustworthy)
- First-run: a 1-line, plain-language privacy promise (not a wall of legalese), with "Learn how" expanding to a short, human explanation.
- In chat/call: persistent lock glyph; tapping it shows exactly what's protected.
- Never request or display: real name, contacts, location (beyond coarse city for matching), photos.
- Generated avatar/alias make anonymity feel personal, not cold.
- "Forget" controls: a Seeker can remove any saved connection; account deletion wipes hashed identity + ephemeral data.

## The "connection map" - private by design
- The map/list of who a Seeker has talked to is stored against opaque listener IDs and is visible only to that Seeker.
- It exists to power "reconnect with the same person" (affinity) and "switch to someone new" (exclude) - see screens-and-flows.
- It never reveals anything real about the Listener; Listeners are likewise never shown the Seeker's real identity.
- Backend: derived from `sessions` (seeker_id, listener_id) + a per-seeker saved-connections set; reconnect uses `RequestSession{ preferred_listener_id }`.

## Compliance touchpoints (India)
- DPDP Act: data minimization (we collect almost nothing), explicit consent at onboarding, retention limits (ephemeral messages, partition purge), and a clear privacy policy.
- Transparent disclosure of any automated safety processing (especially under Option A).
