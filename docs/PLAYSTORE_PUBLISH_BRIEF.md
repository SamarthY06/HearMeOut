# HearMeOut — Google Play Publishing Playbook (for a Claude agent)

> **READ THIS FIRST.** You are a Claude agent tasked with publishing the **HearMeOut** Android app
> to the **Google Play Store**. This document is your full context and step-by-step plan. It is
> self-contained: you can execute it without prior conversation history.
>
> **Ground rules (non-negotiable):**
> - Follow the working protocol: **present a short plan and get the user's approval BEFORE each
>   coding phase.** Do not commit or push without explicit confirmation.
> - **No em dashes** in anything you write (user preference). Use commas/colons/periods.
> - **Secrets never go in git.** All IPs/IDs/keys are in `secrets/CREDENTIALS.md` (gitignored).
> - The app is **Expo / React Native**, ONE codebase for Android + iOS. You are shipping the
>   **Android** target here. iOS is a separate later effort (`docs/IOS_BUILD_BRIEF.md`).
> - Some steps are **HUMAN-ONLY** (paying, Google identity verification, clicking Publish in the
>   Play Console). Those are marked 👤. Everything else is yours to do 🤖. Guide the human clearly
>   through the 👤 steps.
>
> Last updated: 1 July 2026.

---

## 1. What HearMeOut is (context)
An **anonymous emotional-support app for India**. It connects **Seekers** (people who need to talk)
with verified, paid **Listeners**, over **anonymous chat and voice**, plus an optional **AI companion**
for 24/7 support. It is **peer support, explicitly NOT therapy or a crisis service** (crisis routing
to Tele-MANAS 14416 / 112 is built in). Business model: seeker pays ~₹50/30 min; a 25–30% platform
take-rate is planned; the AI companion (₹10/min) is margin-positive. See `docs/MASTER_PLAN.md`.

## 2. What already exists ✅ (do not rebuild)
- **Backend: LIVE** at `https://api.hearmeout.me` (health `/healthz`), realtime at
  `wss://api.hearmeout.me/connection/websocket`. Postgres + 21 migrations applied. On a DigitalOcean
  Bangalore droplet (`64.227.190.4`). Payments verified vs Razorpay **test** API.
- **Website: LIVE** at `https://hearmeout.me` with `/privacy` and `/terms`.
- **Mobile app: FEATURE-COMPLETE**, tested on Android emulator (seeker + listener flows, matching,
  wallet, AI companion, verification, payouts, edge cases). i18n en/hi. Load-tested backend.
- **Android already configured** in `apps/mobile/app.config.ts`: package `com.hearmeout.app`,
  `versionCode 1`, FCM `google-services.json`, permissions (camera, mic, notifications, foreground
  service), adaptive icon. `apps/mobile/eas.json` `production` profile builds an **.aab** and points
  at the live API (`EXPO_PUBLIC_API_URL=https://api.hearmeout.me`).

## 3. App anatomy (so you can build listing + screenshots accurately)
**Stack:** Expo SDK 56, RN 0.85, expo-router, Zustand, Reanimated 4, LiveKit RN + WebRTC (voice),
Centrifuge (realtime), expo-secure-store, expo-image-picker, expo-notifications.
**Screens (`apps/mobile/src/app/`):** `(auth)/phone`, `(auth)/verify`, `(onboard)/wizard` (mood +
email verify), `(onboard)/pending`, `(app)/home` (seeker find / listener setup), `browse`,
`searching`, `session/[id]` (chat+voice, report/block, quick-exit), `profile/[id]`, `connections`,
`wallet` (Razorpay top-up), `earnings` (UPI payout), `ai-session` (AI companion, live ₹ meter),
`preferences`, `crisis`, `waitlist`.
**Design language ("quietly premium", Calm × Apple):** deep navy (`#0A0F24`), teal `#5BC0BE`, coral
`#FF8A5B`, breathing-orb motion, glassmorphism, generous spacing. Tokens in `apps/mobile/src/theme/`.

