import { clsx } from 'clsx';
import { LayoutGrid, List, Plus, Search, Server as ServerGlyph } from 'lucide-react';
import { useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useServers } from '@/api/queries';
import type { Server, ServerStatus } from '@/api/types';
import { ServerCard, ServerCardSkeleton } from '@/components/ServerCard';
import { cpuShare, serverAddress, stateLine } from '@/lib/server';
import { ServerIcon } from '@/components/ServerIcon';
import { ButtonLink } from '@/components/ui/Button';
import { EmptyState, ErrorState, Meter, PageHeader, Skeleton, StatusBadge } from '@/components/ui/Feedback';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { formatMB } from '@/lib/format';

type Filter = 'all' | 'online' | 'offline' | 'problems';
const match = (s: ServerStatus, f: Filter) =>
  f === 'all' ||
  (f === 'online' && (s === 'running' || s === 'starting' || s === 'stopping')) ||
  (f === 'offline' && (s === 'stopped' || s === 'sleeping')) ||
  (f === 'problems' && (s === 'crashed' || s === 'install_failed'));

export function ServersPage() {
  const user = useCurrentUser();
  const servers = useServers();
  const [params, setParams] = useSearchParams();
  const [query, setQuery] = useState('');
  const filter = (params.get('filter') as Filter) || 'all';
  const view = params.get('view') === 'list' ? 'list' : 'grid';

  const set = (k: string, v: string | null) => {
    const next = new URLSearchParams(params);
    if (v) next.set(k, v);
    else next.delete(k);
    setParams(next, { replace: true });
  };

  const list = useMemo(() => servers.data ?? [], [servers.data]);
  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return list
      .filter((s) => match(s.status, filter))
      .filter((s) => !q || s.name.toLowerCase().includes(q) || s.game.toLowerCase().includes(q))
      .sort((a, b) => a.name.localeCompare(b.name));
  }, [list, query, filter]);

  const counts: Record<Filter, number> = {
    all: list.length,
    online: list.filter((s) => match(s.status, 'online')).length,
    offline: list.filter((s) => match(s.status, 'offline')).length,
    problems: list.filter((s) => match(s.status, 'problems')).length,
  };
  const filters: { id: Filter; label: string }[] = [
    { id: 'all', label: t('All') },
    { id: 'online', label: t('Online') },
    { id: 'offline', label: t('Offline') },
    { id: 'problems', label: t('Problems') },
  ];

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('Servers')}
        description={servers.data ? t.plural(list.length, '{n} server on this machine', '{n} servers on this machine') : undefined}
        actions={
          isAdmin(user) && (
            <ButtonLink to="/servers/new" variant="primary" icon={<Plus className="size-4" strokeWidth={2.5} />}>
              {t('New server')}
            </ButtonLink>
          )
        }
      />

      <div className="flex flex-wrap items-center gap-3">
        <label className="flex h-10 min-w-0 flex-1 items-center gap-2 rounded-control border border-border bg-surface px-3 focus-within:border-accent focus-within:ring-2 focus-within:ring-accent/30 sm:max-w-xs">
          <Search className="size-4 text-faint" aria-hidden />
          <span className="sr-only">{t('Filter servers')}</span>
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('Filter by name or game')}
            className="h-full min-w-0 flex-1 bg-transparent text-sm outline-none"
          />
        </label>
        <div role="tablist" aria-label={t('Status filter')} className="flex flex-wrap gap-1 rounded-control border border-line bg-surface p-1">
          {filters.map((f) => (
            <button
              key={f.id}
              role="tab"
              aria-selected={filter === f.id}
              onClick={() => set('filter', f.id === 'all' ? null : f.id)}
              className={clsx(
                'flex h-8 items-center gap-1.5 rounded-md px-3 text-[13px] font-medium transition-colors',
                filter === f.id ? 'bg-raised text-text' : 'text-muted hover:text-text',
              )}
            >
              {f.label}
              <span className={clsx('rounded px-1 text-[11px] tabular-nums', f.id === 'problems' && counts.problems ? 'bg-crashed/15 text-crashed' : 'text-faint')}>
                {counts[f.id]}
              </span>
            </button>
          ))}
        </div>
        <div className="ml-auto flex gap-1 rounded-control border border-line bg-surface p-1" role="group" aria-label={t('Layout')}>
          <button
            onClick={() => set('view', null)}
            aria-pressed={view === 'grid'}
            className={clsx('flex size-8 items-center justify-center rounded-md', view === 'grid' ? 'bg-raised text-text' : 'text-muted hover:text-text')}
            aria-label={t('Grid view')}
            title={t('Grid view')}
          >
            <LayoutGrid className="size-4" />
          </button>
          <button
            onClick={() => set('view', 'list')}
            aria-pressed={view === 'list'}
            className={clsx('flex size-8 items-center justify-center rounded-md', view === 'list' ? 'bg-raised text-text' : 'text-muted hover:text-text')}
            aria-label={t('List view')}
            title={t('List view')}
          >
            <List className="size-4" />
          </button>
        </div>
      </div>

      {servers.isPending ? (
        view === 'grid' ? (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,320px),1fr))] gap-3.5">
            {Array.from({ length: 6 }, (_, i) => (
              <ServerCardSkeleton key={i} />
            ))}
          </div>
        ) : (
          <div className="card space-y-3 p-4">
            {Array.from({ length: 5 }, (_, i) => (
              <Skeleton key={i} className="h-10 w-full" />
            ))}
          </div>
        )
      ) : servers.error ? (
        <div className="card">
          <ErrorState error={servers.error} onRetry={() => void servers.refetch()} />
        </div>
      ) : shown.length === 0 ? (
        <div className="card">
          {list.length === 0 ? (
            <EmptyState
              icon={<ServerGlyph />}
              title={t('No servers yet')}
              description={t('Create a server from one of the built-in game blueprints.')}
              action={
                isAdmin(user) && (
                  <ButtonLink to="/servers/new" variant="primary" icon={<Plus className="size-4" />}>
                    {t('Create a server')}
                  </ButtonLink>
                )
              }
            />
          ) : (
            <EmptyState compact icon={<Search />} title={t('No matching servers')} description={t('Try another filter or search term.')} />
          )}
        </div>
      ) : view === 'grid' ? (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,320px),1fr))] gap-3.5">
          {shown.map((s) => (
            <ServerCard key={s.id} server={s} />
          ))}
        </div>
      ) : (
        <ServerTable servers={shown} />
      )}
    </div>
  );
}

