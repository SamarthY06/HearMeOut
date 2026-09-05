// Thin typed client for the Hear Me Out admin API.
//
// Default to a relative base so requests go through the Vite dev proxy (dev)
// or a same-origin reverse proxy (prod), avoiding any CORS requirement on the
// Go server. Override with VITE_API_URL only for a direct cross-origin setup.
const BASE = (import.meta.env.VITE_API_URL as string | undefined) ?? '';

// Session token lives in sessionStorage (cleared when the tab closes) rather
// than localStorage, narrowing the window for token theft. In production the
// admin host should sit behind a private reverse proxy / VPN.
const TOKEN_KEY = 'hmo.admin.token';
const USER_KEY = 'hmo.admin.user';

export function getToken(): string | null {
  return sessionStorage.getItem(TOKEN_KEY);
}
export function getUsername(): string | null {
  return sessionStorage.getItem(USER_KEY);
}
export function setSession(token: string, username: string) {
  sessionStorage.setItem(TOKEN_KEY, token);
  sessionStorage.setItem(USER_KEY, username);
}
export function clearSession() {
  sessionStorage.removeItem(TOKEN_KEY);
  sessionStorage.removeItem(USER_KEY);
}

export class ApiError extends Error {
  status: number;
  code: string;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

// onUnauthorized lets the app react to a dead/expired session globally.
let onUnauthorized: (() => void) | null = null;
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

async function req<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(init.headers as Record<string, string>),
  };
  const token = getToken();
  if (token) headers.Authorization = `Bearer ${token}`;
  const res = await fetch(`${BASE}${path}`, { ...init, headers });
  const text = await res.text();
  const data = text ? JSON.parse(text) : {};
  if (!res.ok) {
    const code = data?.error?.code ?? 'error';
    // A 401 on anything other than an auth/login route means the session is gone.
    const isAuthRoute = path.endsWith('/login') || path.includes('/admin/auth/');
    if (res.status === 401 && !isAuthRoute) {
      clearSession();
      onUnauthorized?.();
    }
    throw new ApiError(res.status, code, data?.error?.message ?? `request failed (${res.status})`);
  }
  return data as T;
}

// --- types ---
export interface OnlineUser {
  id: string;
  alias: string;
  gender?: string | null;
}
export interface SessionRow {
  id: string;
  seeker_id: string;
  listener_id: string;
  seeker_alias: string;
  listener_alias: string;
  mode: string;
  status: string;
  intent?: string | null;
  started_at: string;
  ended_at?: string | null;
  duration_sec?: number | null;
  flag_count: number;
}
export interface Message {
  id: string;
  session_id: string;
  sender_id: string;
  sender_alias: string;
  body: string;
  sent_at: string;
}
export interface Flag {
  id: string;
  session_id: string;
  message_id?: string | null;
  sender_alias?: string | null;
  source: string;
  category: string;
  severity: number;
  rule: string;
  snippet: string;
  resolved: boolean;
  created_at: string;
}

export interface Report {
  id: string;
  session_id: string;
  reporter_alias?: string | null;
  reported_id?: string | null;
  reported_alias?: string | null;
  reason: string;
  details: string;
  status: string;
  created_at: string;
}
export interface TranscriptSegment {
  id: string;
  session_id: string;
  speaker_id?: string | null;
  speaker_alias: string;
  speaker_role: string;
  text: string;
  lang?: string | null;
  start_ms?: number | null;
  end_ms?: number | null;
  is_final: boolean;
  created_at: string;
}
export interface Verdict {
  id: string;
  session_id: string;
  message_id?: string | null;
  source: string;
  categories: string[];
  severity: number;
  action: string;
  model: string;
  rationale: string;
  created_at: string;
}
export interface SessionDetail {
  session: SessionRow;
  messages: Message[];
  transcripts: TranscriptSegment[];
  flags: Flag[];
  verdicts: Verdict[];
}
export interface Stats {
  active_sessions: number;
  open_flags: number;
  pending_verifications: number;
  online_listeners: number;
}
export interface Verification {
  account_id: string;
  alias: string;
  gender?: string | null;
  phone?: string | null;
  email?: string | null;
  languages?: string[];
  topics?: string[];
  about?: string | null;
  bio?: string | null;
  is_listener?: boolean;
  status: string;
  selfie_url?: string;
  doc_type?: string;       // 'selfie' | 'video_selfie'
  social_handle?: string | null;
  created_at: string;
}
export interface AuditEntry {
  id: string;
  username: string;
  action: string;
  target: string;
  ip: string;
  created_at: string;
}

export interface LogEntry {
  time: string;
  level: string;
  msg: string;
  err?: string;
}
export interface AdminSettings {
  transcription_enabled: boolean;
}

// A wallet top-up (money in). amount_paise is in paise (÷100 for ₹).
export interface PaymentRow {
  id: string;
  account_id: string;
  alias: string;
  amount_paise: number;
  status: string; // created | paid | failed
  razorpay_order_id: string;
  razorpay_payment_id: string;
  created_at: string;
}

