import { Link } from 'react-router-dom';
import { api, type OnlineUser } from '../api';
import { useAsync } from '../lib/hooks';
import { Avatar, Empty, ErrorBox, Spinner } from '../components/ui';

export function Dashboard() {
  const stats = useAsync(() => api.stats(), []);
  const online = useAsync(() => api.online(), []);
  const s = stats.data;
  const users: OnlineUser[] = online.data?.online ?? [];

  return (
    <div className="page">
      <header className="page-head">
        <h1>Dashboard</h1>
        <button
          className="ghost"
          onClick={() => {
            stats.reload();
            online.reload();
          }}
        >
          Refresh
        </button>
      </header>

      {stats.error ? <ErrorBox message={stats.error} /> : null}

      <div className="stat-grid">
        <StatCard label="Active sessions" value={s?.active_sessions} to="/sessions" />
        <StatCard label="Open safety flags" value={s?.open_flags} to="/flags" tone={s && s.open_flags > 0 ? 'warn' : undefined} />
        <StatCard label="Pending verifications" value={s?.pending_verifications} to="/verifications" tone={s && s.pending_verifications > 0 ? 'warn' : undefined} />
        <StatCard label="Online listeners" value={s?.online_listeners} />
      </div>

      <section className="card">
        <div className="card-head">
          <h2>Online listeners ({users.length})</h2>
        </div>
        {online.loading ? <Spinner /> : null}
        <div className="user-grid">
          {users.map((u) => (
            <div className="user" key={u.id}>
              <Avatar alias={u.alias} />
              <div>
                <div className="user-name">{u.alias}</div>
                <div className="muted small">
                  {u.gender ?? 'unspecified'} · {u.id.slice(0, 8)}
                </div>
              </div>
              <span className="dot" />
            </div>
          ))}
          {!online.loading && users.length === 0 ? <Empty>No listeners online right now.</Empty> : null}
        </div>
      </section>
    </div>
  );
}

function StatCard({ label, value, to, tone }: { label: string; value?: number; to?: string; tone?: 'warn' }) {
  const body = (
    <div className={tone === 'warn' ? 'stat warn' : 'stat'}>
      <div className="stat-value">{value ?? '—'}</div>
      <div className="stat-label">{label}</div>
    </div>
  );
  return to ? <Link to={to}>{body}</Link> : body;
}
