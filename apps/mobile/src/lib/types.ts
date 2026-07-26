// Shared API types mirroring the Go backend contracts.

// "Role" is now a UI mode, not a locked account type: every account can act as
// both seeker and listener (dual-mode identity).
export type Role = 'seeker' | 'listener';
export type SessionMode = 'chat' | 'call';
export type SessionStatus = 'active' | 'ended';
export type Gender = 'female' | 'male' | 'nonbinary' | 'undisclosed';
// What kind of listener a seeker wants this session. '' / 'any' = no preference
// (unbiased); a specific value is honoured as a hard filter by the matcher.
export type GenderPref = '' | 'any' | 'female' | 'male' | 'nonbinary';

// Account-level identity verification. null = never submitted.
export type VerificationStatus = 'pending' | 'verified' | 'rejected';

export interface Tokens {
  access_token: string;
  refresh_token: string;
}

// A conversation-starter prompt answer on a profile.
export interface Prompt {
  q: string;
  a: string;
}

export interface Account {
  id: string;
  role: Role;
  alias: string;
  gender?: Gender | null;
  onboarded: boolean;
  is_listener: boolean;
  listener_verified: boolean;
  verification_status: VerificationStatus | null;
  // Per-role guideline acceptance (nullable timestamps server-side -> booleans
  // here). Optional so accounts hydrated from an older cache default to false.
  seeker_agreement_accepted?: boolean;
  listener_agreement_accepted?: boolean;
}

export interface Profile {
  alias: string;
  gender?: Gender | null;
  languages: string[];
  topics: string[];
  city?: string | null;
  about?: string | null;
  prompts: Prompt[];
  bio?: string | null;
  onboarded: boolean;
  is_listener: boolean;
  listener_verified: boolean;
}

export interface ProfileUpdate {
  alias?: string;
  gender?: Gender;
  languages: string[];
  topics: string[];
  city?: string | null;
  about?: string | null;
  prompts?: Prompt[];
  onboarded?: boolean;
}

export interface ListenerCard {
  id: string;
  alias: string;
  gender?: Gender | null;
  languages: string[];
  topics: string[];
  about?: string | null;
  prompts: Prompt[];
  bio?: string | null;
  rating: number;
  total_sessions: number;
  verified: boolean;
  available: boolean;
}

export interface Session {
  id: string;
  seeker_id: string;
  listener_id: string;
  mode: SessionMode;
  status: SessionStatus;
  started_at: string;
  ended_at?: string | null;
  duration_sec?: number | null;
  // Standing "let the seeker call anytime" grant. Optional: only present once the
  // server exposes it on the session detail, so the chat can hydrate the toggle /
  // the seeker's call button from the initial load rather than waiting for a live
  // call.grant event.
  call_grant?: boolean;
}

export interface SessionResult {
  session: Session;
  listener_alias: string;
}

// Returned when a seeker starts a search. The seeker then waits on their user
// channel for session.matched (a listener accepted) or match.failed.
export interface MatchRequestResult {
  request_id: string;
  status: string; // 'searching'
}

// A future agreed session (scheduling fallback).
export interface ScheduledSession {
  id: string;
  seeker_id: string;
  listener_id: string;
  proposed_by: string;
  scheduled_at: string; // ISO
  mode: SessionMode;
  status: string; // proposed|accepted|cancelled|fulfilled|no_show
}

// Poll-friendly snapshot of an in-flight search (reliable fallback to realtime).
export interface RequestView {
  status: string; // searching|offered|matched|failed|cancelled
  mode: SessionMode;
  session_id?: string;
  listener_alias?: string;
  // Failure cause when status==='failed' (no_listeners|filtered_empty|timeout).
  // Mirrors the realtime match.failed event so the poll fallback can offer the
  // same "try anyone?" expand prompt on filtered_empty.
  reason?: string;
}

export interface Connection {
  listener_id: string;
  listener_alias: string;
  last_seen: string;
  session_count: number;
  // The existing persistent thread with this listener, if one exists. Non-empty
  // means "open the chat" (reopen the thread like a messaging inbox); empty means
  // there's no live thread, so fall back to re-matching.
  session_id?: string;
  // True when the current user is the LISTENER in this connection (the peer is a
  // seeker they listened to). A listener cannot re-match a seeker, so when this is
  // true and there is no session_id the thread has simply ended (no Reconnect).
  as_listener?: boolean;
}

// A chat entry. Most are normal text bubbles (kind absent / 'text'). A
// 'call_event' is a system chip posted by the server when a voice call
// starts/ends; it renders centered (WhatsApp style) instead of as a bubble. A
// 'system' entry is any other centered system note (e.g. the client-seeded
// greeting, or a "wants to chat" line when a call is declined).
export type MessageKind = 'text' | 'call_event' | 'system';
export type CallEvent = 'call_started' | 'call_ended' | 'call_declined' | 'left';

export interface ChatMessage {
  id: string;
  session_id: string;
  sender_id: string;
  sender_alias: string;
  body: string;
  sent_at: string;
  client_msg_id?: string;
  kind?: MessageKind;
  event?: CallEvent;
  duration_sec?: number;
}

export interface IceServer {
  urls: string[];
  username: string;
  credential: string;
}

export interface CallToken {
  livekit_url: string;
  room: string;
  token: string;
  ice_servers: IceServer[];
  ice_transport_policy: string;
}

export interface ApiError {
  error: { code: string; message: string };
}

