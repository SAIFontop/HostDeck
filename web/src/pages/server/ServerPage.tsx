import { useQueryClient } from '@tanstack/react-query';
import { clsx } from 'clsx';
import { ArrowLeft, CalendarClock, Copy, EllipsisVertical, FolderOpen, Play, RotateCw, Settings2, Skull, Square, SquareTerminal, Archive, Wrench } from 'lucide-react';
import { useState } from 'react';
import { Link, NavLink, Navigate, useNavigate, useParams } from 'react-router';
import { isApiError } from '@/api/client';
import { serversApi } from '@/api/endpoints';
import { qk, useServer } from '@/api/queries';
import type { PowerAction, Server } from '@/api/types';
import { serverAddress } from '@/lib/server';
import { ServerIcon } from '@/components/ServerIcon';
import { Button, IconButton } from '@/components/ui/Button';
import { EmptyState, ErrorState, Skeleton, StatusBadge } from '@/components/ui/Feedback';
import { Menu } from '@/components/ui/Menu';
import { useServerSocket, type ServerSocketApi } from '@/features/live';
import { t } from '@/i18n';
import { copyText } from '@/lib/download';
import { canStart, canStop } from '@/lib/status';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';
import { BackupsTab } from './BackupsTab';
import { ConsoleTab } from './ConsoleTab';
import { FilesTab } from './FilesTab';
import { SchedulesTab } from './SchedulesTab';
import { SettingsTab } from './SettingsTab';
import { InstallBanner, StatsAside } from './StatsAside';

const TABS = () => [
  { id: 'console', label: t('Console'), icon: SquareTerminal },
  { id: 'files', label: t('Files'), icon: FolderOpen },
  { id: 'backups', label: t('Backups'), icon: Archive },
  { id: 'schedules', label: t('Schedules'), icon: CalendarClock },
  { id: 'settings', label: t('Settings'), icon: Settings2 },
];

export default function ServerPage() {
  const { id = '', tab } = useParams();
  const server = useServer(id);

  if (!tab) return <Navigate to={`/servers/${id}/console`} replace />;
  if (!TABS().some((x) => x.id === tab)) return <Navigate to={`/servers/${id}/console`} replace />;

  if (server.isPending) return <ServerSkeleton />;
  if (server.error || !server.data) {
    if (isApiError(server.error, 'not_found'))
      return (
        <EmptyState
          title={t('Server not found')}
          description={t('It may have been deleted.')}
          action={
            <Link to="/servers" className="text-accent-text">
              {t('Back to servers')}
            </Link>
          }
        />
      );
    return (
      <div className="card">
        <ErrorState error={server.error} onRetry={() => void server.refetch()} />
      </div>
    );
  }
  return <ServerView key={id} server={server.data} tab={tab} />;
}

function ServerView({ server, tab }: { server: Server; tab: string }) {
  const sock = useServerSocket(server.id);
  const status = server.status;

  return (
    <div className="space-y-5">
      <ServerHeader server={server} sock={sock} />
      <nav aria-label={t('Server sections')} className="-mx-4 overflow-x-auto overflow-y-hidden px-4 [scrollbar-width:none] sm:mx-0 sm:px-0">
        <div className="flex min-w-max gap-1 border-b border-line">
          {TABS().map((x) => (
            <NavLink
              key={x.id}
              to={`/servers/${server.id}/${x.id}`}
              className={({ isActive }) =>
                clsx(
                  '-mb-px flex h-11 items-center gap-2 border-b-2 px-3.5 text-sm font-medium transition-colors',
                  isActive ? 'border-accent text-text' : 'border-transparent text-muted hover:text-text',
                )
              }
            >
              <x.icon className="size-4" aria-hidden />
              {x.label}
            </NavLink>
          ))}
        </div>
      </nav>
      {(status === 'installing' || status === 'install_failed') && <InstallBanner server={server} sock={sock} />}
      {tab === 'console' && (
        <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_300px]">
          <ConsoleTab server={server} sock={sock} />
          <StatsAside server={server} />
        </div>
      )}
      {tab === 'files' && <FilesTab server={server} />}
      {tab === 'backups' && <BackupsTab server={server} />}
      {tab === 'schedules' && <SchedulesTab server={server} />}
      {tab === 'settings' && <SettingsTab server={server} />}
    </div>
  );
}

