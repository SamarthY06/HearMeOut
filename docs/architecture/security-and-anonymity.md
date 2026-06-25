# Security & Anonymity

Anonymity is the core product promise. These guarantees are enforced in code and infrastructure, not just policy.

## Anonymity guarantees
- No PII to clients, ever: the other party is only ever `{uuid, alias, topics, rating}`. Real name/photo do not exist in the system; phone is stored only as an HMAC hash.
- Network-level anonymity: forced media relay (coturn relay-only / LiveKit) means peers never exchange IP addresses - prevents deanonymization via IP. Origin servers sit behind Cloudflare so their IPs are hidden too.
- Structural prevention of off-platform contact: because no numbers are exchanged and media is relayed, the platform does not enable users to bypass it.

## Identity & tokens
- Phone OTP only for login; number is HMAC-hashed at rest, never returned to clients.
- JWT: short-lived access token (~15 min) + rotating refresh token; signing keys rotated; tokens carry only the opaque UUID as subject.
- Channel-scoped tokens for Centrifugo and per-room tokens for LiveKit (UUID subject only, time-limited).
- Ephemeral TURN credentials: time-limited HMAC credentials minted per session to prevent relay abuse.

## Abuse & rate limiting
- OTP: per-phone + per-IP rate limits, exponential backoff, hashed OTP with TTL, max attempts (anti brute-force, anti SMS-bombing/cost abuse).
- API: edge rate limits + quotas; circuit breakers on external providers.
- Reporting + blocking; structural discouragement of off-platform contact.

## Transport & data protection
- TLS everywhere; SRTP/DTLS for media.
- Data at rest encrypted (Postgres + R2).
- Messages ephemeral (Redis TTL); no long-term content storage unless a session is reported (then encrypted, access-controlled).
- Verification documents stored in access-controlled R2 keys, never exposed to clients.

## Safety (mental-health duty of care)
- Real-time AI safety: calls and chats are transcribed (STT) and analyzed by our own AI for crisis/self-harm/abuse signals -> surface India helplines (Tele-MANAS 14416, KIRAN 1800-599-0019) + alert a human-reviewed safety queue. See architecture/ai-call-analysis.md.
- Listener verification gate: only `verification_status = 'verified'` Listeners are matchable.
- Content moderation hook on chat (rules + AI classifier).

## AI processing & encryption model (important)
- Because we run STT + AI analysis, the system is NOT end-to-end encrypted. Instead: encrypted in transit (TLS 1.3 / DTLS-SRTP) and at rest (AES-256), processed only inside our own infra on anonymized data (opaque UUIDs only - no name/number/IP enters the pipeline).
- No human reads transcripts unless a user reports a session or a high-risk flag requires review (report-to-reveal + flagged-review only).
- Retention-limited: raw audio deleted right after transcription; transcripts/results auto-deleted after a configured window (DPDP minimization).
- Explicit consent is required before analysis (see design/privacy-and-encryption-ux.md); microcopy must never claim E2EE.

## Compliance (India)
- DPDP Act (Digital Personal Data Protection) - minimize data, consent, retention limits.
- TRAI DLT registration for OTP SMS.
- Clear ToS + Privacy Policy; explicit non-therapy positioning to manage liability.
