import { useState } from 'react';
import { api, ApiError, type Verification } from '../api';
import { useAsync } from '../lib/hooks';
import { Avatar, Empty, ErrorBox, Spinner } from '../components/ui';

const DASH = '—';

// Field renders one labelled row in the review card. Absent/empty values fall
// back to a muted dash so the operator can tell "not provided" from "blank".
function Field({ label, value }: { label: string; value?: string | null }) {
  const has = value != null && value.trim() !== '';
  return (
    <div className="vfield">
      <span className="vfield-label">{label}</span>
      <span className={has ? 'vfield-value' : 'vfield-value muted'}>{has ? value : DASH}</span>
    </div>
  );
}

function joined(list?: string[]): string | null {
  return list && list.length > 0 ? list.join(', ') : null;
}

export function Verifications() {
  const { data, loading, error, reload } = useAsync(() => api.verifications(), []);
  const rows: Verification[] = data?.verifications ?? [];
  const [msg, setMsg] = useState('');
  const [busy, setBusy] = useState<string | null>(null);

  const decide = async (id: string, fn: () => Promise<unknown>, label: string) => {
    setMsg('');
    setBusy(id);
    try {
      await fn();
      setMsg(label);
      reload();
    } catch (e) {
      setMsg(e instanceof ApiError ? e.message : 'Action failed');
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="page">
      <header className="page-head">
        <h1>Verification queue</h1>
        <button className="ghost" onClick={reload}>
          Refresh
        </button>
      </header>

      {error ? <ErrorBox message={error} /> : null}
      {msg ? <div className="hint">{msg}</div> : null}
      {loading ? <Spinner /> : null}

      <div className="card-grid">
        {rows.map((v) => {
          const isVideo = v.doc_type === 'video_selfie';
          return (
            <div className="card verify" key={v.account_id}>
              <div className="verify-head">
                <Avatar alias={v.alias} />
                <div>
                  <div className="user-name">
                    {v.alias} {v.is_listener ? <span className="tag">listener</span> : null}
                  </div>
                  <div className="muted small mono">{v.account_id.slice(0, 8)}</div>
                </div>
              </div>

              {v.selfie_url ? (
                isVideo ? (
                  <video className="selfie" src={v.selfie_url} controls playsInline />
                ) : (
                  <a href={v.selfie_url} target="_blank" rel="noreferrer" className="selfie-link">
                    <img className="selfie" src={v.selfie_url} alt={`${v.alias} selfie`} />
                  </a>
                )
              ) : (
                <div className="selfie selfie-missing">No {isVideo ? 'liveness video' : 'selfie'} on file</div>
              )}

              <div className="vfields">
                <Field label="Name / alias" value={v.alias} />
                <Field label="Gender" value={v.gender} />
                <Field label="Phone" value={v.phone} />
                <Field label="Email" value={v.email} />
                <Field label="Languages" value={joined(v.languages)} />
                <Field label="Topics" value={joined(v.topics)} />
                <Field label="Social handle" value={v.social_handle} />
                <Field label="About" value={v.about} />
                <Field label="Bio" value={v.bio} />
                <Field label="Submitted" value={new Date(v.created_at).toLocaleString()} />
              </div>

              <div className="verify-actions">
                <button
                  className="primary"
                  disabled={busy === v.account_id}
                  onClick={() => decide(v.account_id, () => api.verifyListener(v.account_id), `${v.alias} verified`)}
                >
                  Verify
                </button>
                <button
                  className="danger"
                  disabled={busy === v.account_id}
                  onClick={() => decide(v.account_id, () => api.rejectListener(v.account_id), `${v.alias} rejected`)}
                >
                  Reject
                </button>
              </div>
            </div>
          );
        })}
      </div>
      {!loading && rows.length === 0 ? <Empty>No accounts awaiting verification.</Empty> : null}
    </div>
  );
}
