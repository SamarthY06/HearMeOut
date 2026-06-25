import { api, type AuditEntry } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, Spinner } from '../components/ui';

export function Audit() {
  const { data, loading, error, reload } = useAsync(() => api.audit(), []);
  const rows: AuditEntry[] = data?.audit ?? [];

  return (
    <div className="page">
      <header className="page-head">
        <h1>Audit log</h1>
        <button className="ghost" onClick={reload}>
          Refresh
        </button>
      </header>
      <p className="muted">Every login, conversation read, and moderation action is recorded here.</p>

      {error ? <ErrorBox message={error} /> : null}

      <section className="card">
        {loading ? <Spinner /> : null}
        <table className="table">
          <thead>
            <tr>
              <th>When</th>
              <th>Operator</th>
              <th>Action</th>
              <th>Target</th>
              <th>IP</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((a) => (
              <tr key={a.id}>
                <td className="muted small">{new Date(a.created_at).toLocaleString()}</td>
                <td>{a.username}</td>
                <td>
                  <span className="tag">{a.action}</span>
                </td>
                <td className="muted small mono">{a.target || '—'}</td>
                <td className="muted small mono">{a.ip || '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {!loading && rows.length === 0 ? <Empty>No audit entries yet.</Empty> : null}
      </section>
    </div>
  );
}
