import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { api, type SessionRow } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, Spinner, StatusBadge } from '../components/ui';

export function Sessions() {
  const [activeOnly, setActiveOnly] = useState(false);
  const { data, loading, error, reload } = useAsync(() => api.sessions(activeOnly), [activeOnly]);
  const sessions: SessionRow[] = data?.sessions ?? [];
  const navigate = useNavigate();

  return (
    <div className="page">
      <header className="page-head">
        <h1>Sessions</h1>
        <div className="head-actions">
          <label className="toggle">
            <input type="checkbox" checked={activeOnly} onChange={(e) => setActiveOnly(e.target.checked)} /> Active only
          </label>
          <button className="ghost" onClick={reload}>
            Refresh
          </button>
        </div>
      </header>

      {error ? <ErrorBox message={error} /> : null}

      <section className="card">
        {loading ? <Spinner /> : null}
        <table className="table">
          <thead>
            <tr>
              <th>Seeker</th>
              <th>Listener</th>
              <th>Mode</th>
              <th>Status</th>
              <th>Flags</th>
              <th>Started</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {sessions.map((s) => (
              <tr key={s.id} className="row-click" onClick={() => navigate(`/sessions/${s.id}`)}>
                <td>{s.seeker_alias || '—'}</td>
                <td>{s.listener_alias || '—'}</td>
                <td>{s.mode}</td>
                <td>
                  <StatusBadge status={s.status} />
                </td>
                <td>{s.flag_count > 0 ? <span className="flagcount">{s.flag_count}</span> : '—'}</td>
                <td className="muted small">{new Date(s.started_at).toLocaleString()}</td>
                <td>
                  <span className="link">View →</span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {!loading && sessions.length === 0 ? <Empty>No sessions yet.</Empty> : null}
      </section>
    </div>
  );
}
