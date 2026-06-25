# Hear Me Out - Mobile (Android-first)

Expo (SDK 56) + Expo Router app wiring the M1–M5 backend into Seeker and Listener journeys: anonymous OTP auth, preference-based matching, real-time chat, and relay-only voice calls.

## Stack
- **Expo Router** (typed routes), React Native 0.85, TypeScript (strict).
- **State:** Zustand; tokens in `expo-secure-store`.
- **Realtime chat:** `centrifuge` (Centrifugo, M3 contract).
- **Voice calls:** `@livekit/react-native` + `@livekit/react-native-webrtc` (relay-only ICE, M4/M5).
- **Push:** `expo-notifications` registers the device FCM token (M5 push-to-wake).

## Project layout
```
src/
  app/                 # Expo Router routes
    (auth)/            # phone -> verify (+ role select)
    (app)/             # home, preferences, connections, session/[id]
  components/          # Screen, Button, TextField, Chip, Text, QuickExit
  lib/                 # config, api (typed client + refresh), realtime, call, push, phone
  store/               # auth store (zustand + secure-store)
  theme/               # calm/warm design tokens
```

## Configuration (env)
Set via `EXPO_PUBLIC_*` (see `eas.json` per-profile, or a local `.env`):
- `EXPO_PUBLIC_API_URL` – Go backend base URL. Default `http://10.0.2.2:8080` (Android emulator → host localhost).
- `EXPO_PUBLIC_CENTRIFUGO_URL` – Centrifugo WS. Default `ws://10.0.2.2:8000/connection/websocket`.

## Run (local dev)
```bash
npm install
# Start the backend stack first (repo root): make dev
npx expo start            # JS in Expo Go for UI, but native calls need a dev build:
```
Voice calls and FCM use native modules, so they require a **dev client build** (not Expo Go):
```bash
npm run typecheck         # tsc --noEmit
npm test                  # jest unit tests
npx expo-doctor           # dependency/config health
```

## Build the APK (EAS, no local Android SDK required)
```bash
npm i -g eas-cli          # once
eas login                 # your free Expo account
eas init                  # creates the EAS project id
eas build -p android --profile development   # dev-client APK (debugging)
eas build -p android --profile preview       # standalone test APK (sideload)
eas build -p android --profile production     # Play Store AAB
```
Add `google-services.json` (Firebase) at the app root before building if you want push-to-wake. See `docs/operations/subscriptions-and-accounts.md` for the full credentials/cost list.

## What works today vs. needs a device
- **Works (validated by typecheck + unit tests + backend integration tests):** auth, preferences, matching, chat (history + live), foreground voice call connect/mute/end, FCM token registration.
- **Needs real-device validation (next iteration):** native incoming-call UI when the app is killed/locked (CallKeep/ConnectionService headless wake under Doze), call-quality `getStats` telemetry pipeline. These require a physical device + the Firebase project and can only be verified on-device.
