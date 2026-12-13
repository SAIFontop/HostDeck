import { QueryClientProvider } from '@tanstack/react-query';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { RouterProvider } from 'react-router';
import { onUnauthorized } from './api/client';
import { qk, queryClient } from './api/queries';
import { ConfirmHost } from './components/ui/ConfirmHost';
import { Toaster } from './components/ui/Toaster';
import './index.css';
import { router } from './router';

async function boot() {
  if (import.meta.env.VITE_MOCK === '1') {
    const { installMock } = await import('./mock');
    if (!installMock()) return; // page is reloading
  }

  // Any 401 from a data request means the session ended (revoked, expired, signed out elsewhere).
  onUnauthorized(() => {
    queryClient.setQueryData(qk.me, null);
    const path = location.pathname;
    if (path !== '/login' && path !== '/setup') {
      queryClient.clear();
      void router.navigate(`/login?next=${encodeURIComponent(path + location.search)}`, { replace: true });
    }
  });

  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
        <Toaster />
        <ConfirmHost />
      </QueryClientProvider>
    </StrictMode>,
  );
}

void boot();
