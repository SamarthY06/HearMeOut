import { useState } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router-dom';
import { api, ApiError } from '../api';
import { useAuth } from '../auth';

export function Login() {
  const { signIn, authed } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const from = (location.state as { from?: { pathname: string } })?.from?.pathname ?? '/';

  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [otp, setOtp] = useState('');
  const [needMFA, setNeedMFA] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  if (authed) {
    return <Navigate to={from} replace />;
  }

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

  return (
    <div className="auth">
      <form className="auth-card" onSubmit={submit}>
        <div className="auth-brand">Hear Me Out</div>
        <div className="auth-sub">Operator &amp; Safety Console</div>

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
        {needMFA ? (
          <button
            type="button"
            className="ghost block"
            onClick={() => {
              setNeedMFA(false);
              setOtp('');
              setError('');
            }}
          >
            Back
          </button>
        ) : null}
      </form>
      <p className="auth-foot muted">Access is logged. Unauthorized use is prohibited.</p>
    </div>
  );
}
