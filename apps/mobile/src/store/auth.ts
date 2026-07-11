import { create } from 'zustand';
import { api, configureAuth } from '@/lib/api';
import * as storage from '@/lib/storage';
import type { Account, Tokens } from '@/lib/types';

const TOKENS_KEY = 'hmo.tokens';
const ACCOUNT_KEY = 'hmo.account';
const AVATAR_KEY = 'hmo.avatar';
// Per-user onboarding choice persisted by (onboard)/path.tsx (START_SIDE_KEY
// there). Cleared on logout so it cannot bleed into the next account.
const START_SIDE_KEY = 'hmo.startSide';

interface AuthState {
  hydrated: boolean;
  account: Account | null;
  tokens: Tokens | null;
  /** Chosen avatar: a mascot id or an uploaded photo uri. Client-persisted. */
  avatar: string | null;
  setAvatar: (v: string) => void;
  hydrate: () => Promise<void>;
  loginWithGoogle: (idToken: string) => Promise<Account>;
  loginWithApple: (identityToken: string) => Promise<Account>;
  loginDev: (email: string) => Promise<Account>;
  refreshAccount: () => Promise<Account | null>;
  setAccount: (a: Account) => void;
  setTokens: (t: Tokens) => void;
  logout: () => Promise<void>;
}

async function persist(key: string, value: unknown) {
  await storage.setItem(key, JSON.stringify(value));
}

export const useAuth = create<AuthState>((set, get) => ({
  hydrated: false,
  account: null,
  tokens: null,
  avatar: null,

  setAvatar: (v) => {
    void storage.setItem(AVATAR_KEY, v);
    set({ avatar: v });
  },

  hydrate: async () => {
    let tRaw: string | null = null;
    let aRaw: string | null = null;
    let av: string | null = null;
    try {
      [tRaw, aRaw, av] = await Promise.all([
        storage.getItem(TOKENS_KEY),
        storage.getItem(ACCOUNT_KEY),
        storage.getItem(AVATAR_KEY),
      ]);
    } catch {
      // Storage unavailable; fall through and start from a clean session.
    }

    // Parse tokens and account independently: a corrupt account cache must not
    // discard otherwise-valid tokens (which would log the user out).
    let tokens: Tokens | null = null;
    try {
      tokens = tRaw ? (JSON.parse(tRaw) as Tokens) : null;
    } catch {
      tokens = null;
    }

    let account: Account | null = null;
    try {
      account = aRaw ? (JSON.parse(aRaw) as Account) : null;
    } catch {
      // Keep the valid tokens; leave account null so the app re-fetches /me.
      account = null;
    }

    set({ tokens, account, avatar: av ?? null, hydrated: true });

    // Non-blocking cold-start reconcile: render from cache immediately (above),
    // then refresh the account from /me in the background. refreshAccount only
    // set()s on success and preserves the cached account on failure, so this
    // updates the reactive route guards without a redirect flash.
    if (tokens) void get().refreshAccount();
  },

  loginWithGoogle: async (idToken) => {
    const { account, tokens } = await api.googleSignIn(idToken);
    // Clear any previous user's avatar so it cannot carry into this session.
    await Promise.all([
      persist(TOKENS_KEY, tokens),
      persist(ACCOUNT_KEY, account),
      storage.deleteItem(AVATAR_KEY),
    ]);
    set({ account, tokens, avatar: null });
    return account;
  },

  loginWithApple: async (identityToken) => {
    const { account, tokens } = await api.appleSignIn(identityToken);
    // Clear any previous user's avatar so it cannot carry into this session.
    await Promise.all([
      persist(TOKENS_KEY, tokens),
      persist(ACCOUNT_KEY, account),
      storage.deleteItem(AVATAR_KEY),
    ]);
    set({ account, tokens, avatar: null });
    return account;
  },

  loginDev: async (email) => {
    const { account, tokens } = await api.devLogin(email);
    // Clear any previous user's avatar so it cannot carry into this session.
    await Promise.all([
      persist(TOKENS_KEY, tokens),
      persist(ACCOUNT_KEY, account),
      storage.deleteItem(AVATAR_KEY),
    ]);
    set({ account, tokens, avatar: null });
    return account;
  },

  // Re-fetch the account (onboarded/listener flags change as the user sets up).
  refreshAccount: async () => {
    try {
      const { account } = await api.me();
      void persist(ACCOUNT_KEY, account);
      set({ account });
      return account;
    } catch {
      return get().account;
    }
  },

  setAccount: (a) => {
    void persist(ACCOUNT_KEY, a);
    set({ account: a });
  },

  setTokens: (t) => {
    void persist(TOKENS_KEY, t);
    set({ tokens: t });
  },

  logout: async () => {
    // Clear every per-user persisted key so the next account on this device
    // starts clean (avatar/mascot + onboarding start-side, not just tokens).
    await Promise.all([
      storage.deleteItem(TOKENS_KEY),
      storage.deleteItem(ACCOUNT_KEY),
      storage.deleteItem(AVATAR_KEY),
      storage.deleteItem(START_SIDE_KEY),
    ]);
    set({ account: null, tokens: null, avatar: null });
  },
}));

// Bridge the API client to the store for auth headers + transparent refresh.
configureAuth({
  getTokens: () => useAuth.getState().tokens,
  setTokens: (t) => useAuth.getState().setTokens(t),
  onAuthExpired: () => {
    void useAuth.getState().logout();
  },
});
