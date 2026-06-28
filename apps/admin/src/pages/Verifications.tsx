import { useState } from 'react';
import { api, ApiError, type Verification } from '../api';
import { useAsync } from '../lib/hooks';
import { Avatar, Empty, ErrorBox, Spinner } from '../components/ui';

export function Verifications() {
  const { data, loading, error, reload } = useAsync(() => api.verifications(), []);
  const rows: Verification[] = data?.verifications ?? [];
  const [msg, setMsg] = useState('');

  const decide = async (fn: () => Promise<unknown>, label: string) => {
    setMsg('');
    try {
      await fn();
      setMsg(label);
      reload();
    } catch (e) {
      setMsg(e instanceof ApiError ? e.message : 'Action failed');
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
        {rows.map((v) => (
          <div className="card verify" key={v.account_id}>
            <div className="verify-head">
              <Avatar alias={v.alias} />
              <div>
                <div className="user-name">
                  {v.alias} {v.is_listener ? <span className="tag">listener</span> : null}
                </div>
                <div className="muted small">
                  {v.gender ?? 'unspecified'} · {v.account_id.slice(0, 8)}
                </div>
              </div>
            </div>
            {v.selfie_url ? (
              v.doc_type === 'video_selfie' ? (
                <video className="selfie" src={v.selfie_url} controls playsInline />
              ) : (
                <a href={v.selfie_url} target="_blank" rel="noreferrer" className="selfie-link">
                  <img className="selfie" src={v.selfie_url} alt={`${v.alias} selfie`} />
                </a>
              )
            ) : (
              <div className="selfie selfie-missing">No {v.doc_type === 'video_selfie' ? 'video' : 'selfie'} on file</div>
            )}
            {v.social_handle ? (
              <p className="muted small">Social: <strong>{v.social_handle}</strong></p>
            ) : null}
            {v.about ? <p className="bio">{v.about}</p> : null}
            {v.bio ? <p className="muted small">{v.bio}</p> : null}
            <div className="muted xsmall">submitted {new Date(v.created_at).toLocaleString()}</div>
            <div className="verify-actions">
              <button onClick={() => decide(() => api.verifyListener(v.account_id), `${v.alias} verified`)}>Approve</button>
              <button className="danger" onClick={() => decide(() => api.rejectListener(v.account_id), `${v.alias} rejected`)}>
                Reject
              </button>
            </div>
          </div>
        ))}
      </div>
      {!loading && rows.length === 0 ? <Empty>No accounts awaiting verification.</Empty> : null}
    </div>
  );
}
