# M6 - Mobile App

> **Status:** Foundation delivered (Android-first) in `apps/mobile` - Expo SDK 56 + Expo Router. Done: OTP auth + role select, secure token storage + transparent refresh, preference matching ("find someone now"), chat (history + live Centrifugo), relay-only LiveKit calls, "Your People" reconnect, Quick Exit, FCM token registration. Backend prep also done (preference matching, `session.matched` notify, `GET /v1/sessions/{id}`, FCM + MSG91 senders). Typecheck + jest + expo-doctor green. **Remaining (needs a physical device + Firebase project):** native incoming-call UI (CallKeep/ConnectionService) for killed/locked wake under Doze, `getStats` telemetry pipeline, EAS build + on-device QA across carriers.

## Objective
Ship the actual app, wiring M1-M5 into complete Seeker and Listener journeys on iOS and Android.

## Why it matters
This is where everything becomes a usable product. Until now backends were testable only via harnesses; M6 delivers the real user experience.

## Dependencies
- M1-M5 (auth, domain, chat, matching, calling).

## Scope
In: Expo app, auth/role screens, Seeker + Listener flows, chat + call UI, push registration, Quick Exit, anonymity UX.
Out: monetization, scheduling (Phase 2).

## Task breakdown
1. Scaffold the Expo app from the official LiveKit RN sample; set up Expo Router structure and a dev client; env-driven config (dev/staging/prod).
2. Auth: OTP screens, role selection, secure token storage, refresh handling.
3. Seeker flow: home, online Listener list (filters by topic/language), request chat or call, in-session UI, post-session rate + report, "same Listener again" / "switch".
4. Listener flow: online/offline toggle, incoming request/ring rendered via CallKit/ConnectionService, in-session UI.
5. Chat UI: Centrifugo client wired to M3 contract.
6. Call UI: LiveKit client wired to M5 (mute, end, reconnect states).
7. Quick Exit button; anonymity UX (alias-only, no identifying fields anywhere).
8. State management (Zustand), generated API client, push-notification registration.

## Technical design notes
- See architecture/repo-structure.md (apps/mobile layout).
- Feature-based structure: `features/{auth,presence,chat,call,matching}`.
- Handle all the resilience states from M5 in the UI (reconnecting, ringing, dropped, fallback).

## Deliverables
- Installable app via EAS preview builds (iOS + Android) performing the full journey.

## Exit criteria
- A full anonymous chat + call journey works on real iOS and Android devices: login -> find Listener -> request -> chat/call -> end -> rate/report.
- Quick Exit works; no identifying data is ever shown.

## Risks
- Native modules (CallKit/ConnectionService, WebRTC) require dev/EAS builds, not Expo Go - plan for that.
- Device/OS fragmentation - test on a range of real Android devices.
