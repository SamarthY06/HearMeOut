import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { createBrowserRouter, Navigate, RouterProvider } from 'react-router-dom';
import { App } from './App';
import { AuthProvider, RequireAuth } from './auth';
import { Login } from './pages/Login';
import { Dashboard } from './pages/Dashboard';
import { System } from './pages/System';
import { Sessions } from './pages/Sessions';
import { SessionDetail } from './pages/SessionDetail';
import { Verifications } from './pages/Verifications';
import { Flags } from './pages/Flags';
import { Reports } from './pages/Reports';
import { Audit } from './pages/Audit';
import { Settings } from './pages/Settings';
import { Payouts } from './pages/Payouts';
import { Payments } from './pages/Payments';
import './styles.css';

const router = createBrowserRouter([
  { path: '/login', element: <Login /> },
  {
    path: '/',
    element: (
      <RequireAuth>
        <App />
      </RequireAuth>
    ),
    children: [
      { index: true, element: <Dashboard /> },
      { path: 'system', element: <System /> },
      { path: 'sessions', element: <Sessions /> },
      { path: 'sessions/:id', element: <SessionDetail /> },
      { path: 'flags', element: <Flags /> },
      { path: 'reports', element: <Reports /> },
      { path: 'verifications', element: <Verifications /> },
      { path: 'payments', element: <Payments /> },
      { path: 'payouts', element: <Payouts /> },
      { path: 'audit', element: <Audit /> },
      { path: 'settings', element: <Settings /> },
      { path: '*', element: <Navigate to="/" replace /> },
    ],
  },
]);

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AuthProvider>
      <RouterProvider router={router} />
    </AuthProvider>
  </StrictMode>,
);
