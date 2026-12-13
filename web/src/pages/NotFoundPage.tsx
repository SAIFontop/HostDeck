import { Compass, RefreshCw } from 'lucide-react';
import { isRouteErrorResponse, useRouteError } from 'react-router';
import { Button, ButtonLink } from '@/components/ui/Button';
import { EmptyState } from '@/components/ui/Feedback';
import { t } from '@/i18n';

export function NotFoundPage() {
  return (
    <EmptyState
      icon={<Compass />}
      title={t('Page not found')}
      description={t('The page you’re looking for doesn’t exist or was moved.')}
      action={
        <ButtonLink to="/" variant="primary">
          {t('Back to dashboard')}
        </ButtonLink>
      }
    />
  );
}

export function RouteError() {
  const err = useRouteError();
  const message = isRouteErrorResponse(err) ? `${err.status} ${err.statusText}` : err instanceof Error ? err.message : String(err);
  return (
    <div className="flex min-h-dvh items-center justify-center p-6">
      <div className="card max-w-lg p-8 text-center">
        <h1 className="text-xl font-bold">{t('Something broke')}</h1>
        <p className="mt-2 text-sm text-muted">{t('The panel hit an unexpected error. Reloading usually fixes it.')}</p>
        <pre className="mt-4 max-h-40 overflow-auto rounded-lg bg-console p-3 text-left font-mono text-xs text-crashed">{message}</pre>
        <Button className="mt-5" variant="primary" icon={<RefreshCw className="size-4" />} onClick={() => location.reload()}>
          {t('Reload')}
        </Button>
      </div>
    </div>
  );
}
