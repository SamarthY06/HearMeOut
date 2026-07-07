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
  // Shows an instant "test" wallet top-up (no real payment) for QA builds. Backed
  // by the server's DEV_ENDPOINTS_ENABLED gate; keep false for public releases.
  allowTestTopup: process.env.EXPO_PUBLIC_ALLOW_TEST_TOPUP === 'true',
} as const;
