import { useState } from 'react';
import { Link } from 'react-router-dom';
import { api, type Flag } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, Spinner } from '../components/ui';

export function Flags() {
  const [openOnly, setOpenOnly] = useState(true);
  const { data, loading, error, reload } = useAsync(() => api.flags(openOnly), [openOnly]);
  const flags: Flag[] = data?.flags ?? [];

  const resolve = async (id: string) => {
    await api.resolveFlag(id);
    reload();
  };

  return (
    <div className="page">
      <header className="page-head">
        <h1>Safety flags</h1>
        <div className="head-actions">
          <label className="toggle">
            <input type="checkbox" checked={openOnly} onChange={(e) => setOpenOnly(e.target.checked)} /> Unresolved only
          </label>
          <button className="ghost" onClick={reload}>
            Refresh
          </button>
        </div>
      </header>

      {error ? <ErrorBox message={error} /> : null}
      {loading ? <Spinner /> : null}

      <div className="card-grid">
        {flags.map((f) => (
          <div className={`card flag sev${Math.min(f.severity, 3)}`} key={f.id}>
            <div className="flag-head">
              <span className={`tag sev${Math.min(f.severity, 3)}`}>{f.category}</span>
              <span className="muted small">
                {f.source} · sev {f.severity} · {f.rule}
              </span>
            </div>
            {f.snippet ? <div className="snippet">“{f.snippet}”</div> : <div className="muted small">content stored encrypted</div>}
            <div className="muted small">
              by {f.sender_alias ?? 'unknown'} · {new Date(f.created_at).toLocaleString()}
            </div>
            <div className="flag-actions">
              <Link className="link" to={`/sessions/${f.session_id}`}>
                Open session
              </Link>
              {!f.resolved ? (
                <button className="link" onClick={() => resolve(f.id)}>
                  Resolve
                </button>
              ) : (
                <span className="muted small">resolved</span>
              )}
            </div>
          </div>
        ))}
      </div>
      {!loading && flags.length === 0 ? <Empty>No flags. All clear.</Empty> : null}
    </div>
  );
}
