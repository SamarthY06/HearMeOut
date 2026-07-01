# HearMeOut — iOS Build & Ship Brief

> **Purpose.** A single planning + context document for building, polishing, and publishing the
> **iOS** version of HearMeOut. It captures what we are building, what already exists, the full
> app anatomy, the design language, the live infrastructure, and step-by-step instructions to
> test on Xcode (free) and publish to the App Store.
>
> **Key fact:** HearMeOut is an **Expo / React Native** app. It is **one codebase that builds both
> Android and iOS.** We are NOT rewriting the app for iOS. The Android screens ARE the iOS screens.
> iOS work = configure, build, test, polish for Apple's HIG, and submit.
>
> _Secrets/keys are NOT in this file — see `secrets/CREDENTIALS.md` (gitignored)._
> Last updated: 1 July 2026.

---

## 1. What we are building
HearMeOut is an **anonymous emotional-support app for India**. It connects:
- **Seekers** — people who need someone to talk to, and
- **Listeners** — verified, caring people who get paid to listen,

over **anonymous chat and voice**, in seconds. There is also an **AI companion** for 24/7 support.
It is peer support, explicitly **not therapy or a crisis service** (crisis routing to Tele-MANAS 14416 / 112 is built in).

**Business model (context):** Seeker pays ~₹50/30 min; today 100% settles to the listener wallet;
a 25–30% platform take-rate is planned. The AI companion (₹10/min) is margin-positive. See
`docs/MASTER_PLAN.md` and the memory notes for full product/unit-economics decisions.

