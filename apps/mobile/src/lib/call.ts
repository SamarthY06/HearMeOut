import { AudioSession } from '@livekit/react-native';
import { Room, RoomEvent } from 'livekit-client';
import { api } from './api';
import {
  startCallForegroundService,
  stopCallForegroundService,
} from './foregroundCall';
import type { CallToken } from './types';

interface CallCallbacks {
  onConnected?: () => void;
  onDisconnected?: () => void;
  onRemoteJoined?: () => void;
  onRemoteLeft?: () => void;
  onReconnecting?: () => void;
  onReconnected?: () => void;
  onMicFailed?: (error: unknown) => void;
}

// How often we report the live call as connected. The server uses the SEEKER's
// "ice_state: connected" report to mark the listener as engaged, which cancels
// the 45s no-response ghost sweep. Without this heartbeat every real human call
// is torn down ~45s in as a "ghost" (see call-stats engagement gate server-side).
const STATS_HEARTBEAT_MS = 15000;

/**
 * Audio-only call manager over LiveKit. ICE is forced to relay (TURN only) so
 * peers never exchange real IPs - the anonymity guarantee from M4/M5.
 */
export class CallManager {
  private room: Room | null = null;
  private sessionId: string | null = null;
  private statsTimer: ReturnType<typeof setInterval> | null = null;

  async start(token: CallToken, cb: CallCallbacks = {}, sessionId?: string): Promise<void> {
    await AudioSession.startAudioSession();
    // Hold a foreground service for the whole call so backgrounding the app
    // doesn't suspend the process and drop the connection (Android). Started
    // while the app is foregrounded (the user just tapped join/call), as Android
    // requires. No-op on iOS.
    await startCallForegroundService();

    const room = new Room();
    this.room = room;
    this.sessionId = sessionId ?? null;

    room
      .on(RoomEvent.Connected, () => {
        cb.onConnected?.();
        void this.reportConnected();
      })
      .on(RoomEvent.Disconnected, () => cb.onDisconnected?.())
      .on(RoomEvent.Reconnecting, () => cb.onReconnecting?.())
      .on(RoomEvent.Reconnected, () => {
        cb.onReconnected?.();
        void this.reportConnected();
      })
      .on(RoomEvent.ParticipantConnected, () => {
        cb.onRemoteJoined?.();
        void this.reportConnected();
      })
      .on(RoomEvent.ParticipantDisconnected, () => cb.onRemoteLeft?.());

    // Backstop heartbeat: even if a single report is dropped by a network blip,
    // a later one lands before the 45s ghost window closes.
    this.statsTimer = setInterval(() => {
      void this.reportConnected();
    }, STATS_HEARTBEAT_MS);

    // The server chooses the policy per environment: "relay" + our TURN in prod
    // (anonymity), or "all" with the provider's own ICE in dev / LiveKit Cloud.
    const iceServers = (token.ice_servers ?? []).map((s) => ({
      urls: s.urls,
      username: s.username,
      credential: s.credential,
    }));
    const policy: 'all' | 'relay' = token.ice_transport_policy === 'all' ? 'all' : 'relay';
    await room.connect(token.livekit_url, token.token, {
      rtcConfig: {
        iceTransportPolicy: policy,
        ...(iceServers.length > 0 ? { iceServers } : {}),
      },
    });
    // A peer who joined before us won't fire ParticipantConnected, so surface
    // anyone already in the room (and report engagement right away).
    if (room.remoteParticipants && room.remoteParticipants.size > 0) {
      cb.onRemoteJoined?.();
      void this.reportConnected();
    }
    // Enabling the mic can fail (permission denied, no audio hardware e.g. on a
    // simulator). That must NOT end the call: the user can still HEAR the other
    // person. Surface it via onMicFailed so the UI can prompt to fix the mic.
    try {
      await room.localParticipant.setMicrophoneEnabled(true);
    } catch (e) {
      cb.onMicFailed?.(e);
    }
  }

  // Report the call as live so the server marks engagement (cancels the ghost
  // sweep) and gets a health signal. Only fires once a remote peer is actually
  // in the room, so we never certify "connected" before the other side shows up.
  // The server only trusts the SEEKER's report for engagement, so posting from
  // the listener side too is harmless. Best-effort: a failure just retries on the
  // next heartbeat.
  private async reportConnected(): Promise<void> {
    const room = this.room;
    if (!room || !this.sessionId) return;
    if (!room.remoteParticipants || room.remoteParticipants.size === 0) return;
    try {
      await api.callStats(this.sessionId, { ice_state: 'connected' });
    } catch {
      /* best-effort; the heartbeat will retry */
    }
  }

  async setMuted(muted: boolean): Promise<void> {
    await this.room?.localParticipant.setMicrophoneEnabled(!muted);
  }

  // Retry enabling the mic after the user granted permission from the in-app
  // prompt (the first attempt in start() failed because it was denied). Resolves
  // true if the mic is now live, false otherwise, so the UI can un-mute only on
  // real success. Never throws.
  async retryMic(): Promise<boolean> {
    const room = this.room;
    if (!room) return false;
    try {
      await room.localParticipant.setMicrophoneEnabled(true);
      return true;
    } catch {
      return false;
    }
  }

  async stop(): Promise<void> {
    if (this.statsTimer) {
      clearInterval(this.statsTimer);
      this.statsTimer = null;
    }
    this.sessionId = null;
    await this.room?.disconnect();
    this.room = null;
    await AudioSession.stopAudioSession();
    // Release the foreground service + dismiss the ongoing notification.
    await stopCallForegroundService();
  }

  isActive(): boolean {
    return this.room !== null;
  }
}

export const callManager = new CallManager();