function ServerHeader({ server, sock }: { server: Server; sock: ServerSocketApi }) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [pending, setPending] = useState<PowerAction | null>(null);
  const addr = serverAddress(server);
  const s = server.status;

  const power = async (action: PowerAction) => {
    if (action === 'kill') {
      const ok = await confirm({
        title: t('Kill {name}?', { name: server.name }),
        description: t('The process is terminated immediately without saving. Unsaved world data may be lost. Use Stop for a clean shutdown.'),
        confirmLabel: t('Kill process'),
        danger: true,
      });
      if (!ok) return;
    }
    if (action === 'stop' && (server.stats?.players ?? 0) > 0) {
      const ok = await confirm({
        title: t('Stop {name}?', { name: server.name }),
        description: t.plural(server.stats!.players, '{n} player is online and will be disconnected.', '{n} players are online and will be disconnected.'),
        confirmLabel: t('Stop server'),
        danger: true,
      });
      if (!ok) return;
    }
    setPending(action);
    try {
      await serversApi.power(server.id, action);
    } catch (e) {
      // Fall back to the socket if REST failed for a transient reason.
      if (!(e instanceof Error) || !sock.power(action)) toast.error(t('Could not {action} the server', { action }), e instanceof Error ? e.message : undefined);
    } finally {
      setPending(null);
      void qc.invalidateQueries({ queryKey: qk.server(server.id), exact: true });
    }
  };

  return (
    <header className="flex flex-wrap items-center justify-between gap-4">
      <div className="flex min-w-0 items-center gap-3.5">
        <IconButton label={t('Back to servers')} variant="secondary" onClick={() => navigate('/servers')} className="shrink-0">
          <ArrowLeft className="size-4.5" />
        </IconButton>
        <ServerIcon server={server} size={44} className="max-sm:hidden" />
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h1 className="truncate text-xl font-bold tracking-[-0.3px] sm:text-2xl">{server.name}</h1>
            <StatusBadge status={s} />
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-x-2 text-[13px] text-muted">
            <span>{server.game}</span>
            {addr && (
              <>
                <span aria-hidden>·</span>
                <button
                  type="button"
                  onClick={async () => (await copyText(addr)) && toast.success(t('Address copied'), addr)}
                  className="inline-flex items-center gap-1 rounded font-mono text-[12.5px] hover:text-text"
                  title={t('Copy address')}
                >
                  {addr}
                  <Copy className="size-3" aria-hidden />
                </button>
              </>
            )}
          </div>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {canStart(s) && (
          <Button variant="success" icon={<Play className="size-4" fill="currentColor" />} loading={pending === 'start'} onClick={() => power('start')}>
            {s === 'sleeping' ? t('Wake') : t('Start')}
          </Button>
        )}
        <Button icon={<RotateCw className="size-4" />} loading={pending === 'restart'} disabled={s === 'installing' || s === 'stopping'} onClick={() => power('restart')}>
          {t('Restart')}
        </Button>
        <Button variant="subtle-danger" icon={<Square className="size-3.5" fill="currentColor" />} loading={pending === 'stop'} disabled={!canStop(s) && s !== 'sleeping'} onClick={() => power('stop')}>
          {t('Stop')}
        </Button>
        <Menu
          label={t('More actions')}
          trigger={(p) => (
            <IconButton {...p} label={t('More actions')} variant="secondary">
              <EllipsisVertical className="size-4" />
            </IconButton>
          )}
          items={[
            { label: t('Kill process'), icon: <Skull />, danger: true, disabled: s === 'stopped' || s === 'installing', onSelect: () => void power('kill') },
            'separator',
            { label: t('Server settings'), icon: <Wrench />, onSelect: () => navigate(`/servers/${server.id}/settings`) },
          ]}
        />
      </div>
    </header>
  );
}

function ServerSkeleton() {
  return (
    <div className="space-y-5" aria-busy="true">
      <div className="flex items-center gap-3.5">
        <Skeleton className="size-10 rounded-control" />
        <Skeleton className="size-11 rounded-[10px]" />
        <div className="space-y-2">
          <Skeleton className="h-6 w-52" />
          <Skeleton className="h-3.5 w-36" />
        </div>
      </div>
      <Skeleton className="h-11 w-full max-w-xl" />
      <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_300px]">
        <Skeleton className="h-[480px] rounded-card" />
        <div className="space-y-3">
          <Skeleton className="h-24 rounded-card" />
          <Skeleton className="h-24 rounded-card" />
          <Skeleton className="h-24 rounded-card" />
        </div>
      </div>
    </div>
  );
}
