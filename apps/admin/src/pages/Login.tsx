import { useEffect, useRef, useState } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router-dom';
import { api, ApiError } from '../api';
import { useAuth } from '../auth';

const GIS_SRC = 'https://accounts.google.com/gsi/client';
const GOOGLE_CLIENT_ID = import.meta.env.VITE_GOOGLE_WEB_CLIENT_ID ?? '';

// Load the Google Identity Services client script once, shared across mounts.
let gisPromise: Promise<void> | null = null;
function loadGis(): Promise<void> {
  if (window.google?.accounts?.id) return Promise.resolve();
  if (gisPromise) return gisPromise;
  gisPromise = new Promise<void>((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>(`script[src="${GIS_SRC}"]`);
    if (existing) {
      existing.addEventListener('load', () => resolve());
      existing.addEventListener('error', () => reject(new Error('Failed to load Google sign-in')));
      return;
    }
    const script = document.createElement('script');
    script.src = GIS_SRC;
    script.async = true;
    script.defer = true;
    script.onload = () => resolve();
    script.onerror = () => reject(new Error('Failed to load Google sign-in'));
    document.head.appendChild(script);
  });
  return gisPromise;
}

export function Login() {
  const { signIn, authed } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const from = (location.state as { from?: { pathname: string } })?.from?.pathname ?? '/';

  // Primary sign-in is Google. The username/password + MFA form is a hidden
  // break-glass: revealed only via the "Recovery access" link, so that a Google
  // OAuth or allowlist misconfiguration can never lock an operator out for good.
  const [recovery, setRecovery] = useState(false);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [otp, setOtp] = useState('');
  const [needMFA, setNeedMFA] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const googleBtnRef = useRef<HTMLDivElement | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      const res = await api.login(username, password, needMFA ? otp : undefined);
      signIn(res.token, res.username);
      navigate(from, { replace: true });
    } catch (err) {
      if (err instanceof ApiError && err.code === 'mfa_required') {
        setNeedMFA(true);
        setError('Two-factor is enabled. Enter your authenticator code.');
      } else {
        setError(err instanceof ApiError ? err.message : 'Login failed');
      }
    } finally {
      setBusy(false);
    }
  };

  // Wire up the official Google button once the GIS script is ready. Skipped
  // while the recovery form is open.
  useEffect(() => {
    if (authed || recovery || !GOOGLE_CLIENT_ID) return;
    let cancelled = false;

    const handleCredential = async (response: GoogleCredentialResponse) => {
      setBusy(true);
      setError('');
      try {
        const res = await api.googleLogin(response.credential);
        signIn(res.token, res.username);
        navigate(from, { replace: true });
      } catch (err) {
        if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
          setError('This Google account is not authorized for the console.');
        } else {
          setError(err instanceof ApiError ? err.message : 'Google sign-in failed');
        }
      } finally {
        setBusy(false);
      }
    };

    loadGis()
      .then(() => {
        if (cancelled || !googleBtnRef.current || !window.google) return;
        window.google.accounts.id.initialize({
          client_id: GOOGLE_CLIENT_ID,
          callback: handleCredential,
        });
        googleBtnRef.current.innerHTML = '';
        window.google.accounts.id.renderButton(googleBtnRef.current, {
          type: 'standard',
          theme: 'outline',
          size: 'large',
          text: 'continue_with',
          shape: 'rectangular',
          width: 284,
          logo_alignment: 'center',
        });
      })
      .catch(() => {
        if (!cancelled) setError('Could not load Google sign-in. Try recovery access below.');
      });

    return () => {
      cancelled = true;
    };
  }, [authed, recovery, from, navigate, signIn]);

  if (authed) {
    return <Navigate to={from} replace />;
  }

  // Default view: Google sign-in only.
  if (!recovery) {
    return (
      <div className="auth">
        <div className="auth-card">
          <div className="auth-brand">Hear Me Out</div>
          <div className="auth-sub">Operator &amp; Safety Console</div>

          {GOOGLE_CLIENT_ID ? (
            <>
              <p className="auth-lead muted">Sign in with your authorized Google account.</p>
              <div className="google-btn" ref={googleBtnRef} />
            </>
          ) : (
            <div className="error">Google sign-in is not configured.</div>
          )}

          {error ? <div className="error">{error}</div> : null}

          <button
            type="button"
            className="link-quiet"
            onClick={() => {
              setError('');
              setRecovery(true);
            }}
          >
            Recovery access
          </button>
        </div>
        <p className="auth-foot muted">Access is logged. Unauthorized use is prohibited.</p>
      </div>
    );
  }

  // Break-glass view: username + password (+ MFA). Hidden unless explicitly opened.
  return (
    <div className="auth">
      <form className="auth-card" onSubmit={submit}>
        <div className="auth-brand">Hear Me Out</div>
        <div className="auth-sub">Recovery sign-in</div>

        {!needMFA ? (
          <>
            <label className="field">
              <span>Username</span>
              <input value={username} onChange={(e) => setUsername(e.target.value)} autoFocus autoComplete="username" />
            </label>
            <label className="field">
              <span>Password</span>
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete="current-password"
              />
            </label>
          </>
        ) : (
          <label className="field">
            <span>Authenticator code</span>
            <input
              value={otp}
              onChange={(e) => setOtp(e.target.value.replace(/\D/g, '').slice(0, 6))}
              inputMode="numeric"
              placeholder="123456"
              autoFocus
            />
          </label>
        )}

        {error ? <div className={needMFA ? 'hint' : 'error'}>{error}</div> : null}
        <button className="primary block" disabled={busy}>
          {busy ? 'Signing in...' : needMFA ? 'Verify' : 'Sign in'}
        </button>
        <button
          type="button"
          className="ghost block"
          onClick={() => {
            if (needMFA) {
              setNeedMFA(false);
              setOtp('');
            } else {
              setRecovery(false);
            }
            setError('');
          }}
        >
          Back
        </button>
      </form>
      <p className="auth-foot muted">Access is logged. Unauthorized use is prohibited.</p>
    </div>
  );
}
