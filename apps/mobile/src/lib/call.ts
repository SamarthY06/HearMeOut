import { AudioSession } from '@livekit/react-native';
import { Room, RoomEvent } from 'livekit-client';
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

/**
 * Audio-only call manager over LiveKit. ICE is forced to relay (TURN only) so
 * peers never exchange real IPs - the anonymity guarantee from M4/M5.
 */
export class CallManager {
  private room: Room | null = null;

  async start(token: CallToken, cb: CallCallbacks = {}): Promise<void> {
    await AudioSession.startAudioSession();

    const room = new Room();
    this.room = room;

    room
      .on(RoomEvent.Connected, () => cb.onConnected?.())
      .on(RoomEvent.Disconnected, () => cb.onDisconnected?.())
      .on(RoomEvent.Reconnecting, () => cb.onReconnecting?.())
      .on(RoomEvent.Reconnected, () => cb.onReconnected?.())
      .on(RoomEvent.ParticipantConnected, () => cb.onRemoteJoined?.())
      .on(RoomEvent.ParticipantDisconnected, () => cb.onRemoteLeft?.());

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
    // anyone already in the room.
    if (room.remoteParticipants && room.remoteParticipants.size > 0) {
      cb.onRemoteJoined?.();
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

  async setMuted(muted: boolean): Promise<void> {
    await this.room?.localParticipant.setMicrophoneEnabled(!muted);
  }

  async stop(): Promise<void> {
    await this.room?.disconnect();
    this.room = null;
    await AudioSession.stopAudioSession();
  }

  isActive(): boolean {
    return this.room !== null;
  }
}

export const callManager = new CallManager();