## 4. Infra / IDs (reference; secrets in `secrets/CREDENTIALS.md`)
| Thing | Value |
|---|---|
| Android package | `com.hearmeout.app` (versionCode 1) |
| Expo owner / slug | `hearmeoutv1` / `hear-me-out` |
| EAS project ID | `b0c5c789-0170-44d3-887e-c3facd02b044` |
| API base / WS | `https://api.hearmeout.me` / `wss://api.hearmeout.me/connection/websocket` |
| Privacy / Terms URLs | `https://hearmeout.me/privacy` , `/terms` |
| GitHub repo | `github.com/SamarthY06/HearMeOut` (private) |

---

## 5. BLOCKERS to resolve BEFORE submitting (do these first) 🤖
1. **In-app account deletion — MISSING and MANDATORY.** As of the last check there is **no** account
   deletion UI in `apps/mobile/src/app/(app)/preferences.tsx` and **no** `DELETE /v1/me` server
   endpoint. Google Play **requires** (a) in-app account deletion AND (b) a **public web URL** where
   users can request deletion without installing the app.
   - **Task:** plan + implement end-to-end: a "Delete account" flow in Preferences (with confirm),
     a server endpoint (e.g. `DELETE /v1/me`) that deletes/anonymises the user's data across
     accounts, wallet/ledger, sessions, verifications, payouts (respecting FK constraints and legal
     retention), and a simple **account-deletion request page** added to the website
     (`https://hearmeout.me/delete-account` or a section on `/privacy`).
   - This is the single most common rejection cause. Do it first, get user approval on the plan.
2. **Decide the AI-companion payment model for Play.** Real-world human support can use Razorpay, but
   the **AI companion** is digital content and Google may require **Google Play Billing**. Flag this
   to the user and decide before submission (gate the AI tier, or plan Play Billing for it).
3. **Confirm Razorpay status.** KYC is currently ON HOLD; the app uses **test** keys. Decide whether
   to launch the closed test with test payments (fine) and switch to live keys before production.

## 6. THE 14-DAY CATCH (plan around it) 👤+🤖
For a **new personal** Play Developer account, Google requires a **closed test with at least 12
testers opted in for 14 continuous days** before you may apply for production access. This is the
Android long-pole. Plan: publish to a **closed testing track** ASAP so the 14-day clock starts, while
the store listing and reviews are finalised. (An organisation/company account can skip this but needs
more verification; the user chose sole-proprietor/individual, so the 14-day rule applies.)

---

## 7. Step-by-step publishing plan

### Phase A — Play Console account (👤 human, start FIRST; long lead) 
1. 👤 Go to **https://play.google.com/console/signup**, pay the **$25 one-time** fee, choose account
   type **Personal**, and complete Google's **identity verification** (can take 1–3 days). Nothing
   ships until this clears, so start immediately.
2. 👤 Record the developer account email in `secrets/CREDENTIALS.md`.

### Phase B — Resolve blockers (🤖 agent; can run in parallel with Phase A)
3. 🤖 Implement **account deletion** (Section 5.1) client + server + web URL. Plan → approve → build → test.
4. 🤖 Decide + document the **AI-companion billing** approach (Section 5.2).

### Phase C — Build the release AAB (🤖 agent)
5. 🤖 `npm i -g eas-cli`; `cd apps/mobile && eas login` (Expo `hearmeoutv1`).
6. 🤖 Confirm `eas.json` `production` env points at `https://api.hearmeout.me` (it does) and
   `versionCode` is correct.
7. 🤖 `eas build -p android --profile production` → produces a signed **.aab** (EAS manages the
   upload key; Google uses Play App Signing).
   - For quick internal testing you can also `eas build -p android --profile preview` (APK).