function ServerTable({ servers }: { servers: Server[] }) {
  return (
    <div className="card overflow-x-auto">
      <table className="w-full min-w-[640px] text-sm">
        <thead>
          <tr className="border-b border-line text-left text-xs text-muted">
            <th className="px-4 py-3 font-medium">{t('Server')}</th>
            <th className="px-4 py-3 font-medium">{t('Status')}</th>
            <th className="px-4 py-3 font-medium">{t('Players')}</th>
            <th className="w-32 px-4 py-3 font-medium">{t('CPU')}</th>
            <th className="w-36 px-4 py-3 font-medium">{t('RAM')}</th>
            <th className="hidden px-4 py-3 font-medium xl:table-cell">{t('Address')}</th>
          </tr>
        </thead>
        <tbody>
          {servers.map((s) => {
            const live = !!s.stats;
            return (
              <tr key={s.id} className="relative border-b border-line last:border-0 hover:bg-raised/40">
                <td className="px-4 py-3">
                  <div className="flex items-center gap-3">
                    <ServerIcon server={s} size={32} />
                    <div className="min-w-0">
                      <Link to={`/servers/${s.id}`} className="font-semibold whitespace-nowrap after:absolute after:inset-0 hover:text-accent-text">
                        {s.name}
                      </Link>
                      <div className="text-xs whitespace-nowrap text-muted">{s.game}</div>
                    </div>
                  </div>
                </td>
                <td className="px-4 py-3">
                  <div className="flex flex-col items-start gap-1">
                    <StatusBadge status={s.status} size="sm" />
                    <span className="text-[11px] whitespace-nowrap text-faint">{stateLine(s)}</span>
                  </div>
                </td>
                <td className="px-4 py-3 whitespace-nowrap tabular-nums">{s.stats ? `${s.stats.players} / ${s.stats.maxPlayers}` : '—'}</td>
                <td className="px-4 py-3">
                  <div className="text-[13px] tabular-nums">{live ? `${Math.round(s.stats!.cpu)}%` : '—'}</div>
                  <Meter className="mt-1 h-1" value={cpuShare(s)} />
                </td>
                <td className="px-4 py-3">
                  <div className="text-[13px] whitespace-nowrap tabular-nums">
                    {live ? formatMB(s.stats!.memoryMB) : '—'} <span className="text-faint">/ {formatMB(s.limits.memoryMB, 0)}</span>
                  </div>
                  <Meter className="mt-1 h-1" value={live ? (s.stats!.memoryMB / s.limits.memoryMB) * 100 : 0} />
                </td>
                <td className="hidden px-4 py-3 font-mono text-xs whitespace-nowrap text-muted xl:table-cell">{serverAddress(s) ?? '—'}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
