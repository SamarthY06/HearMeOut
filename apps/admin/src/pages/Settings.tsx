import { useState } from 'react';
import { api, ApiError } from '../api';
import { useAsync } from '../lib/hooks';
import { ErrorBox, Spinner } from '../components/ui';

export function Settings() {
  const status = useAsync(() => api.mfaStatus(), []);
  const [setup, setSetup] = useState<{ secret: string; otpauth_url: string } | null>(null);
  const [otp, setOtp] = useState('');
  const [msg, setMsg] = useState('');
  const [busy, setBusy] = useState(false);

  const beginSetup = async () => {
    setMsg('');
    setBusy(true);
    try {
      setSetup(await api.mfaSetup());
    } catch (e) {
      setMsg(e instanceof ApiError ? e.message : 'Could not start setup');
    } finally {
      setBusy(false);
    }
  };

  const enable = async (e: React.FormEvent) => {
    e.preventDefault();
    setMsg('');
    setBusy(true);
    try {
      await api.mfaEnable(otp);
      setSetup(null);
      setOtp('');
      setMsg('Two-factor authentication enabled.');
      status.reload();
    } catch (err) {
      setMsg(err instanceof ApiError ? err.message : 'Could not enable');
    } finally {
      setBusy(false);
    }
  };

  const disable = async () => {
    setMsg('');
    setBusy(true);
    try {
      await api.mfaDisable();
      setMsg('Two-factor authentication disabled.');
      status.reload();
    } catch (e) {
      setMsg(e instanceof ApiError ? e.message : 'Could not disable');
    } finally {
      setBusy(false);
    }
  };

  const enabled = status.data?.enabled;

  return (
    <div className="page narrow">
      <header className="page-head">
        <h1>Security</h1>
      </header>

      <section className="card">
        <div className="card-head">
          <h2>Two-factor authentication</h2>
          {status.loading ? null : (
            <span className={enabled ? 'status verified' : 'status pending'}>{enabled ? 'enabled' : 'disabled'}</span>
          )}
        </div>

        {status.loading ? <Spinner /> : null}
        {status.error ? <ErrorBox message={status.error} /> : null}

        <p className="muted">
          Protect this console with a time-based one-time passcode (TOTP) from Google Authenticator, Authy, or 1Password. Required
          for every login once enabled.
        </p>

        {!enabled && !setup ? (
          <button className="primary" disabled={busy} onClick={beginSetup}>
            Set up two-factor
          </button>
        ) : null}

        {!enabled && setup ? (
          <form className="mfa-setup" onSubmit={enable}>
            <p>1. In your authenticator app, add an account and enter this key:</p>
            <code className="secret">{setup.secret}</code>
            <p className="muted small">
              Or paste this URI: <span className="mono">{setup.otpauth_url}</span>
            </p>
            <p>2. Enter the 6-digit code it shows to confirm:</p>
            <input
              value={otp}
              onChange={(e) => setOtp(e.target.value.replace(/\D/g, '').slice(0, 6))}
              inputMode="numeric"
              placeholder="123456"
            />
            <div className="head-actions">
              <button className="primary" disabled={busy || otp.length !== 6}>
                Enable
              </button>
              <button type="button" className="ghost" onClick={() => setSetup(null)}>
                Cancel
              </button>
            </div>
          </form>
        ) : null}

        {enabled ? (
          <button className="danger" disabled={busy} onClick={disable}>
            Disable two-factor
          </button>
        ) : null}

        {msg ? <div className="hint">{msg}</div> : null}
      </section>

      <section className="card">
        <div className="card-head">
          <h2>Session</h2>
        </div>
        <p className="muted">
          Your access token is held in this tab only and is dropped when you close it. After repeated failed logins the account is
          temporarily locked. All actions are recorded in the audit log.
        </p>
      </section>
    </div>
  );
}
