import { useQueryClient } from '@tanstack/react-query';
import { errorMessage } from '@/api/client';
import { backupsApi } from '@/api/endpoints';
import { qk } from '@/api/queries';
import type { Backup, Server } from '@/api/types';
import { t } from '@/i18n';
import { formatBytes, formatDateTime } from '@/lib/format';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';

export function useBackupActions(server: Pick<Server, 'id' | 'name' | 'status'>) {
  const qc = useQueryClient();
  const restore = async (b: Backup) => {
    const ok = await confirm({
      title: t('Restore “{name}”?', { name: b.name }),
      description: (
        <>
          <p>{t('{server} will be stopped and its files replaced with this backup from {when}.', { server: server.name, when: formatDateTime(b.createdAt) })}</p>
          <p className="mt-2">{t('Anything changed since then is lost. Make a fresh backup first if you’re unsure.')}</p>
        </>
      ),
      confirmLabel: t('Stop and restore'),
      danger: true,
    });
    if (!ok) return;
    await toast
      .promise(backupsApi.restore(server.id, b.id), { loading: t('Restoring {name}…', { name: b.name }), success: t('Restore started'), error: t('Restore failed') })
      .catch(() => {});
    void qc.invalidateQueries({ queryKey: qk.server(server.id) });
  };
  const remove = async (b: Backup) => {
    const ok = await confirm({
      title: t('Delete backup “{name}”?', { name: b.name }),
      description: t('The archive ({size}) is permanently deleted from disk.', { size: formatBytes(b.size) }),
      confirmLabel: t('Delete backup'),
      danger: true,
    });
    if (!ok) return;
    try {
      await backupsApi.remove(server.id, b.id);
      qc.setQueryData<Backup[]>(qk.backups(server.id), (l) => l?.filter((x) => x.id !== b.id));
      toast.success(t('Backup deleted'));
    } catch (e) {
      toast.error(t('Could not delete backup'), errorMessage(e));
    }
  };
  return { restore, remove };
}
