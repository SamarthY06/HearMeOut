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
  ScheduledSession,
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
  // Present on an insufficient_balance (402): the price that could not be covered
  // and the current wallet balance, so the top-up screen can show "need X, have Y".
  requiredPaise?: number;
  balancePaise?: number;
  constructor(
    status: number,
    code: string,
    message: string,
    extra?: { requiredPaise?: number; balancePaise?: number },
  ) {
    super(message);
    this.name = 'ApiRequestError';
    this.code = code;
    this.status = status;
    this.requiredPaise = extra?.requiredPaise;
    this.balancePaise = extra?.balancePaise;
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
    throw new ApiRequestError(res.status, code, message, {
      requiredPaise: typeof data?.required_paise === 'number' ? data.required_paise : undefined,
      balancePaise: typeof data?.balance_paise === 'number' ? data.balance_paise : undefined,
    });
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

// uploadLiveness streams a short liveness video + a social handle to the
// listener verification endpoint (strong verification). Same binary-upload path
// as the selfie; the social handle rides as a query param.
async function uploadLiveness(
  uri: string,
  mime: 'video/mp4' | 'video/quicktime',
  social: string,
): Promise<{ status: VerificationStatus }> {
  const headers: Record<string, string> = { 'Content-Type': mime };
  if (bridge) {
    const tokens = bridge.getTokens();
    if (tokens) headers.Authorization = `Bearer ${tokens.access_token}`;
  }
  const url = `${config.apiBaseUrl}/v1/me/verification/liveness?social=${encodeURIComponent(social)}`;
  const res = await FileSystem.uploadAsync(url, uri, {
    httpMethod: 'POST',
    uploadType: FileSystem.FileSystemUploadType.BINARY_CONTENT,
    headers,
  });
  const data = res.body ? JSON.parse(res.body) : {};
  if (res.status < 200 || res.status >= 300) {
    throw new ApiRequestError(res.status, data?.error?.code ?? 'error', data?.error?.message ?? `upload failed (${res.status})`);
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
  // --- auth (social sign-in) ---
  googleSignIn: (idToken: string) =>
    request<{ account: Account; tokens: Tokens }>('/v1/auth/google', {
      method: 'POST',
      body: { id_token: idToken },
      auth: false,
    }),
  appleSignIn: (identityToken: string) =>
    request<{ account: Account; tokens: Tokens }>('/v1/auth/apple', {
      method: 'POST',
      body: { identity_token: identityToken },
      auth: false,
    }),
  // Demo/QA backdoor: email-only login (only works when the server enables it).
  devLogin: (email: string) =>
    request<{ account: Account; tokens: Tokens }>('/v1/auth/dev', {
      method: 'POST',
      body: { email },
      auth: false,
    }),
  // Collect the member's phone as a validated contact attribute (not identity).
  submitPhone: (phone: string) =>
    request<{ phone: string }>('/v1/me/phone', { method: 'POST', body: { phone } }),
  me: () => request<{ account: Account }>('/v1/me'),

  // --- profile ---
  getProfile: () => request<Profile>('/v1/me/profile'),
  updateProfile: (p: ProfileUpdate) =>
    request<Profile>('/v1/me/profile', { method: 'PATCH', body: p }),
  becomeListener: (bio: string) =>
    request<Profile>('/v1/me/listener', { method: 'POST', body: { bio } }),
  // Record that the user accepted a role's guidelines (seeker agreement at
  // onboarding, listener responsibilities at verification). Idempotent server-side.
  acceptAgreement: (role: 'seeker' | 'listener') =>
    request<{ seeker_agreement_accepted: boolean; listener_agreement_accepted: boolean }>(
      '/v1/me/agreements',
      { method: 'POST', body: { role } },
    ),

  // --- verification ---
  getVerification: () => request<{ status: VerificationStatus | '' }>('/v1/me/verification'),
  submitSelfie: (uri: string, mime: 'image/jpeg' | 'image/png') => uploadSelfie(uri, mime),
  // Listener strong verification: short liveness video + social handle.
  submitLiveness: (uri: string, mime: 'video/mp4' | 'video/quicktime', social: string) =>
    uploadLiveness(uri, mime, social),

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
  // Current online state, so the go-online toggle hydrates from the server and
  // stays consistent across navigation (rather than resetting to offline).
  getAvailability: () =>
    request<{ available: boolean; since: string | null }>('/v1/listener/availability'),
  // Keep-alive while online; `available:false` means presence lapsed -> re-go-online.
  heartbeat: () => request<{ available: boolean }>('/v1/listener/heartbeat', { method: 'POST' }),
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
  // End only the voice call; the chat thread stays alive (persistent thread).
  // Both parties get call.ended and drop back into the chat.
  endCall: (id: string) =>
    request<{ session: SessionResult['session'] }>(`/v1/sessions/${id}/call/end`, {
      method: 'POST',
    }),
  // Seeker declines the listener's call invite ("stay on chat"): dismisses the
  // call for BOTH parties (the listener leaves call mode too) via call.declined.
  declineCall: (id: string) =>
    request<{ session: SessionResult['session'] }>(`/v1/sessions/${id}/call/decline`, {
      method: 'POST',
    }),
  // Listener grants / revokes a standing "call me anytime" permission for the
  // seeker. Broadcasts a call.grant event so the seeker's Call button appears
  // (granted:true) or hides (granted:false).
  grantCall: (id: string, granted: boolean) =>
    request<void>(`/v1/sessions/${id}/call/grant`, {
      method: 'POST',
      body: { granted },
    }),
  // Leave the chat WITHOUT ending the thread: the server posts a "left" system
  // line to the peer and marks presence offline. Best-effort (fire-and-forget on
  // exit); the thread stays open so either party can return and message.
  leaveChat: (id: string) =>
    request<void>(`/v1/sessions/${id}/leave`, { method: 'POST' }),
  submitFeedback: (
    sessionId: string,
    body: { sentiment: 'up' | 'down'; would_reconnect: boolean; tags?: string[] },
  ) =>
    request<void>(`/v1/sessions/${sessionId}/feedback`, {
      method: 'POST',
      body,
    }),
  connections: () => request<{ connections: Connection[] }>('/v1/connections'),

  // --- listener payout details (UPI) ---
  getPayout: () =>
    request<{ method: string; upi_id?: string; bank_name?: string; cadence: string; verified: boolean; set: boolean }>(
      '/v1/me/payout',
    ),
  setPayoutUPI: (upiId: string) =>
    request<{ saved: boolean }>('/v1/me/payout', { method: 'POST', body: { upi_id: upiId } }),
  setPayoutCadence: (cadence: 'weekly' | 'instant') =>
    request<{ cadence: string }>('/v1/me/payout/cadence', { method: 'POST', body: { cadence } }),
  withdraw: () =>
    request<{ withdrawn_paise: number; status: string }>('/v1/me/payout/withdraw', { method: 'POST' }),

  // --- safety: report + block ---
  report: (body: { session_id: string; reason: string; details?: string; block?: boolean }) =>
    request<{ id: string; message: string }>('/v1/reports', { method: 'POST', body }),
  blockUser: (accountId: string) =>
    request<{ blocked: boolean }>('/v1/blocks', { method: 'POST', body: { account_id: accountId } }),
  unblockUser: (accountId: string) =>
    request<{ blocked: boolean }>(`/v1/blocks/${accountId}`, { method: 'DELETE' }),

  // --- scheduling (talk later) ---
  proposeSchedule: (body: {
    with_account_id: string;
    as_role: 'seeker' | 'listener';
    scheduled_at: string; // ISO
    mode: SessionMode;
  }) => request<{ id: string; status: string; scheduled_at: string }>('/v1/schedules', { method: 'POST', body }),
  acceptSchedule: (id: string) =>
    request<{ status: string }>(`/v1/schedules/${id}/accept`, { method: 'POST' }),
  cancelSchedule: (id: string) =>
    request<{ status: string }>(`/v1/schedules/${id}/cancel`, { method: 'POST' }),
  schedules: () => request<{ schedules: ScheduledSession[] }>('/v1/schedules'),

  // --- AI companion (speech-to-speech fallback) ---
  aiConfig: () => request<{ enabled: boolean; rate_paise_per_min: number }>('/v1/ai/config'),
  // Passing a conversationId you own RESUMES that thread (same transcript);
  // omit it for a fresh conversation. `resumed` reports which happened.
  aiStart: (persona?: string, language?: string, conversationId?: string) =>
    request<{ session_id: string; conversation_id: string; resumed: boolean; rate_paise_per_min: number }>(
      '/v1/ai/start',
      { method: 'POST', body: { persona, language, conversation_id: conversationId } },
    ),
  // On a minute the wallet cannot cover (zero balance), tick returns
  // `paused:true` + the resumable `conversation_id` and ends the session
  // server-side with a resume marker (rather than 402-ing).
  aiTick: (sessionId: string, minuteIndex: number) =>
    request<{
      session_id: string;
      conversation_id?: string;
      minute_index: number;
      charged_paise: number;
      balance_paise: number;
      continue: boolean;
      paused?: boolean;
    }>(`/v1/ai/${sessionId}/tick`, { method: 'POST', body: { minute_index: minuteIndex } }),
  aiStop: (sessionId: string) => request<{ status: string }>(`/v1/ai/${sessionId}/stop`, { method: 'POST' }),

  // --- wallet ---
  wallet: () => request<{ balance_paise: number }>('/v1/wallet'),
  // Create a Razorpay order; returns a hosted checkout URL the app opens in an
  // in-app browser. Wallet is credited server-side via the signed webhook.
  createOrder: (amountPaise: number) =>
    request<{ order_id: string; key_id: string; amount: number; currency: string; checkout_url: string }>(
      '/v1/wallet/order',
      { method: 'POST', body: { amount_paise: amountPaise } },
    ),
  // Dev-only top-up (no real payment) — replaced by Razorpay in production.
  devTopup: (amountPaise: number) =>
    request<{ balance_paise: number }>('/v1/wallet/dev-topup', {
      method: 'POST',
      body: { amount_paise: amountPaise },
    }),
  earnings: () =>
    request<{
      balance_paise: number;
      lifetime_earned_paise: number;
      total_sessions: number;
      ghost_count: number;
      rating: number;
    }>('/v1/listener/earnings'),

  // --- account ---
  // Permanently deletes the account and anonymises all PII. Required by
  // App Store Guideline 5.1.1(v) for any app with account creation.
  deleteAccount: () =>
    request<{ status: string }>('/v1/me', { method: 'DELETE' }),

  // --- waitlist ---
  waitlistStatus: () =>
    request<{ enabled: boolean; joined: boolean; admitted: boolean; position: number }>(
      '/v1/waitlist/status',
    ),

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
