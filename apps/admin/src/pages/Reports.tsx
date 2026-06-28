import { useState } from 'react';
import { Link } from 'react-router-dom';
import { api, type Report } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, Spinner } from '../components/ui';

// Human labels for the reason chips submitted from the app.
const REASON_LABELS: Record<string, string> = {
  harassment: 'Harassment',
  inappropriate: 'Inappropriate / sexual',
  uncomfortable: 'Made them uncomfortable',
  spam: 'Spam / ads',
  money_or_contact: 'Asked for money / contact',
  safety: 'Safety concern',
  other: 'Other',
};

export function Reports() {
  const [openOnly, setOpenOnly] = useState(true);
  const { data, loading, error, reload } = useAsync(() => api.reports(openOnly), [openOnly]);
  const reports: Report[] = data?.reports ?? [];

  const resolve = async (id: string, status: string) => {
    const note = status === 'resolved' ? window.prompt('Resolution note (optional)') ?? '' : '';
    await api.resolveReport(id, status, note);
    reload();
  };

  return (
    <div className="page">
      <header className="page-head">
        <h1>User reports</h1>
        <div className="head-actions">
          <label className="toggle">
            <input type="checkbox" checked={openOnly} onChange={(e) => setOpenOnly(e.target.checked)} /> Open only
          </label>
          <button className="ghost" onClick={reload}>
            Refresh
          </button>
        </div>
      </header>

      {error ? <ErrorBox message={error} /> : null}
      {loading ? <Spinner /> : null}

      <div className="card-grid">
        {reports.map((r) => (
          <div className="card flag" key={r.id}>
            <div className="flag-head">
              <span className="tag sev2">{REASON_LABELS[r.reason] ?? r.reason}</span>
              <span className={`tag ${r.status === 'open' ? 'sev3' : ''}`}>{r.status}</span>
            </div>
            {r.details ? <div className="snippet">“{r.details}”</div> : <div className="muted small">no extra detail</div>}
            <div className="muted small">
              {r.reporter_alias ?? 'someone'} reported {r.reported_alias ?? 'a user'} ·{' '}
              {new Date(r.created_at).toLocaleString()}
            </div>
            <div className="flag-actions">
              <Link className="link" to={`/sessions/${r.session_id}`}>
                Open conversation
              </Link>
              {r.status !== 'resolved' ? (
                <>
                  {r.status === 'open' ? (
                    <button className="link" onClick={() => resolve(r.id, 'reviewing')}>
                      Start review
                    </button>
                  ) : null}
                  <button className="link" onClick={() => resolve(r.id, 'resolved')}>
                    Resolve
                  </button>
                </>
              ) : (
                <span className="muted small">resolved</span>
              )}
            </div>
          </div>
        ))}
      </div>
      {!loading && reports.length === 0 ? <Empty>No reports. All clear.</Empty> : null}
    </div>
  );
}
