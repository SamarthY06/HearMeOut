import { Centrifuge, type PublicationContext, type Subscription } from 'centrifuge';
import { api } from './api';
import { config } from './config';

/**
 * Thin wrapper over centrifuge-js: connection + subscription tokens are minted
 * by our backend (M3 contract), with getToken callbacks for transparent renew.
 */
export class RealtimeClient {
  private centrifuge: Centrifuge | null = null;
  private subs = new Map<string, Subscription>();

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

  subscribe(channel: string, onMessage: (data: unknown) => void): void {
    if (!this.centrifuge) throw new Error('realtime: not connected');
    if (this.subs.has(channel)) return;

    const sub = this.centrifuge.newSubscription(channel, {
      getToken: async () => (await api.rtSubscribe(channel)).token,
    });
    sub.on('publication', (ctx: PublicationContext) => onMessage(ctx.data));
    sub.subscribe();
    this.subs.set(channel, sub);
  }

  unsubscribe(channel: string): void {
    const sub = this.subs.get(channel);
    if (sub) {
      sub.unsubscribe();
      this.centrifuge?.removeSubscription(sub);
      this.subs.delete(channel);
    }
  }

  disconnect(): void {
    this.subs.forEach((sub) => sub.unsubscribe());
    this.subs.clear();
    this.centrifuge?.disconnect();
    this.centrifuge = null;
  }
}

export const realtime = new RealtimeClient();
