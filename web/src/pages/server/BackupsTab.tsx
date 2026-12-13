import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Archive, ArchiveRestore, CalendarClock, EllipsisVertical, LoaderCircle, Plus, Trash } from 'lucide-react';
import { useState } from 'react';
import { Link } from 'react-router';
import { backupsApi } from '@/api/endpoints';
import { qk, useBackups } from '@/api/queries';
import type { Backup, Server } from '@/api/types';
import { Button, IconButton } from '@/components/ui/Button';
import { Dialog } from '@/components/ui/Dialog';
import { Badge, CardHeader, EmptyState, ErrorState, Skeleton } from '@/components/ui/Feedback';
import { TextField } from '@/components/ui/Field';
import { Menu } from '@/components/ui/Menu';
import { t } from '@/i18n';
import { formatBytes, formatDateTime, timeAgo } from '@/lib/format';
import { toast } from '@/stores/toasts';
import { useBackupActions } from '@/features/backupActions';

export function BackupStatus({ b }: { b: Backup }) {
  if (b.status === 'creating')
    return (
      <Badge tone="accent">
        <LoaderCircle className="size-3 animate-spin" aria-hidden />
        {t('Creating')}
      </Badge>
    );
  if (b.status === 'failed') return <Badge tone="red">{t('Failed')}</Badge>;
  return <Badge tone="green">{t('Ready')}</Badge>;
}

export function BackupsTab({ server }: { server: Server }) {
  const backups = useBackups(server.id);
  const qc = useQueryClient();
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const { restore, remove } = useBackupActions(server);

  const create = useMutation({
    mutationFn: () => backupsApi.create(server.id, name.trim() || undefined),
    onSuccess: (b) => {
      qc.setQueryData<Backup[]>(qk.backups(server.id), (l) => [b, ...(l ?? [])]);
      void qc.invalidateQueries({ queryKey: qk.backups(server.id) });
      toast.success(t('Backup started'), t('It shows as ready when the archive is written.'));
      setCreating(false);
      setName('');
    },
  });

  const list = backups.data ?? [];
  const total = list.filter((b) => b.status === 'ready').reduce((a, b) => a + b.size, 0);

  return (
    <section className="card overflow-hidden" aria-label={t('Backups')}>
      <CardHeader
        title={t('Backups')}
        description={
          list.length
            ? t('{n} backups · {size} on disk', { n: list.length, size: formatBytes(total) })
            : t('Snapshots of the whole server folder, compressed with zstd.')
        }
        action={
          <>
            <Link to={`/servers/${server.id}/schedules`} className="inline-flex h-8 items-center gap-1.5 rounded-control px-3 text-[13px] text-muted hover:bg-raised hover:text-text">
              <CalendarClock className="size-3.5" aria-hidden />
              {t('Automate')}
            </Link>
            <Button variant="primary" size="sm" icon={<Plus className="size-3.5" />} onClick={() => setCreating(true)}>
              {t('Back up now')}
            </Button>
          </>
        }
      />
      {backups.isPending ? (
        <div className="space-y-3 p-4">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-12 w-full" />
          ))}
        </div>
      ) : backups.error ? (
        <ErrorState error={backups.error} onRetry={() => void backups.refetch()} />
      ) : list.length === 0 ? (
        <EmptyState
          compact
          icon={<Archive />}
          title={t('No backups yet')}
          description={t('Make one before big changes like updates or new mods. You can also schedule them.')}
          action={
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setCreating(true)}>
              {t('Create first backup')}
            </Button>
          }
        />
      ) : (
        <ul className="divide-y divide-line">
          {list.map((b) => (
            <li key={b.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3 sm:px-5">
              <div className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-border bg-raised text-muted">
                <Archive className="size-4" aria-hidden />
              </div>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="truncate font-medium">{b.name}</span>
                  <BackupStatus b={b} />
                </div>
                <div className="mt-0.5 text-xs text-muted" title={formatDateTime(b.createdAt)}>
                  {formatDateTime(b.createdAt)} · {timeAgo(b.createdAt)}
                </div>
              </div>
              <div className="w-20 text-right text-[13px] text-muted tabular-nums">{b.status === 'ready' ? formatBytes(b.size) : '—'}</div>
              <div className="flex items-center gap-1">
                <Button size="sm" icon={<ArchiveRestore className="size-3.5" />} disabled={b.status !== 'ready'} onClick={() => restore(b)}>
                  {t('Restore')}
                </Button>
                <Menu
                  label={t('Backup actions')}
                  trigger={(p) => (
                    <IconButton {...p} size="sm" label={t('More actions for {name}', { name: b.name })}>
                      <EllipsisVertical className="size-4" />
                    </IconButton>
                  )}
                  items={[{ label: t('Delete backup'), icon: <Trash />, danger: true, disabled: b.status === 'creating', onSelect: () => void remove(b) }]}
                />
              </div>
            </li>
          ))}
        </ul>
      )}

      <Dialog
        open={creating}
        onClose={() => setCreating(false)}
        size="sm"
        title={t('Back up {name}', { name: server.name })}
        description={t('Copies the whole server folder. Running servers are backed up live; for a perfectly consistent world, stop the server first.')}
        footer={
          <>
            <Button variant="ghost" onClick={() => setCreating(false)}>
              {t('Cancel')}
            </Button>
            <Button variant="primary" type="submit" form="backup-form" loading={create.isPending}>
              {t('Start backup')}
            </Button>
          </>
        }
      >
        <form
          id="backup-form"
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate();
          }}
        >
          <TextField label={t('Name (optional)')} placeholder={t('e.g. Before 1.21 update')} value={name} onChange={(e) => setName(e.target.value)} maxLength={80} data-autofocus />
        </form>
      </Dialog>
    </section>
  );
}
