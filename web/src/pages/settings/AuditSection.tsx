import { RefreshCw, ScrollText, Search } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useAudit } from '@/api/queries';
import type { AuditEntry } from '@/api/types';
import { IconButton } from '@/components/ui/Button';
import { Badge, CardHeader, EmptyState, ErrorState, Skeleton } from '@/components/ui/Feedback';
import { SelectField } from '@/components/ui/Field';
import { t } from '@/i18n';
import { formatDateTime, timeAgo } from '@/lib/format';

function tone(action: string): 'red' | 'amber' | 'green' | 'accent' | 'blue' | 'neutral' {
  if (/fail|crash|delete|revoke|kill|blocked/.test(action)) return 'red';
  if (/restore|reinstall|disable|password/.test(action)) return 'amber';
  if (/create|enable|setup|login$/.test(action)) return 'green';
  if (/^server\.power|command/.test(action)) return 'accent';
  if (/^key|^file/.test(action)) return 'blue';
  return 'neutral';
}

export function AuditSection() {
  const [limit, setLimit] = useState(100);
  const audit = useAudit(limit);
  const [q, setQ] = useState('');

  const rows = useMemo(() => {
    const s = q.trim().toLowerCase();
    const list: AuditEntry[] = audit.data ?? [];
    return s ? list.filter((e) => [e.user, e.action, e.target, e.ip].some((x) => x.toLowerCase().includes(s))) : list;
  }, [audit.data, q]);

  return (
    <section className="card overflow-hidden" aria-label={t('Audit log')}>
      <CardHeader
        title={t('Audit log')}
        description={t('Who did what, and from where.')}
        action={
          <>
            <label className="flex h-9 w-48 items-center gap-2 rounded-control border border-border bg-[#0f1117] px-2.5 focus-within:border-accent">
              <Search className="size-3.5 text-faint" aria-hidden />
              <span className="sr-only">{t('Filter audit log')}</span>
              <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('Filter')} className="h-full min-w-0 flex-1 bg-transparent text-[13px] outline-none" />
            </label>
            <SelectField
              aria-label={t('Entries to show')}
              value={String(limit)}
              onChange={(e) => setLimit(Number(e.target.value))}
              options={[
                { value: '100', label: t('Last 100') },
                { value: '500', label: t('Last 500') },
              ]}
              className="h-9 min-h-9 w-32"
            />
            <IconButton size="sm" label={t('Refresh')} onClick={() => void audit.refetch()}>
              <RefreshCw className={`size-3.5 ${audit.isFetching ? 'animate-spin' : ''}`} />
            </IconButton>
          </>
        }
      />
      {audit.isPending ? (
        <div className="space-y-2 p-4">
          {Array.from({ length: 8 }, (_, i) => (
            <Skeleton key={i} className="h-9 w-full" />
          ))}
        </div>
      ) : audit.error ? (
        <ErrorState error={audit.error} onRetry={() => void audit.refetch()} />
      ) : rows.length === 0 ? (
        <EmptyState compact icon={<ScrollText />} title={q ? t('No matching entries') : t('Nothing logged yet')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[680px] text-[13px]">
            <thead>
              <tr className="border-b border-line text-left text-xs text-muted">
                <th className="px-5 py-2.5 font-medium">{t('When')}</th>
                <th className="px-3 py-2.5 font-medium">{t('User')}</th>
                <th className="px-3 py-2.5 font-medium">{t('Action')}</th>
                <th className="px-3 py-2.5 font-medium">{t('Target')}</th>
                <th className="px-5 py-2.5 font-medium">{t('IP')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((e) => (
                <tr key={e.id} className="border-b border-line last:border-0 hover:bg-raised/40">
                  <td className="px-5 py-2.5 whitespace-nowrap text-muted" title={formatDateTime(e.at)}>
                    {timeAgo(e.at)}
                  </td>
                  <td className="px-3 py-2.5 font-medium">{e.user}</td>
                  <td className="px-3 py-2.5">
                    <Badge tone={tone(e.action)} className="font-mono font-medium">
                      {e.action}
                    </Badge>
                  </td>
                  <td className="max-w-[320px] truncate px-3 py-2.5 text-[#c8ccd8]" title={e.target}>
                    {e.target}
                  </td>
                  <td className="px-5 py-2.5 font-mono text-xs text-muted">{e.ip}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
