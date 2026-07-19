import { create } from 'zustand';
import { api } from '@/lib/api';

/**
 * Single source of truth for a listener's go-online state. The go-online toggle
 * (home.tsx) flips this, and the global ListenerOfferHost reads it to decide
 * whether to subscribe/poll/heartbeat for incoming offers. Keeping it in a store
 * (rather than local component state) is what lets the offer machinery run on
 * ANY screen instead of only while the Listen tab is mounted.
 */
interface ListenerPresenceState {
  online: boolean;
  setOnline: (v: boolean) => void;
  /** Pull the real online state from the server (only meaningful for a verified
   *  listener). Failures keep the offline default. */
  hydrate: () => Promise<void>;
}

export const useListenerPresence = create<ListenerPresenceState>((set) => ({
  online: false,
  setOnline: (v) => set({ online: v }),
  hydrate: async () => {
    try {
      const r = await api.getAvailability();
      set({ online: r.available });
    } catch {
      // Endpoint unavailable / not a listener: keep the offline default.
    }
  },
}));
