import { lazy, Suspense, type ReactNode } from 'react';
import { createBrowserRouter, Navigate } from 'react-router';
import { RequireAuth } from './components/layout/AppShell';
import { Spinner } from './components/ui/Feedback';
import { LoginPage } from './pages/auth/LoginPage';
import { SetupPage } from './pages/auth/SetupPage';
import { DashboardPage } from './pages/DashboardPage';
import { NotFoundPage, RouteError } from './pages/NotFoundPage';
import { ServersPage } from './pages/ServersPage';

const ServerPage = lazy(() => import('./pages/server/ServerPage'));
const CreateServerPage = lazy(() => import('./pages/create/CreateServerPage'));
const BackupsPage = lazy(() => import('./pages/BackupsPage'));
const UsersPage = lazy(() => import('./pages/UsersPage'));
const SettingsPage = lazy(() => import('./pages/settings/SettingsPage'));

const page = (node: ReactNode) => (
  <Suspense
    fallback={
      <div className="flex justify-center py-24">
        <Spinner />
      </div>
    }
  >
    {node}
  </Suspense>
);

export const router = createBrowserRouter([
  { path: '/setup', element: <SetupPage />, errorElement: <RouteError /> },
  { path: '/login', element: <LoginPage />, errorElement: <RouteError /> },
  {
    path: '/',
    element: <RequireAuth />,
    errorElement: <RouteError />,
    children: [
      { index: true, element: <DashboardPage /> },
      { path: 'servers', element: <ServersPage /> },
      { path: 'servers/new', element: page(<CreateServerPage />) },
      { path: 'servers/:id', element: page(<ServerPage />) },
      { path: 'servers/:id/:tab', element: page(<ServerPage />) },
      { path: 'backups', element: page(<BackupsPage />) },
      { path: 'users', element: page(<UsersPage />) },
      { path: 'settings', element: <Navigate to="/settings/account" replace /> },
      { path: 'settings/:section', element: page(<SettingsPage />) },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
]);
