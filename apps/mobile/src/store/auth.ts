import { create } from 'zustand';
import { api, configureAuth } from '@/lib/api';
import * as storage from '@/lib/storage';
import type { Account, Tokens } from '@/lib/types';

const TOKENS_KEY = 'hmo.tokens';
const ACCOUNT_KEY = 'hmo.account';
const AVATAR_KEY = 'hmo.avatar';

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
    try {
      const [tRaw, aRaw, av] = await Promise.all([
        storage.getItem(TOKENS_KEY),
        storage.getItem(ACCOUNT_KEY),
        storage.getItem(AVATAR_KEY),
      ]);
      set({
        tokens: tRaw ? (JSON.parse(tRaw) as Tokens) : null,
        account: aRaw ? (JSON.parse(aRaw) as Account) : null,
        avatar: av ?? null,
        hydrated: true,
      });
    } catch {
      set({ hydrated: true });
    }
  },

  loginWithGoogle: async (idToken) => {
    const { account, tokens } = await api.googleSignIn(idToken);
    await Promise.all([persist(TOKENS_KEY, tokens), persist(ACCOUNT_KEY, account)]);
    set({ account, tokens });
    return account;
  },

  loginWithApple: async (identityToken) => {
    const { account, tokens } = await api.appleSignIn(identityToken);
    await Promise.all([persist(TOKENS_KEY, tokens), persist(ACCOUNT_KEY, account)]);
    set({ account, tokens });
    return account;
  },

  loginDev: async (email) => {
    const { account, tokens } = await api.devLogin(email);
    await Promise.all([persist(TOKENS_KEY, tokens), persist(ACCOUNT_KEY, account)]);
    set({ account, tokens });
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
    await Promise.all([
      storage.deleteItem(TOKENS_KEY),
      storage.deleteItem(ACCOUNT_KEY),
    ]);
    set({ account: null, tokens: null });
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