// A listener owed money they haven't requested yet (admin 'earnings owed' view).
export interface EarningOwed {
  listener_id: string;
  alias: string;
  upi_id: string;
  withdrawable_paise: number;
}

// A listener cash-out awaiting a manual UPI transfer by the operator. upi_id is
// unmasked (operator needs it to pay); amount_paise is in paise (÷100 for ₹).
export interface PendingPayout {
  id: string;
  listener_id: string;
  listener_alias: string;
  amount_paise: number;
  upi_id: string;
  kind: string;
  created_at: string;
}
export interface SystemInfo {
  started_at: string;
  uptime_sec: number;
  version: string;
  env: string;
  health: { database: string; redis: string };
  flags: {
    ai_enabled: boolean;
    payments_mode: string; // live | test | disabled
  };
  counters: { active_sessions: number; online_listeners: number };
  recent_errors: LogEntry[];
}

export const api = {
  login: (username: string, password: string, otp?: string) =>
    req<{ token: string; username: string; expires_in: number }>('/v1/admin/login', {
      method: 'POST',
      body: JSON.stringify({ username, password, otp: otp ?? '' }),
    }),
  googleLogin: (idToken: string) =>
    req<{ token: string; username: string; expires_in: number }>('/v1/admin/auth/google', {
      method: 'POST',
      body: JSON.stringify({ id_token: idToken }),
    }),
  stats: () => req<Stats>('/v1/admin/stats'),
  system: () => req<SystemInfo>('/v1/admin/system'),
  online: () => req<{ online: OnlineUser[] }>('/v1/admin/online'),
  sessions: (activeOnly: boolean) =>
    req<{ sessions: SessionRow[] }>(`/v1/admin/sessions${activeOnly ? '?status=active' : ''}`),
  sessionDetail: (id: string) => req<SessionDetail>(`/v1/admin/sessions/${id}`),
  flags: (openOnly: boolean) => req<{ flags: Flag[] }>(`/v1/admin/flags${openOnly ? '?open=true' : ''}`),
  resolveFlag: (id: string) => req<{ status: string }>(`/v1/admin/flags/${id}/resolve`, { method: 'POST' }),
  reports: (openOnly: boolean) => req<{ reports: Report[] }>(`/v1/admin/reports${openOnly ? '?open=true' : ''}`),
  resolveReport: (id: string, status: string, resolution: string) =>
    req<{ status: string }>(`/v1/admin/reports/${id}/resolve`, {
      method: 'POST',
      body: JSON.stringify({ status, resolution }),
    }),
  verifications: () => req<{ verifications: Verification[] }>('/v1/admin/verifications'),
  verifyListener: (id: string) => req<{ status: string }>(`/v1/admin/listeners/${id}/verify`, { method: 'POST' }),
  rejectListener: (id: string) => req<{ status: string }>(`/v1/admin/listeners/${id}/reject`, { method: 'POST' }),
  suspendAccount: (id: string) => req<{ status: string }>(`/v1/admin/accounts/${id}/suspend`, { method: 'POST' }),
  unsuspendAccount: (id: string) => req<{ status: string }>(`/v1/admin/accounts/${id}/unsuspend`, { method: 'POST' }),
  audit: () => req<{ audit: AuditEntry[] }>('/v1/admin/audit'),
  mfaStatus: () => req<{ enabled: boolean }>('/v1/admin/mfa'),
  mfaSetup: () => req<{ secret: string; otpauth_url: string }>('/v1/admin/mfa/setup', { method: 'POST' }),
  mfaEnable: (otp: string) =>
    req<{ enabled: boolean }>('/v1/admin/mfa/enable', { method: 'POST', body: JSON.stringify({ otp }) }),
  mfaDisable: () => req<{ enabled: boolean }>('/v1/admin/mfa/disable', { method: 'POST' }),
  payments: () => req<{ payments: PaymentRow[] }>('/v1/admin/payments'),
  payouts: () => req<{ payouts: PendingPayout[] }>('/v1/admin/payouts'),
  earnings: () => req<{ earnings: EarningOwed[] }>('/v1/admin/earnings'),
  payEarnings: (listenerId: string, reference: string) =>
    req<{ paid_paise: number }>(`/v1/admin/earnings/${listenerId}/paid`, {
      method: 'POST',
      body: JSON.stringify({ reference }),
    }),
  markPayoutPaid: (id: string, reference: string) =>
    req<{ status: string }>(`/v1/admin/payouts/${id}/paid`, {
      method: 'POST',
      body: JSON.stringify({ reference }),
    }),
  refundPayout: (id: string, reason: string) =>
    req<{ status: string }>(`/v1/admin/payouts/${id}/refund`, {
      method: 'POST',
      body: JSON.stringify({ reason }),
    }),
  getSettings: () => req<AdminSettings>('/v1/admin/settings'),
  setTranscription: (enabled: boolean) =>
    req<AdminSettings>('/v1/admin/settings/transcription', {
      method: 'PUT',
      body: JSON.stringify({ enabled }),
    }),
};