## 2. What has already been achieved ✅
- **Backend: LIVE in production.** Go modular monolith + Python analysis, on a DigitalOcean
  Bangalore droplet, all 7 containers healthy, 21 DB migrations applied.
  - API: `https://api.hearmeout.me` (real Let's Encrypt SSL, auto-renew).
  - Realtime: `wss://api.hearmeout.me/connection/websocket` (Centrifugo).
  - Payments verified end-to-end against Razorpay **test** API.
- **Marketing website: LIVE** at `https://hearmeout.me` (+ `/privacy`, `/terms`) on Cloudflare Pages.
- **Mobile app: FEATURE-COMPLETE** and tested on Android emulator (seeker + listener flows,
  matching, wallet, AI companion, verification, payouts, reliability edge cases).
- **Full iOS configuration already present** in `app.config.ts` (bundle id, permissions, VoIP modes).
- Load-tested backend (100 req/s, p99 ~3 ms). i18n (English + Hindi). Admin panel.

**What remains for iOS specifically:** enroll in Apple Developer Program, build the iOS binary,
test on the Simulator + a real iPhone, polish for Apple's Human Interface Guidelines, and submit.

## 3. Architecture (context)
```
[ iOS app  ]  ─┐
[ Android app] ─┼─► https://api.hearmeout.me  (Go server: auth, sessions, wallet, matching,
[ Web (future)]─┘        │                       payments, AI, reports, scheduling)
                         ├─► Postgres, Redis, MinIO (object storage)
                         ├─► Centrifugo (realtime chat/presence)  ← wss://api.hearmeout.me/connection/*
                         ├─► LiveKit Cloud (voice / WebRTC)
                         └─► OpenAI (moderation + AI companion realtime)
```
The mobile app talks ONLY to `api.hearmeout.me` (REST + websocket) and to LiveKit for media.

## 4. The app, in detail (same for iOS & Android)
**Stack:** Expo SDK 56, React Native 0.85, expo-router (file-based nav), Zustand (state),
Reanimated 4 (animation), LiveKit RN + WebRTC (voice), Centrifuge (realtime), expo-secure-store
(tokens), expo-image-picker (verification), expo-notifications (push), expo-blur / expo-glass-effect
(iOS glass), expo-haptics.

**Screens (`apps/mobile/src/app/`):**
| Route | Purpose |
|---|---|
| `index.tsx` | Entry / routing gate (auth → onboard → app) |
| `(auth)/phone.tsx` | Phone number entry |
| `(auth)/verify.tsx` | OTP verification |
| `(onboard)/wizard.tsx` | Onboarding: mood/topics, preferences, **email verification** (seeker gate) |
| `(onboard)/pending.tsx` | Listener verification pending state |
| `(app)/home.tsx` | Home. Seeker: find support; Listener: setup (bio, social, liveness video, availability) |
| `(app)/browse.tsx` | Browse available listeners |
| `(app)/searching.tsx` | Matching / dispatch animation |
| `(app)/session/[id].tsx` | Active session: chat + voice, report/block, quick-exit |
| `(app)/profile/[id].tsx` | Listener/seeker profile |
| `(app)/connections.tsx` | Past connections / reconnect |
| `(app)/wallet.tsx` | Wallet + Razorpay top-up (hosted checkout) |
| `(app)/earnings.tsx` | Listener earnings + UPI payout (instant / weekly) |
| `(app)/ai-session.tsx` | AI companion session (live ₹ meter, disclosure) |
| `(app)/preferences.tsx` | Settings / preferences |
| `(app)/crisis.tsx` | Crisis support (helplines) |
| `(app)/waitlist.tsx` | Waitlist state |

**Reusable components (`src/components/`):** `Screen`, `Button`, `Card`, `Text`, `TextField`,
`Chip`, `Badges`, `Avatar`, `SegmentedControl`, `ProgressDots`, `BreathingOrb` (signature calming
animation), `AudioWaveform`, `QuickExit`, `ReportSheet`, `ScheduleSheet`.

**Lib (`src/lib/`):** `api.ts` (typed API client), `realtime.ts` + `call.ts` (Centrifugo + LiveKit),
`config.ts` (env-driven API URLs), `storage.ts` (secure store), `push.ts`, `i18n.ts` (en/hi), `types.ts`.

## 5. Design language — "quietly premium" (Calm × Apple)
The design tokens live in `apps/mobile/src/theme/`. Keep iOS faithful to this and lean into
Apple-native polish where it helps.
- **Palette:** deep navy surfaces (`#0A0F24` → `#0E1838`), calming **teal** primary `#5BC0BE`,
  warm **coral** accent `#FF8A5B`, soft text `#F5F7FB`.
- **Feel:** layered dark surfaces, soft depth/shadows, glassmorphism (`expo-glass-effect`, native on
  iOS), the **breathing orb** motion, gentle springs (Reanimated), generous spacing, rounded radii.
- **Scalable & beautiful layout principles:**
  - Use `SafeAreaView` / `react-native-safe-area-context` for notch + Dynamic Island + home indicator.
  - Respect Dynamic Type (scalable font sizes); avoid hard-coded heights that clip large text.
  - One reusable `Screen` wrapper for gradients + padding; compose screens from the shared components.
  - Native iOS affordances: haptics on key actions, blur/glass surfaces, smooth 60fps transitions.
  - Test on small (iPhone SE) and large (Pro Max) to ensure layouts scale.

## 6. Live infrastructure (non-secret reference; keys in `secrets/CREDENTIALS.md`)
| Thing | Value |
|---|---|
| API base | `https://api.hearmeout.me` |
| Realtime WS | `wss://api.hearmeout.me/connection/websocket` |
| Website | `https://hearmeout.me` (+ `/privacy`, `/terms`) |
| Backend server | DigitalOcean BLR1, IP `64.227.190.4` (`ssh root@64.227.190.4`) |
| GitHub repo | `github.com/SamarthY06/HearMeOut` (private) |
| Bundle ID | `com.hearmeout.app` |
| Expo owner / slug | `hearmeoutv1` / `hear-me-out` |
| EAS project ID | `b0c5c789-0170-44d3-887e-c3facd02b044` |
The app's production API/WS URLs are wired in `apps/mobile/eas.json` (`preview` + `production` profiles).

---

## 7. Test on Xcode for FREE (no paid account needed)
Free Xcode lets you run the app on the **iOS Simulator** and (for 7 days) on **your own iPhone**.
Enough to see and polish the UI. Publishing needs the paid account (Section 8).

**One-time setup**
1. Install **Xcode** from the Mac App Store (free, large download). Open it once to accept the license
   and install command-line tools, then: `xcode-select --install` if prompted.
2. Install **CocoaPods**: `sudo gem install cocoapods` (or `brew install cocoapods`).
3. `cd apps/mobile && npm install`.

**Run on the Simulator**
```bash
cd apps/mobile
npx expo prebuild -p ios      # generates the native ios/ project from app.config.ts
npx expo run:ios              # builds + launches the iOS Simulator
```
- The app will hit the **live backend** (`https://api.hearmeout.me`) via the config defaults, so
  you can exercise real flows. (For a purely local backend, set `EXPO_PUBLIC_API_URL` first.)
- **Simulator limits (expected):** no camera, so the **verification selfie / liveness video needs a
  real iPhone**; microphone/voice may be limited on Simulator. UI, navigation, chat, wallet screens
  all work on Simulator.

**Run on your own iPhone for free (7-day provisioning)**
- Open `apps/mobile/ios/*.xcworkspace` in Xcode, select your iPhone, sign in with a free Apple ID
  under Signing & Capabilities (Personal Team), and Run. Good for testing camera + voice on device.

---

## 8. Publish to the App Store — step by step

### Phase A — Apple Developer Program (the long-lead item; start FIRST)
1. Go to **https://developer.apple.com/programs/enroll/** and sign in with your Apple ID
   (enable 2FA). Enroll as an **Individual** ($99/year).
2. Complete Apple's **identity verification** (may take a few hours to ~2 days). Nothing else
   below can be submitted until this is approved, so do it first.
3. Record your **Team ID** in `secrets/CREDENTIALS.md`.

### Phase B — App Store Connect record
4. At **https://appstoreconnect.apple.com** → **Apps → +** → New App.
   - Platform: iOS · Name: **Hear Me Out** · Primary language: English (India) · Bundle ID:
     `com.hearmeout.app` · SKU: `hearmeout-ios`.
5. Fill the **App Information**: category (Health & Fitness or Lifestyle), **Privacy Policy URL**
   = `https://hearmeout.me/privacy`, support URL = `https://hearmeout.me`.

### Phase C — Build & upload the iOS binary (EAS, no Mac signing headaches)
6. `npm i -g eas-cli` then `cd apps/mobile && eas login` (Expo account `hearmeoutv1`).
7. `eas build -p ios --profile production`
   - EAS provisions the certificate + provisioning profile automatically (log in with your Apple
     Developer account when prompted). Produces a `.ipa` in the cloud (no local Mac build needed).
8. `eas submit -p ios --profile production` → uploads the build to App Store Connect.
   - _(Alternatively, build locally in Xcode and upload via the Organizer / Transporter app.)_

### Phase D — Store listing + compliance
9. **Screenshots** (required): 6.7" (iPhone 15/16 Pro Max) and 6.5" sizes. Capture from the
   Simulator (`Cmd+S`) on the polished screens (home, session, wallet, AI companion, listener setup).
10. **App icon** 1024×1024 (already in `assets/images/icon.png` — verify it exports at 1024).
11. **Description, keywords, subtitle, promotional text** (reuse the website copy/voice).
12. **App Privacy questionnaire** — declare data collected (phone, email, usage, verification media,
    payment handled by Razorpay). Mirror `https://hearmeout.me/privacy`.
13. **Age rating** — likely **17+** (mature/sensitive themes, user-generated content).

### Phase E — Submit for review, then release
14. Attach the uploaded build, answer export-compliance (uses standard HTTPS encryption), submit.
15. **Review** is typically ~24–48h. Fix any rejection and resubmit. Then **release** (manual or automatic).

---

## 9. App Store review risks — handle BEFORE submitting
Apple scrutinizes apps like ours. Pre-empt these to avoid rejection:
1. **In-app account deletion (Guideline 5.1.1(v)) — MANDATORY.** Any app with account sign-up must
   let users delete their account from inside the app. **Verify this exists; if not, add it** in
   Preferences/settings before submitting. Most common cause of rejection for apps like ours.
2. **User-generated content safety (Guideline 1.2).** Apps with UGC/real-time chat must have: content
   filtering (we have moderation), **report** + **block** (we have `ReportSheet` + block), and a way
   to contact us. Make sure report/block are visible in-session and mention them in review notes.
3. **Payments (Guideline 3.1).** Human-to-human support is a **real-world/person-to-person service**
   (like a consultation), which may use external payment (Razorpay) rather than Apple IAP. BUT the
   **AI companion** is digital content consumed in-app and could be viewed as requiring **Apple IAP
   (30% cut)**. This is the biggest financial/review risk. Options: gate/clarify the AI tier, or plan
   for IAP on the AI companion for iOS. Flag for a decision before submission.
4. **Sensitive-content disclaimers.** Our crisis disclaimer + helplines are good; keep them visible.
5. **Demo account for reviewers.** Provide a working test login (phone + OTP path) in App Review notes,
   since reviewers must exercise the full flow.

---

## 10. Suggested working order (prompts / checklist)
Phase-by-phase tasks you (or an AI agent) can execute. Plan and approve each phase before coding.

**Plan/context prompts**
- "Read this brief + `apps/mobile/app.config.ts` + `src/app/` + `src/theme/`. Summarize the iOS build
  plan and list anything missing for App Store approval."

**Build/polish prompts**
- "Run `expo prebuild -p ios` and `expo run:ios`; fix any iOS build errors."
- "Audit every screen for iOS: safe-area insets (notch/Dynamic Island/home indicator), Dynamic Type,
  and small-vs-large device layout. Report and fix clipping/overflow."
- "Verify in-app **account deletion** exists in Preferences; if not, implement it end-to-end
  (client + `DELETE /v1/me` on the server) — REQUIRED for App Store."
- "Confirm report + block are reachable during a session and add them to the App Review notes."
- "Decide the AI-companion payment approach for iOS (external vs Apple IAP) and document it."
- "Add iOS-native polish: haptics on primary actions, glass surfaces where it elevates the design,
  smooth screen transitions."

**Ship prompts**
- "Prepare App Store screenshots (6.7\" + 6.5\") from the Simulator for home, session, wallet,
  AI companion, listener setup."
- "Run `eas build -p ios --profile production` then `eas submit -p ios`; record the build number."
- "Fill App Privacy questionnaire from `https://hearmeout.me/privacy` and submit for review."

---

## 11. Pointers
- Full backend/deploy details: `docs/DEPLOY.md`, memory `prod-deploy.md`.
- Product & economics: `docs/MASTER_PLAN.md`, memory `v2-product-decisions.md`, `unit-economics-and-take-rate.md`.
- All IPs / IDs / keys: `secrets/CREDENTIALS.md` (gitignored, local only).
- Writing style: no em dashes (memory `no-em-dashes.md`).