### Phase D — Store listing assets (🤖 agent prepares, 👤 human uploads)
8. 🤖 Prepare and hand to the user:
   - **App icon** 512×512 (from `assets/images/icon.png`).
   - **Feature graphic** 1024×500 (design in brand style: navy bg, teal orb, tagline
     "You deserve to be heard").
   - **Phone screenshots** (min 2, ideally 4–8) captured from the emulator: home, session (chat/voice),
     wallet, AI companion, listener setup.
   - **Short description** (≤80 chars) + **full description** (reuse website voice, no em dashes).
   - **Privacy Policy URL** = `https://hearmeout.me/privacy`.
   - **Data safety** answers (see Phase E), **content rating** answers, category (Health/Lifestyle),
     target age (**18+**; sensitive content + UGC).

### Phase E — Play Console configuration (👤 human clicks, 🤖 agent supplies exact answers)
9. 👤 In Play Console → create the app (name "Hear Me Out", default language English, app not game, free).
10. 🤖→👤 **Data safety form:** declare data collected (phone, email, app activity, verification
    photos/video, approximate location if any) and that payment is processed by Razorpay; encrypted in
    transit; users can request deletion (link the deletion URL). Mirror `https://hearmeout.me/privacy`.
11. 🤖→👤 **Content rating** questionnaire (IARC): answer honestly re: user communication, mature themes.
12. 🤖→👤 **App content:** privacy policy URL, ads (none), target audience (18+), news (no),
    data deletion URL, government-app (no), health disclaimer if prompted.

### Phase F — Closed testing (start the 14-day clock) 👤+🤖
13. 👤 Create a **Closed testing** track, upload the AAB (or 🤖 via Play Developer API if credentials
    provided), add **≥12 testers** (emails / a Google Group), and roll out.
14. 👤 Keep the test live and testers opted-in for **14 continuous days**.
15. 🤖 Provide **App Review / test notes** with a working demo login (phone + OTP path) and where to
    find report/block.

### Phase G — Production (after 14 days) 👤
16. 👤 Apply for production access, promote the build to the **Production** track, complete the final
    review, and **Publish**. Google review is typically 1–3 days for a new app.
17. 🤖 After launch: update the website's Google Play badge link (`website/index.html`, the two
    "Coming soon on Google Play" store badges) to the live listing URL, and deploy.

---

## 8. How to build & test locally (🤖 reference)
- Install deps: `cd apps/mobile && npm install`.
- Android emulator (visible), reuse pattern from `apps/mobile/maestro/` E2E harness.
- Production build hits the LIVE backend, so real flows work. For local backend set `EXPO_PUBLIC_API_URL`.
- Emulator has **no camera**, so listener liveness-video needs a **real device**.
- Existing E2E: Maestro flows under `apps/mobile/maestro/` (matching, listener, edge cases).

## 9. Working-order prompts (paste to yourself / the user to drive each phase)
- "Read `docs/PLAYSTORE_PUBLISH_BRIEF.md`, `apps/mobile/app.config.ts`, `eas.json`, and
  `src/app/(app)/preferences.tsx`. Confirm the plan and list what's missing for Play approval."
- "Plan the in-app account-deletion feature (client + `DELETE /v1/me` + web deletion URL). Wait for
  approval, then implement and test."
- "Decide the AI-companion billing approach for Google Play and document the decision."
- "Run `eas build -p android --profile production`; report the AAB + versionCode."
- "Prepare all Play store-listing assets and the exact Data-safety / content-rating answers."
- "After the user creates the closed track, write App Review notes with a demo login."
- "After launch, update the Play Store badge links on the website and redeploy to Cloudflare Pages."

## 10. Pointers
- Deploy/infra: `docs/DEPLOY.md`, memory `prod-deploy.md`. Product: `docs/MASTER_PLAN.md`.
- iOS (later): `docs/IOS_BUILD_BRIEF.md`. Secrets: `secrets/CREDENTIALS.md` (gitignored).
