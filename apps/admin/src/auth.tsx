import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { Navigate, useLocation } from 'react-router-dom';
import { clearSession, getToken, getUsername, setSession, setUnauthorizedHandler } from './api';

interface AuthState {
  username: string | null;
  authed: boolean;
  signIn: (token: string, username: string) => void;
  signOut: () => void;
}

const AuthCtx = createContext<AuthState | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [username, setUsername] = useState<string | null>(getUsername());
  const [authed, setAuthed] = useState<boolean>(!!getToken());

  const signIn = useCallback((token: string, name: string) => {
    setSession(token, name);
    setUsername(name);
    setAuthed(true);
  }, []);

  const signOut = useCallback(() => {
    clearSession();
    setUsername(null);
    setAuthed(false);
  }, []);

  // If any request 401s, drop the session so routes redirect to login.
  useEffect(() => {
    setUnauthorizedHandler(() => {
      setUsername(null);
      setAuthed(false);
    });
  }, []);

  const value = useMemo(() => ({ username, authed, signIn, signOut }), [username, authed, signIn, signOut]);
  return <AuthCtx.Provider value={value}>{children}</AuthCtx.Provider>;
}

export function useAuth(): AuthState {
  const ctx = useContext(AuthCtx);
  if (!ctx) throw new Error('useAuth must be used within AuthProvider');
  return ctx;
}

// RequireAuth guards private routes, bouncing unauthenticated users to login.
export function RequireAuth({ children }: { children: React.ReactNode }) {
  const { authed } = useAuth();
  const location = useLocation();
  if (!authed) return <Navigate to="/login" replace state={{ from: location }} />;
  return <>{children}</>;
}
