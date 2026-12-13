import { Navigate, Outlet, useLocation } from 'react-router';
import { errorMessage } from '@/api/client';
import { Button } from '@/components/ui/Button';
import { useMeQuery, useSetupStatus } from '@/features/auth';
import { useDashboardFeed } from '@/features/live';
import { t } from '@/i18n';
import { FullScreenSpinner } from '@/pages/auth/SetupPage';
import { CommandPalette } from './CommandPalette';
import { MockBanner } from './MockBanner';
import { MobileNav, Sidebar } from './Sidebar';
import { Topbar } from './Topbar';

/** Auth gate: setup → login → shell. */
export function RequireAuth() {
  const setup = useSetupStatus();
  const me = useMeQuery(setup.data?.needsSetup === false);
  const location = useLocation();

  if (setup.isPending || (setup.data?.needsSetup === false && me.isPending)) return <FullScreenSpinner />;
  if (setup.error && !setup.data) return <Unreachable error={setup.error} onRetry={() => void setup.refetch()} />;
  if (setup.data?.needsSetup) return <Navigate to="/setup" replace />;
  if (!me.data) {
    const next = location.pathname + location.search;
    return <Navigate to={next === '/' ? '/login' : `/login?next=${encodeURIComponent(next)}`} replace />;
  }
  return <AppShell />;
}

function Unreachable({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  return (
    <div className="flex min-h-dvh flex-col items-center justify-center gap-4 px-6 text-center">
      <h1 className="text-xl font-bold">{t('HostDeck is not responding')}</h1>
      <p className="max-w-md text-sm text-muted">{errorMessage(error)}</p>
      <Button variant="primary" onClick={onRetry}>
        {t('Try again')}
      </Button>
    </div>
  );
}

function AppShell() {
  useDashboardFeed();
  return (
    <div className="flex min-h-dvh flex-col">
      <a
        href="#main"
        className="sr-only z-[80] rounded-lg bg-accent px-4 py-2 text-white focus:not-sr-only focus:fixed focus:top-3 focus:left-3"
      >
        {t('Skip to content')}
      </a>
      <MockBanner />
      <div className="flex min-h-0 flex-1">
        <Sidebar />
        <MobileNav />
        <div className="flex min-w-0 flex-1 flex-col">
          <Topbar />
          <main id="main" tabIndex={-1} className="mx-auto w-full max-w-[1480px] flex-1 px-4 pt-6 pb-16 outline-none sm:px-6 lg:px-8 lg:pt-8">
            <Outlet />
          </main>
        </div>
      </div>
      <CommandPalette />
    </div>
  );
}
