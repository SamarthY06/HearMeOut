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
} as const;
