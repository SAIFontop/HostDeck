import { useQueries, useQueryClient } from '@tanstack/react-query';
import { Archive, ArchiveRestore, Plus, TriangleExclamationPoint } from 'lucide-react';
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { errorMessage } from '@/api/client';
import { backupsApi } from '@/api/endpoints';
import { qk, useServers } from '@/api/queries';
import type { Backup, Server } from '@/api/types';
import { ServerIcon } from '@/components/ServerIcon';
import { Button } from '@/components/ui/Button';
import { CardHeader, EmptyState, ErrorState, PageHeader, Skeleton } from '@/components/ui/Feedback';
import { SelectField } from '@/components/ui/Field';
import { t } from '@/i18n';
import { formatBytes, formatDateTime, timeAgo } from '@/lib/format';
import { toast } from '@/stores/toasts';
import { useBackupActions } from '@/features/backupActions';
import { useNow } from '@/lib/useNow';
import { BackupStatus } from './server/BackupsTab';

const DAY = 86_400_000;

function Row({ b, server }: { b: Backup; server: Server }) {
  const { restore } = useBackupActions(server);
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3 sm:px-5">
      <ServerIcon server={server} size={32} />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="truncate font-medium">{b.name}</span>
          <BackupStatus b={b} />
        </div>
        <div className="mt-0.5 text-xs text-muted">
          <Link to={`/servers/${server.id}/backups`} className="hover:text-accent-text">
            {server.name}
          </Link>{' '}
          · <span title={formatDateTime(b.createdAt)}>{timeAgo(b.createdAt)}</span>
        </div>
      </div>
      <div className="w-20 text-right text-[13px] text-muted tabular-nums">{b.status === 'ready' ? formatBytes(b.size) : '—'}</div>
      <Button size="sm" icon={<ArchiveRestore className="size-3.5" />} disabled={b.status !== 'ready'} onClick={() => restore(b)}>
        {t('Restore')}
      </Button>
    </li>
  );
}

export default function BackupsPage() {
  const servers = useServers();
  const list = useMemo(() => servers.data ?? [], [servers.data]);
  const qc = useQueryClient();
  const [filter, setFilter] = useState('all');
  const [busy, setBusy] = useState<string | null>(null);
  const now = useNow(60_000);

  const results = useQueries({
    queries: list.map((s) => ({
      queryKey: qk.backups(s.id),
      queryFn: () => backupsApi.list(s.id),
      refetchInterval: (q: { state: { data?: Backup[] } }) => (q.state.data?.some((b) => b.status === 'creating') ? 2000 : false as const),
    })),
  });

  const loading = servers.isPending || results.some((r) => r.isPending);
  const firstError = servers.error ?? results.find((r) => r.error)?.error;
  const byServer = list.map((s, i) => ({ server: s, backups: results[i]?.data ?? [] }));
  const all = byServer
    .flatMap(({ server, backups }) => backups.map((b) => ({ b, server })))
    .filter((x) => filter === 'all' || x.server.id === filter)
    .sort((a, b) => b.b.createdAt.localeCompare(a.b.createdAt));
  const totalSize = byServer.reduce((a, x) => a + x.backups.filter((b) => b.status === 'ready').reduce((s, b) => s + b.size, 0), 0);
  const stale = byServer.filter(({ backups }) => {
    const last = backups.find((b) => b.status === 'ready');
    return !last || now - new Date(last.createdAt).getTime() > 7 * DAY;
  });

  const backupNow = async (s: Server) => {
    setBusy(s.id);
    try {
      const b = await backupsApi.create(s.id);
      qc.setQueryData<Backup[]>(qk.backups(s.id), (l) => [b, ...(l ?? [])]);
      toast.success(t('Backup of {name} started', { name: s.name }));
    } catch (e) {
      toast.error(t('Could not start backup'), errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('Backups')}
        description={loading ? t('Loading…') : t('{n} backups · {size} on disk', { n: byServer.reduce((a, x) => a + x.backups.length, 0), size: formatBytes(totalSize) })}
      />

      {!loading && stale.length > 0 && list.length > 0 && (
        <div className="flex flex-wrap items-center gap-3 rounded-card border border-[#4A3B10] bg-[#1A1608] px-4 py-3 text-[13px]">
          <TriangleExclamationPoint className="size-4 text-starting" aria-hidden />
          <span className="text-[#e9d89c]">
            {t.plural(stale.length, '{n} server has no backup from the last 7 days.', '{n} servers have no backup from the last 7 days.')}
          </span>
          <span className="text-[#c9b98a]">{stale.map((s) => s.server.name).join(', ')}</span>
        </div>
      )}

      {firstError ? (
        <div className="card">
          <ErrorState error={firstError} onRetry={() => void qc.invalidateQueries({ queryKey: ['servers'] })} />
        </div>
      ) : (
        <>
          <section aria-label={t('Servers')} className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,280px),1fr))] gap-3">
            {loading
              ? Array.from({ length: 4 }, (_, i) => <Skeleton key={i} className="h-[104px] rounded-card" />)
              : byServer.map(({ server, backups }) => {
                  const last = backups.find((b) => b.status === 'ready');
                  return (
                    <div key={server.id} className="card flex flex-col gap-3 p-4">
                      <div className="flex items-center gap-3">
                        <ServerIcon server={server} size={34} />
                        <div className="min-w-0 flex-1">
                          <Link to={`/servers/${server.id}/backups`} className="block truncate font-semibold hover:text-accent-text">
                            {server.name}
                          </Link>
                          <div className="text-xs text-muted">{last ? t('Last backup {when}', { when: timeAgo(last.createdAt) }) : t('Never backed up')}</div>
                        </div>
                      </div>
                      <div className="flex items-center justify-between text-xs text-muted">
                        <span>{t.plural(backups.length, '{n} backup', '{n} backups')}</span>
                        <Button size="sm" icon={<Plus className="size-3.5" />} loading={busy === server.id} onClick={() => backupNow(server)} disabled={server.status === 'installing'}>
                          {t('Back up now')}
                        </Button>
                      </div>
                    </div>
                  );
                })}
          </section>

          <section className="card overflow-hidden" aria-label={t('All backups')}>
            <CardHeader
              title={t('All backups')}
              action={
                list.length > 1 && (
                  <SelectField
                    aria-label={t('Filter by server')}
                    value={filter}
                    onChange={(e) => setFilter(e.target.value)}
                    options={[{ value: 'all', label: t('All servers') }, ...list.map((s) => ({ value: s.id, label: s.name }))]}
                    className="h-9 min-h-9 w-52"
                  />
                )
              }
            />
            {loading ? (
              <div className="space-y-3 p-4">
                {[0, 1, 2, 3].map((i) => (
                  <Skeleton key={i} className="h-11 w-full" />
                ))}
              </div>
            ) : all.length === 0 ? (
              <EmptyState
                compact
                icon={<Archive />}
                title={list.length === 0 ? t('No servers yet') : t('No backups yet')}
                description={list.length === 0 ? t('Create a server first, then back it up here.') : t('Use “Back up now” on a server, or add a backup schedule.')}
              />
            ) : (
              <ul className="divide-y divide-line">
                {all.map(({ b, server }) => (
                  <Row key={b.id} b={b} server={server} />
                ))}
              </ul>
            )}
          </section>
        </>
      )}
    </div>
  );
}
