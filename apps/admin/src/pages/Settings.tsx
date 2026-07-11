import { useEffect, useState } from 'react';
import { api, ApiError } from '../api';
import { useAsync } from '../lib/hooks';
import { ErrorBox, Spinner } from '../components/ui';

export function Settings() {
  const status = useAsync(() => api.mfaStatus(), []);

  // Global call-transcription control. Default OFF; only turn ON to investigate
  // a suspected scam/fraud, since it stores human call conversations.
  const settings = useAsync(() => api.getSettings(), []);
  const [txOn, setTxOn] = useState<boolean | null>(null);
  const [txSaving, setTxSaving] = useState(false);
  const [txErr, setTxErr] = useState('');

  useEffect(() => {
    if (settings.data) setTxOn(settings.data.transcription_enabled);
  }, [settings.data]);

  const toggleTx = async () => {
    if (txOn === null || txSaving) return;
    const next = !txOn;
    setTxErr('');
    setTxSaving(true);
    setTxOn(next); // optimistic; reverted on failure
    try {
      const res = await api.setTranscription(next);
      setTxOn(res.transcription_enabled);
    } catch (e) {
      setTxOn(!next); // revert
      setTxErr(e instanceof ApiError ? e.message : 'Could not update transcription setting');
    } finally {
      setTxSaving(false);
    }
  };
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
        <h1>Settings</h1>
      </header>

      <section className="card">
        <div className="card-head">
          <h2>Call transcription</h2>
          {settings.loading ? null : (
            <span className={txOn ? 'status enabled' : 'status disabled'}>{txOn ? 'ON' : 'OFF'}</span>
          )}
        </div>

        {settings.loading ? <Spinner /> : null}
        {settings.error ? <ErrorBox message={settings.error} /> : null}

        <div className="switch-row">
          <button
            type="button"
            role="switch"
            aria-checked={!!txOn}
            aria-label="Call transcription"
            className={`switch ${txOn ? 'on' : ''}`}
            disabled={settings.loading || txSaving || txOn === null}
            onClick={toggleTx}
          >
            <span className="switch-knob" />
          </button>
          <div className="switch-label">
            <strong>Call transcription {txSaving ? <span className="muted small">saving...</span> : null}</strong>
            <p className="muted small">
              When ON, human call conversations are transcribed and stored so you can review them (use for fraud/safety
              investigation). Default OFF.
            </p>
          </div>
        </div>

        <p className="caption">
          Sensitive control. While ON, transcripts appear in each session's detail view. Turn OFF when your investigation is
          done. Every change here is recorded in the audit log.
        </p>

        {txErr ? <ErrorBox message={txErr} /> : null}
      </section>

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
