# Subscriptions & Accounts

Self-hosted (NO subscription - runs on your VMs): LiveKit, Centrifugo, coturn, Prometheus/Grafana/Loki, PgBouncer. This is the main cost-avoidance lever.

## A. Required to start building (MVP)
- GitHub - repo + Actions (free tier fine for a private repo).
- Cloud provider (pick one, India region): DigitalOcean Bangalore / AWS Mumbai / E2E Networks - paid compute (~$60-120/mo at MVP).
- Managed PostgreSQL + Redis (same provider, or Neon/Supabase for PG) - paid small tiers.
- Cloudflare account - free (DNS, CDN, WAF, TLS) + R2 storage (pay-as-you-go, pennies).
- Domain name (Cloudflare Registrar or any) - ~$10-15/yr.
- SMS OTP: MSG91 (India) or Twilio - pay per SMS (~Rs 0.12-0.20). Requires TRAI DLT registration (entity + OTP template) before sending in India - start early, it takes days.
- Firebase project (FCM) - free (Android push + token infra).
- Expo / EAS account - free tier or paid for more build minutes.

## B. Required before app-store launch
- Apple Developer Program - $99/yr (iOS builds, APNs, CallKit).
- Google Play Developer - $25 one-time (Android distribution).
- A registered business entity (proprietorship/Pvt Ltd) - needed for DLT, org dev accounts, and payments; plus hosted Privacy Policy + ToS.

## C. Recommended (free tiers)
- Sentry - crash/error reporting (free tier) - or self-host with the Grafana stack.
- Uptime/status + alerting (Better Stack / Grafana Cloud free) - or self-host.

## D. Phase 2 (monetization + verification)
- Razorpay - UPI payments + wallet; RazorpayX for Listener payouts. Merchant KYC required.
- Aadhaar/ID verification API (Digio / Signzy / Cashfree / Karza) - paid per check (manual review at MVP avoids this initially).
- AI moderation - Google Perspective API (free) or OpenAI (paid) for chat safety.
- Transactional email (Resend / AWS SES) - Listener onboarding/support.

## India-specific lead-time gotchas
- TRAI DLT registration is mandatory for OTP SMS and needs a business entity.
- Payment gateways and ID-verification APIs need KYC/business docs.
- Start the business entity + DLT in parallel with M0 since they block launch, not coding.

## Recurring paid essentials to launch
Cloud hosting + managed DB/Redis + SMS (per-use) + Apple ($99/yr) + Google ($25 once). Everything heavy (chat/voice/monitoring) is self-hosted.

---

## M6 (Android app) - exactly what to procure now

The app code is wired so every credential below slots in via env/secrets with **no code changes**. Status of each:

| What | Purpose | Cost | Needed when |
|------|---------|------|-------------|
| **Expo account** | EAS Build compiles the real APK/AAB in the cloud (no local Android SDK needed) | **Free** tier builds; paid plans only buy more concurrent/queued build minutes ($0 to start) | To build the first installable APK |
| **Firebase project + FCM** | Push-to-wake a listener for incoming calls. Provides `google-services.json` (goes in the app) and a **service-account JSON** (backend `FCM_CREDENTIALS_JSON`/`FCM_CREDENTIALS_FILE` + `FCM_PROJECT_ID`, `PUSH_PROVIDER=fcm`) | **Free** (Spark plan covers FCM) | Before push works in a real build; app runs without it (in-app ring only) |
| **MSG91** (or Twilio) | Real OTP SMS. Backend `SMS_PROVIDER=msg91` + `MSG91_AUTH_KEY`, `MSG91_TEMPLATE_ID`, `MSG91_SENDER_ID` | **Pay-per-SMS** (~Rs 0.12-0.20); needs **TRAI DLT** registration (free-ish, needs a business entity, takes days) | Before real users log in; dev uses the mock sender (logs the code) |
| **Google Play Console** | Distribute on the Play Store (EAS handles signing) | **$25 one-time** | Only for Play Store release; not needed to sideload an APK for testing |
| **Backend host + domain + TLS** | The server the app talks to (`EXPO_PUBLIC_API_URL`, `EXPO_PUBLIC_CENTRIFUGO_URL`) | Paid compute (~$60-120/mo) + domain (~$12/yr) | For staging/prod builds; local dev needs nothing extra |
| Apple Developer | iOS build + APNs VoIP + CallKit | $99/yr | Only when we add iOS (Android-first now) |

**What is free to do right now, with zero credentials:**
- Build a **development client** APK on EAS free tier and run the full app against the **local backend** (chat + foreground calls). OTP shows in the server logs (mock sender); push registration no-ops safely until FCM is added.

**Minimum to ship a real Android test build that "just works":** Expo account (free) + Firebase/FCM (free) + MSG91 with a DLT template (per-SMS) + a reachable backend (staging host). Play Console ($25) only when you want it on the Store.