// Realtime events published on the session: and user: channels.
export interface SessionTerminatedEvent {
  type: 'session.terminated';
  sessionId: string;
  reason: string; // 'terminate'
  reportedId?: string; // the account whose message triggered it
  categories?: string[];
}

export interface SafetyNoticeEvent {
  type: 'safety.crisis' | 'safety.warning';
  message: string;
}

// Emitted when a listener accepted but never engaged and the session was
// auto-swept: the seeker is refunded and (rematch) nudged to search again.
export interface SessionGhostedEvent {
  type: 'session.ghosted';
  sessionId: string;
  rematch: boolean;
}

export function isSessionGhosted(e: unknown): e is SessionGhostedEvent {
  return typeof e === 'object' && e !== null && (e as { type?: string }).type === 'session.ghosted';
}

export type SessionChannelEvent = ChatMessage | SessionTerminatedEvent;

export function isSessionTerminated(e: unknown): e is SessionTerminatedEvent {
  return typeof e === 'object' && e !== null && (e as { type?: string }).type === 'session.terminated';
}

export function isSafetyNotice(e: unknown): e is SafetyNoticeEvent {
  const t = (e as { type?: string })?.type;
  return t === 'safety.crisis' || t === 'safety.warning';
}

// --- matching dispatch events (on the user: channel) ---

// Offered to a listener: a seeker wants to talk, with context so the listener
// can accept knowing what they're walking into.
export interface SessionOfferedEvent {
  type: 'session.offered';
  requestId: string;
  mode: SessionMode;
  seekerAlias: string;
  topics?: string[];
  genderPref?: string;
  intent?: string;
  expiresInSec: number;
}

// Sent to a seeker once a listener accepts.
export interface SessionMatchedEvent {
  type: 'session.matched';
  sessionId: string;
  mode: SessionMode;
  listenerAlias: string;
}

// Sent to a seeker when no listener could be matched. reason 'filtered_empty'
// means a hard gender filter left no one free, so we can offer to retry without it.
export interface MatchFailedEvent {
  type: 'match.failed';
  requestId: string;
  reason?: string;
}

// Sent to a listener when a pending offer is no longer valid (the seeker
// cancelled, or another listener took it): dismiss the incoming offer card.
export interface OfferRevokedEvent {
  type: 'session.offer_revoked';
  requestId?: string;
}

export function isOfferRevoked(e: unknown): e is OfferRevokedEvent {
  return (e as { type?: string })?.type === 'session.offer_revoked';
}

// Poll response for a listener's pending incoming offer (snake_case REST shape;
// reliable fallback to the realtime session.offered push). Empty when none.
export interface PendingOfferResponse {
  request_id?: string;
  mode?: SessionMode;
  seeker_alias?: string;
  topics?: string[];
  intent?: string;
  gender_pref?: string;
  expires_in_sec?: number;
}

// Published on the session channel when a participant escalates chat -> call.
export interface CallStartedEvent {
  type: 'call.started';
  sessionId: string;
  mode: 'call';
}

export function isCallStarted(e: unknown): e is CallStartedEvent {
  return (e as { type?: string })?.type === 'call.started';
}

// Published on the session channel when a call ends but the thread lives on: both
// parties drop back into the persistent chat and can call again later.
export interface CallEndedEvent {
  type: 'call.ended';
  sessionId: string;
  mode: 'chat';
  durationSec?: number;
}

export function isCallEnded(e: unknown): e is CallEndedEvent {
  return (e as { type?: string })?.type === 'call.ended';
}

// Published on the session channel when the seeker declines the listener's call
// invite ("stay on chat"): BOTH parties drop the call and return to the thread.
export interface CallDeclinedEvent {
  type: 'call.declined';
  sessionId: string;
}

export function isCallDeclined(e: unknown): e is CallDeclinedEvent {
  return (e as { type?: string })?.type === 'call.declined';
}

// Published on the session channel when the listener flips the standing
// "let the seeker call me anytime" grant. granted:true reveals the seeker's Call
// button; granted:false hides it again.
export interface CallGrantEvent {
  type: 'call.grant';
  sessionId: string;
  granted: boolean;
}

export function isCallGrant(e: unknown): e is CallGrantEvent {
  return (e as { type?: string })?.type === 'call.grant';
}

// Peer presence on the session channel. state drives the chat header status line
// (online / offline / busy). lastSeen is an optional ISO timestamp shown as
// "Last seen ..." when the peer is offline.
export interface PresenceEvent {
  type: 'presence';
  state: 'online' | 'offline' | 'busy';
  // The account this presence is for. The session channel is shared, so a client
  // uses this to ignore its own echoed presence and only react to the peer's.
  accountId?: string;
  lastSeen?: string;
}

export function isPresence(e: unknown): e is PresenceEvent {
  return (e as { type?: string })?.type === 'presence';
}

export function isSessionOffered(e: unknown): e is SessionOfferedEvent {
  return (e as { type?: string })?.type === 'session.offered';
}

export function isSessionMatched(e: unknown): e is SessionMatchedEvent {
  return (e as { type?: string })?.type === 'session.matched';
}

export function isMatchFailed(e: unknown): e is MatchFailedEvent {
  return (e as { type?: string })?.type === 'match.failed';
}

// Scheduling events on the user channel.
export interface ScheduleConnectEvent {
  type: 'schedule.connect';
  scheduleId: string;
  seekerId: string;
  listenerId: string;
  mode: SessionMode;
}

export function isScheduleConnect(e: unknown): e is ScheduleConnectEvent {
  return (e as { type?: string })?.type === 'schedule.connect';
}
