import { NavLink, Outlet, useNavigate } from 'react-router-dom';
import { useAuth } from './auth';

const NAV = [
  { to: '/', label: 'Dashboard', end: true },
  { to: '/system', label: 'System', end: false },
  { to: '/sessions', label: 'Sessions', end: false },
  { to: '/flags', label: 'Safety flags', end: false },
  { to: '/reports', label: 'User reports', end: false },
  { to: '/verifications', label: 'Verifications', end: false },
  { to: '/payments', label: 'Payments', end: false },
  { to: '/payouts', label: 'Payouts', end: false },
  { to: '/audit', label: 'Audit log', end: false },
  { to: '/settings', label: 'Settings', end: false },
];

export function App() {
  const { username, signOut } = useAuth();
  const navigate = useNavigate();

  const logout = () => {
    signOut();
    navigate('/login', { replace: true });
  };

  return (
    <div className="shell">
      <aside className="sidebar">
        <div className="brand">
          Hear Me Out
          <span className="brand-sub">Operator Console</span>
        </div>
        <nav className="nav">
          {NAV.map((n) => (
            <NavLink key={n.to} to={n.to} end={n.end} className={({ isActive }) => (isActive ? 'nav-item active' : 'nav-item')}>
              {n.label}
            </NavLink>
          ))}
        </nav>
        <div className="sidebar-foot">
          <div className="who">
            <div className="who-avatar">{(username ?? '?').charAt(0).toUpperCase()}</div>
            <div className="who-name">{username ?? 'operator'}</div>
          </div>
          <button className="ghost block" onClick={logout}>
            Log out
          </button>
        </div>
      </aside>
      <main className="content">
        <Outlet />
      </main>
    </div>
  );
}
