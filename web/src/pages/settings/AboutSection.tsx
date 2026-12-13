import { Copy } from 'lucide-react';
import type { ReactNode } from 'react';
import { useSystem } from '@/api/queries';
import { Logo } from '@/components/GameIcon';
import { Button } from '@/components/ui/Button';
import { Card, CardHeader, ErrorState, Meter, Skeleton } from '@/components/ui/Feedback';
import { t } from '@/i18n';
import { copyText } from '@/lib/download';
import { formatDateTime, formatDuration, formatMB } from '@/lib/format';
import { useLive } from '@/stores/live';
import { toast } from '@/stores/toasts';

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-1 px-5 py-3 sm:grid-cols-[200px_minmax(0,1fr)] sm:gap-4">
      <dt className="text-[13px] text-muted">{label}</dt>
      <dd className="min-w-0 text-[13px] break-words">{children}</dd>
    </div>
  );
}

export function AboutSection() {
  const q = useSystem();
  const live = useLive((s) => s.system);
  const sys = live ?? q.data;

  const report = sys
    ? [
        `HostDeck ${sys.version}`,
        `Panel ${__PANEL_VERSION__} (${__BUILD_TIME__})`,
        `${sys.os} ${sys.arch} · ${sys.hostname}`,
        `CPU ${sys.cpu.model} × ${sys.cpu.cores}`,
        `RAM ${formatMB(sys.memory.usedMB)} / ${formatMB(sys.memory.totalMB)}`,
        `Disk ${formatMB(sys.disk.usedMB)} / ${formatMB(sys.disk.totalMB)}`,
        `Uptime ${formatDuration(sys.uptimeSec)}`,
        `Browser ${navigator.userAgent}`,
      ].join('\n')
    : '';

  return (
    <div className="space-y-4">
      <Card>
        <div className="flex flex-wrap items-center gap-4 p-5">
          <Logo size={48} />
          <div className="min-w-0 flex-1">
            <div className="text-lg font-bold">HostDeck</div>
            <div className="text-[13px] text-muted">{t('Self-hosted game server manager. One-time purchase, free updates.')}</div>
          </div>
          {sys && (
            <Button size="sm" icon={<Copy className="size-3.5" />} onClick={async () => (await copyText(report)) && toast.success(t('System info copied'), t('Paste it into a support request.'))}>
              {t('Copy system info')}
            </Button>
          )}
        </div>
      </Card>
      <Card>
        <CardHeader title={t('Version')} />
        <dl className="divide-y divide-line">
          <Row label={t('HostDeck')}>{sys ? <span className="font-mono">{sys.version}</span> : <Skeleton className="h-4 w-24" />}</Row>
          <Row label={t('Panel')}>
            <span className="font-mono">{__PANEL_VERSION__}</span> <span className="text-muted">· {t('built {when}', { when: formatDateTime(__BUILD_TIME__) })}</span>
          </Row>
        </dl>
      </Card>
      <Card>
        <CardHeader title={t('System')} />
        {q.error && !sys ? (
          <ErrorState error={q.error} onRetry={() => void q.refetch()} />
        ) : !sys ? (
          <div className="space-y-3 p-5">
            {[0, 1, 2, 3, 4].map((i) => (
              <Skeleton key={i} className="h-4 w-2/3" />
            ))}
          </div>
        ) : (
          <dl className="divide-y divide-line">
            <Row label={t('Hostname')}>
              <span className="font-mono">{sys.hostname}</span>
            </Row>
            <Row label={t('Operating system')}>
              {sys.os} <span className="text-muted">({sys.arch})</span>
            </Row>
            <Row label={t('Processor')}>
              {sys.cpu.model} <span className="text-muted">· {t.plural(sys.cpu.cores, '{n} thread', '{n} threads')}</span>
            </Row>
            <Row label={t('CPU usage')}>
              <div className="flex max-w-sm items-center gap-3">
                <Meter className="flex-1" value={sys.cpu.usage} />
                <span className="w-10 text-right tabular-nums">{Math.round(sys.cpu.usage)}%</span>
              </div>
            </Row>
            <Row label={t('Memory')}>
              <div className="flex max-w-sm items-center gap-3">
                <Meter className="flex-1" value={(sys.memory.usedMB / sys.memory.totalMB) * 100} />
                <span className="text-right whitespace-nowrap tabular-nums">
                  {formatMB(sys.memory.usedMB)} / {formatMB(sys.memory.totalMB, 0)}
                </span>
              </div>
            </Row>
            <Row label={t('Disk')}>
              <div className="flex max-w-sm items-center gap-3">
                <Meter className="flex-1" value={(sys.disk.usedMB / sys.disk.totalMB) * 100} color="#22C55E" />
                <span className="text-right whitespace-nowrap tabular-nums">
                  {formatMB(sys.disk.usedMB, 0)} / {formatMB(sys.disk.totalMB)}
                </span>
              </div>
            </Row>
            <Row label={t('Host uptime')}>{formatDuration(sys.uptimeSec)}</Row>
          </dl>
        )}
      </Card>
    </div>
  );
}
