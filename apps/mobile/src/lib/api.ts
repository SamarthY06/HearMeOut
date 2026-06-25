import * as FileSystem from 'expo-file-system/legacy';

import { config } from './config';
import type {
  Account,
  CallToken,
  ChatMessage,
  Connection,
  Gender,
  GenderPref,
  ListenerCard,
  MatchRequestResult,
  PendingOfferResponse,
  Profile,
  RequestView,
  ProfileUpdate,
  SessionMode,
  SessionResult,
  Tokens,
  VerificationStatus,
} from './types';

export interface ListenerFilters {
  gender?: Gender;
  language?: string;
  topic?: string;
}

/** Thrown for any non-2xx API response, carrying the server error code. */
export class ApiRequestError extends Error {
  code: string;
  status: number;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = 'ApiRequestError';
    this.code = code;
    this.status = status;
  }
}

interface AuthBridge {
  getTokens: () => Tokens | null;
  setTokens: (t: Tokens) => void;
  onAuthExpired: () => void;
}

let bridge: AuthBridge | null = null;

/** Wired by the auth store so the client can attach + refresh tokens. */
export function configureAuth(b: AuthBridge) {
  bridge = b;
}

interface RequestOpts {
  method?: 'GET' | 'POST' | 'PATCH' | 'DELETE';
  body?: unknown;
  auth?: boolean;
  retry?: boolean;
}

