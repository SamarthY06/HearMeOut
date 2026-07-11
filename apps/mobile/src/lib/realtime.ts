import { Centrifuge, type PublicationContext, type Subscription } from 'centrifuge';
import { api } from './api';
import { config } from './config';

/**
 * Thin wrapper over centrifuge-js: connection + subscription tokens are minted
 * by our backend (M3 contract), with getToken callbacks for transparent renew.
 */
type Listener = (data: unknown) => void;

interface ChannelEntry {
  sub: Subscription;
  listeners: Set<Listener>;
}

export class RealtimeClient {
  private centrifuge: Centrifuge | null = null;
  // One centrifuge Subscription per channel, fanning out to N listeners. This
  // matters because several screens legitimately listen on the SAME channel at
  // once (e.g. multiple mount `user:${myId}` for matching, schedule-connect,
  // offers and in-session safety events). A first-wins map would silently drop
  // all but one callback (a mid-session safety.crisis push could be swallowed),
  // and a single screen's unsubscribe would tear down the channel out from
  // under the others.
  private channels = new Map<string, ChannelEntry>();

  async connect(): Promise<void> {
    if (this.centrifuge) return;
    const { token } = await api.rtToken();
    const centrifuge = new Centrifuge(config.centrifugoUrl, {
      token,
      getToken: async () => (await api.rtToken()).token,
    });
    this.centrifuge = centrifuge;
    centrifuge.connect();
  }

  /**
   * Subscribe to a channel. Multiple callers may subscribe to the same channel;
   * every listener receives every publication. Returns a disposer that removes
   * ONLY this listener; the underlying centrifuge subscription is torn down only
   * when the last listener leaves. Always call the returned disposer in cleanup
   * (do not assume you are the only listener on the channel).
   */
  subscribe(channel: string, onMessage: Listener): () => void {
    if (!this.centrifuge) throw new Error('realtime: not connected');

    let entry = this.channels.get(channel);
    if (!entry) {
      const sub = this.centrifuge.newSubscription(channel, {
        getToken: async () => (await api.rtSubscribe(channel)).token,
      });
      const created: ChannelEntry = { sub, listeners: new Set() };
      // Snapshot the listener set per publication so a listener disposing during
      // dispatch cannot mutate the set we are iterating.
      sub.on('publication', (ctx: PublicationContext) => {
        for (const fn of [...created.listeners]) fn(ctx.data);
      });
      sub.subscribe();
      this.channels.set(channel, created);
      entry = created;
    }
    entry.listeners.add(onMessage);

    let disposed = false;
    return () => {
      if (disposed) return;
      disposed = true;
      const e = this.channels.get(channel);
      if (!e) return;
      e.listeners.delete(onMessage);
      if (e.listeners.size === 0) {
        e.sub.unsubscribe();
        this.centrifuge?.removeSubscription(e.sub);
        this.channels.delete(channel);
      }
    };
  }

  disconnect(): void {
    this.channels.forEach((e) => e.sub.unsubscribe());
    this.channels.clear();
    this.centrifuge?.disconnect();
    this.centrifuge = null;
  }
}

export const realtime = new RealtimeClient();
