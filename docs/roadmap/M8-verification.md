# M8 - Listener Verification

## Objective
Ensure only verified Listeners are matchable, with an onboarding + review pipeline. Manual review at MVP, structured to plug in automated ID verification later.

## Why it matters
Trust is the differentiator. Unverified Listeners would undermine the entire safety/anonymity promise and the brand.

## Dependencies
- M2 (verifications table, listener model), M4 (matching gate), M6 (Listener app for uploads).

## Scope
In: verification workflow, document upload, manual admin review, matching gate, onboarding acknowledgement.
Out: automated Aadhaar/ID API integration (Phase 2), full admin console (Phase 2).

## Task breakdown
1. Verification workflow: a Listener applies and uploads ID; status moves pending -> verified/rejected.
2. Document storage: upload to access-controlled R2 keys (never exposed to clients); reference stored in `verifications`.
3. Manual admin review: a minimal internal admin tool/web to view applications and approve/reject with a reviewer id + timestamp.
4. Matching gate: only `verification_status = 'verified'` Listeners appear in candidate sets (enforced in M4 filtering).
5. Listener onboarding: training/guidelines acknowledgement before going live.
6. Structure for future automated verification (Digio/Signzy/Cashfree/Karza) behind an interface.

## Technical design notes
- See architecture/security-and-anonymity.md (verification docs handling).
- Keep reviewer actions audited.
- Verification documents are the most sensitive PII in the system - strict access control, encryption, retention limits.

## Deliverables
- Verification pipeline + minimal admin review flow.

## Exit criteria
- Only verified Listeners are matchable.
- The full apply -> review -> verified/rejected flow works end-to-end.
- Documents are stored securely and never exposed to clients.

## Risks
- Manual review does not scale - acceptable at pilot; plan automated ID checks for Phase 2.
- Handling sensitive ID docs raises compliance stakes - minimize retention.
