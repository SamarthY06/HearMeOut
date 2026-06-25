# M7 - Safety & Trust

## Objective
Add the safety features required for a mental-health product: crisis handling, reporting/blocking, moderation hooks, and clear disclaimers/policies.

## Why it matters
This category carries real duty-of-care and liability. Safety is not optional and affects app-store approval.

## Dependencies
- M3 (chat + moderation hook), M6 (UI surfaces).

## Scope
In: crisis detection + helpline surfacing, reporting/blocking, moderation rules, disclaimers, ToS/privacy linkage, off-platform discouragement.
Out: AI moderation (Phase 2; rules-based at MVP), full admin console (M8/Phase 2).

## Task breakdown
1. Crisis keyword detection on chat (server-side hook from M3) -> surface India helplines (Tele-MANAS 14416, KIRAN 1800-599-0019) + a clear "peer support, not therapy / not for emergencies" message.
2. Reporting: report a session/user with reason + details; store in `reports`; surface to an admin/moderation queue.
3. Blocking: a Seeker/Listener can block; blocked pairs are excluded from future matching.
4. Content moderation hook: rules-based filters at MVP; structured to plug in Perspective API / ML later.
5. Disclaimers + consent: onboarding consent, persistent non-therapy disclaimer, links to ToS + Privacy Policy.
6. Off-platform-contact discouragement messaging.

## Technical design notes
- See architecture/security-and-anonymity.md (safety section).
- Crisis detection should err toward surfacing help; keep the wordlist maintainable and reviewable.
- Reports may trigger optional encrypted retention of the relevant session for review (otherwise messages stay ephemeral).

## Deliverables
- Working safety flows + tested crisis path.
- ToS + Privacy Policy linked in-app.

## Exit criteria
- Crisis path is demonstrable (keyword -> helpline surface + disclaimer).
- Reporting and blocking work end-to-end.
- Disclaimers/consent present; policies accessible.

## Risks
- False positives/negatives in crisis detection - tune carefully; this is sensitive.
- Legal review of disclaimers/policies needed before launch (ties into M10).
