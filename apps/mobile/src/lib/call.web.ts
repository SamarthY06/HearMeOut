import { Room, RoomEvent } from 'livekit-client';
import type { CallToken } from './types';

interface CallCallbacks {
  onConnected?: () => void;
  onDisconnected?: () => void;
  onRemoteJoined?: () => void;
  onReconnecting?: () => void;
  onReconnected?: () => void;
}

/**
 * Web variant of the call manager. Browsers expose WebRTC natively, so we use
 * livekit-client directly without the native AudioSession. Used for the web
 * build and UI testing; native devices use call.ts.
 */
export class CallManager {
  private room: Room | null = null;

  // sessionId is accepted for signature parity with the native manager (which
  // uses it to report call-stats); the web build is UI-testing only, so it is
  // unused here.
  async start(token: CallToken, cb: CallCallbacks = {}, _sessionId?: string): Promise<void> {
    const room = new Room();
    this.room = room;

    room
      .on(RoomEvent.Connected, () => cb.onConnected?.())
      .on(RoomEvent.Disconnected, () => cb.onDisconnected?.())
      .on(RoomEvent.Reconnecting, () => cb.onReconnecting?.())
      .on(RoomEvent.Reconnected, () => cb.onReconnected?.())
      .on(RoomEvent.ParticipantConnected, () => cb.onRemoteJoined?.());

    await room.connect(token.livekit_url, token.token, {
      rtcConfig: {
        iceServers: token.ice_servers.map((s) => ({
          urls: s.urls,
          username: s.username,
          credential: s.credential,
        })),
        iceTransportPolicy: 'relay',
      },
    });
    await room.localParticipant.setMicrophoneEnabled(true);
  }

  async setMuted(muted: boolean): Promise<void> {
    await this.room?.localParticipant.setMicrophoneEnabled(!muted);
  }

  async stop(): Promise<void> {
    await this.room?.disconnect();
    this.room = null;
  }

  isActive(): boolean {
    return this.room !== null;
  }
}

export const callManager = new CallManager();
