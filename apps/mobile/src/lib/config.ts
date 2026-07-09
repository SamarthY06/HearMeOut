/**
 * Runtime configuration, supplied via EXPO_PUBLIC_* env vars at build time.
 * Defaults target the local dev stack reached from an Android emulator
 * (10.0.2.2 maps to the host machine's localhost).
 */
const DEV_API = 'http://10.0.2.2:8080';
const DEV_WS = 'ws://10.0.2.2:8000/connection/websocket';

export const config = {
  apiBaseUrl: process.env.EXPO_PUBLIC_API_URL ?? DEV_API,
  centrifugoUrl: process.env.EXPO_PUBLIC_CENTRIFUGO_URL ?? DEV_WS,
  // Google Sign-In: the OAuth Web client id is the server-verified audience; the
  // iOS client id configures the native iOS flow. Supplied via env so the
  // temporary (professor) client can be swapped for HearMeOut's own later.
  googleWebClientId: process.env.EXPO_PUBLIC_GOOGLE_WEB_CLIENT_ID ?? '',
  googleIosClientId: process.env.EXPO_PUBLIC_GOOGLE_IOS_CLIENT_ID ?? '',
  // Shows the email-only dev login button (QA before real Google creds exist).
  allowDevLogin: process.env.EXPO_PUBLIC_ALLOW_DEV_LOGIN === 'true',
} as const;