async function request<T>(path: string, opts: RequestOpts = {}): Promise<T> {
  const { method = 'GET', body, auth = true, retry = true } = opts;
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };

  if (auth && bridge) {
    const tokens = bridge.getTokens();
    if (tokens) headers.Authorization = `Bearer ${tokens.access_token}`;
  }

  const res = await fetch(`${config.apiBaseUrl}${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });

  // Transparent single refresh-and-retry on auth failure.
  if (res.status === 401 && auth && retry && bridge) {
    const refreshed = await tryRefresh();
    if (refreshed) return request<T>(path, { ...opts, retry: false });
    bridge.onAuthExpired();
  }

  const text = await res.text();
  const data = text ? JSON.parse(text) : {};
  if (!res.ok) {
    const code = data?.error?.code ?? 'error';
    const message = data?.error?.message ?? `request failed (${res.status})`;
    throw new ApiRequestError(res.status, code, message);
  }
  return data as T;
}

// uploadSelfie streams the captured image bytes to the verification endpoint.
// The server proxies them into private object storage, so the device only ever
// talks to our API (works reliably on emulator and real phones alike).
async function uploadSelfie(
  uri: string,
  mime: 'image/jpeg' | 'image/png',
): Promise<{ status: VerificationStatus }> {
  const headers: Record<string, string> = { 'Content-Type': mime };
  if (bridge) {
    const tokens = bridge.getTokens();
    if (tokens) headers.Authorization = `Bearer ${tokens.access_token}`;
  }
  // Stream the file's raw bytes straight from its local URI. React Native's
  // fetch()+blob() path is unreliable for local files on Android (it silently
  // fails on release builds), so use expo-file-system's binary upload instead.
  const res = await FileSystem.uploadAsync(
    `${config.apiBaseUrl}/v1/me/verification/selfie`,
    uri,
    {
      httpMethod: 'POST',
      uploadType: FileSystem.FileSystemUploadType.BINARY_CONTENT,
      headers,
    },
  );
  const data = res.body ? JSON.parse(res.body) : {};
  if (res.status < 200 || res.status >= 300) {
    const code = data?.error?.code ?? 'error';
    const message = data?.error?.message ?? `upload failed (${res.status})`;
    throw new ApiRequestError(res.status, code, message);
  }
  return data as { status: VerificationStatus };
}

async function tryRefresh(): Promise<boolean> {
  if (!bridge) return false;
  const tokens = bridge.getTokens();
  if (!tokens) return false;
  try {
    const res = await fetch(`${config.apiBaseUrl}/v1/auth/refresh`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: tokens.refresh_token }),
    });
    if (!res.ok) return false;
    const data = (await res.json()) as { tokens: Tokens };
    bridge.setTokens(data.tokens);
    return true;
  } catch {
    return false;
  }
}

export const api = {
  // --- auth ---
  requestOtp: (phone: string) =>
    request<{ status: string }>('/v1/auth/otp/request', {
      method: 'POST',
      body: { phone },
      auth: false,
    }),
  verifyOtp: (phone: string, code: string) =>
    request<{ account: Account; tokens: Tokens }>('/v1/auth/otp/verify', {
      method: 'POST',
      body: { phone, code },
      auth: false,
    }),
  me: () => request<{ account: Account }>('/v1/me'),

  // --- profile ---
  getProfile: () => request<Profile>('/v1/me/profile'),
  updateProfile: (p: ProfileUpdate) =>
    request<Profile>('/v1/me/profile', { method: 'PATCH', body: p }),
  becomeListener: (bio: string) =>
    request<Profile>('/v1/me/listener', { method: 'POST', body: { bio } }),

  // --- verification ---
  getVerification: () => request<{ status: VerificationStatus | '' }>('/v1/me/verification'),
  submitSelfie: (uri: string, mime: 'image/jpeg' | 'image/png') => uploadSelfie(uri, mime),

  // --- discovery ---
  listListeners: (filters: ListenerFilters = {}) => {
    const qs = new URLSearchParams();
    if (filters.gender) qs.set('gender', filters.gender);
    if (filters.language) qs.set('language', filters.language);
    if (filters.topic) qs.set('topic', filters.topic);
    const suffix = qs.toString() ? `?${qs.toString()}` : '';
    return request<{ listeners: ListenerCard[] }>(`/v1/listeners${suffix}`);
  },
  getListener: (id: string) => request<ListenerCard>(`/v1/listeners/${id}`),

  // --- sessions / matching ---
  setAvailability: (available: boolean) =>
    request<{ available: boolean }>('/v1/listener/availability', {
      method: 'POST',
      body: { available },
    }),
  // Start a search. No session exists until a listener accepts the offer; the
  // seeker waits on their user channel for session.matched / match.failed.
  requestSession: (
    mode: SessionMode,
    opts: {
      genderPref?: GenderPref;
      topics?: string[];
      intent?: string;
      preferredListenerId?: string;
    } = {},
  ) =>
    request<MatchRequestResult>('/v1/sessions', {
      method: 'POST',
      body: {
        mode,
        gender_pref: opts.genderPref || undefined,
        topics: opts.topics && opts.topics.length ? opts.topics : undefined,
        intent: opts.intent,
        preferred_listener_id: opts.preferredListenerId,
      },
    }),
  // Poll a search's status (reliable fallback to the realtime session.matched).
  getRequest: (requestId: string) => request<RequestView>(`/v1/requests/${requestId}`),
  // Listener polls for a pending incoming offer (fallback to the realtime push).
  pendingOffer: () => request<PendingOfferResponse>('/v1/listener/offer'),
  // Listener accepts an offer -> the live session.
  acceptOffer: (requestId: string) =>
    request<SessionResult>(`/v1/requests/${requestId}/accept`, { method: 'POST' }),
  declineOffer: (requestId: string) =>
    request<void>(`/v1/requests/${requestId}/decline`, { method: 'POST' }),
  cancelRequest: (requestId: string) =>
    request<void>(`/v1/requests/${requestId}/cancel`, { method: 'POST' }),
  getSession: (id: string) => request<SessionResult>(`/v1/sessions/${id}`),
  endSession: (id: string) =>
    request<{ session: SessionResult['session'] }>(`/v1/sessions/${id}/end`, {
      method: 'POST',
    }),
  // Escalate an active chat to a voice call; both parties get call.started.
  startCall: (id: string) =>
    request<void>(`/v1/sessions/${id}/call/start`, { method: 'POST' }),
  submitFeedback: (
    sessionId: string,
    body: { sentiment: 'up' | 'down'; would_reconnect: boolean; tags?: string[] },
  ) =>
    request<void>(`/v1/sessions/${sessionId}/feedback`, {
      method: 'POST',
      body,
    }),
  connections: () => request<{ connections: Connection[] }>('/v1/connections'),

  // --- realtime (chat) ---
  rtToken: () => request<{ token: string; expires_in: number }>('/v1/rt/token', { method: 'POST' }),
  rtSubscribe: (channel: string) =>
    request<{ token: string; channel: string }>('/v1/rt/subscribe', {
      method: 'POST',
      body: { channel },
    }),
  sendMessage: (sessionId: string, bodyText: string, clientMsgId: string) =>
    request<ChatMessage>(`/v1/sessions/${sessionId}/messages`, {
      method: 'POST',
      body: { body: bodyText, client_msg_id: clientMsgId },
    }),
  history: (sessionId: string, limit = 50) =>
    request<{ messages: ChatMessage[] }>(`/v1/sessions/${sessionId}/messages?limit=${limit}`),

  // --- calls ---
  callToken: (sessionId: string) =>
    request<CallToken>(`/v1/sessions/${sessionId}/call-token`, { method: 'POST' }),
  callStats: (sessionId: string, stats: Record<string, unknown>) =>
    request<{ status: string }>(`/v1/sessions/${sessionId}/call-stats`, {
      method: 'POST',
      body: stats,
    }),

  // --- devices (push) ---
  registerDevice: (platform: 'android' | 'ios', fcmToken: string) =>
    request<{ status: string }>('/v1/devices', {
      method: 'POST',
      body: { platform, fcm_token: fcmToken },
    }),
};
