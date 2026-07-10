import { api } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, Spinner } from '../components/ui';

function fmtUptime(sec: number): string {
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}h ${m}m`;
  return `${m}m`;
}

export function System() {
  const sys = useAsync(() => api.system(), []);
  const d = sys.data;

  const healthy = d ? d.health.database === 'ok' && d.health.redis === 'ok' : false;

  return (
    <div className="page">
      <header className="page-head">
        <h1>System</h1>
        <button className="ghost" onClick={() => sys.reload()}>
          Refresh
        </button>
      </header>

      {sys.error ? <ErrorBox message={sys.error} /> : null}
      {sys.loading && !d ? <Spinner /> : null}

      {d ? (
        <>
          <div className="stat-grid">
            <div className={healthy ? 'stat' : 'stat warn'}>
              <div className="stat-value">{healthy ? 'Healthy' : 'Degraded'}</div>
              <div className="stat-label">Server</div>
            </div>
            <div className="stat">
              <div className="stat-value">{fmtUptime(d.uptime_sec)}</div>
              <div className="stat-label">Uptime</div>
            </div>
            <div className="stat">
              <div className="stat-value">{d.counters.active_sessions}</div>
              <div className="stat-label">Active sessions</div>
            </div>
            <div className="stat">
              <div className="stat-value">{d.counters.online_listeners}</div>
              <div className="stat-label">Online listeners</div>
            </div>
          </div>

          <section className="card">
            <div className="card-head">
              <h2>Health &amp; configuration</h2>
            </div>
            <table className="table">
              <tbody>
                <tr>
                  <td>Environment</td>
                  <td>{d.env}</td>
                </tr>
                <tr>
                  <td>Database</td>
                  <td>
                    <span className={d.health.database === 'ok' ? 'status verified' : 'status pending'}>
                      {d.health.database}
                    </span>
                  </td>
                </tr>
                <tr>
                  <td>Redis</td>
                  <td>
                    <span className={d.health.redis === 'ok' ? 'status verified' : 'status pending'}>
                      {d.health.redis}
                    </span>
                  </td>
                </tr>
                <tr>
                  <td>Payments mode</td>
                  <td>
                    <span className={d.flags.payments_mode === 'live' ? 'status verified' : 'status pending'}>
                      {d.flags.payments_mode}
                    </span>
                  </td>
                </tr>
                <tr>
                  <td>AI companion</td>
                  <td>{d.flags.ai_enabled ? 'enabled' : 'disabled'}</td>
                </tr>
              </tbody>
            </table>
          </section>

          <section className="card">
            <div className="card-head">
              <h2>Recent errors ({d.recent_errors.length})</h2>
            </div>
            {d.recent_errors.length === 0 ? (
              <Empty>No warnings or errors recorded.</Empty>
            ) : (
              <table className="table">
                <tbody>
                  {d.recent_errors.map((e, i) => (
                    <tr key={i}>
                      <td>
                        <span className={`tag sev${e.level === 'ERROR' ? 3 : 2}`}>{e.level}</span>
                      </td>
                      <td className="muted small">{new Date(e.time).toLocaleTimeString()}</td>
                      <td>
                        {e.msg}
                        {e.err ? `: ${e.err}` : ''}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </section>
        </>
      ) : null}
    </div>
  );
}
