import { clsx } from 'clsx';
import { LoaderCircle, RotateCw } from 'lucide-react';
import { useMemo } from 'react';
import { Link } from 'react-router';
import { serversApi } from '@/api/endpoints';
import type { Server } from '@/api/types';
import { Button } from '@/components/ui/Button';
import { Sparkline } from '@/components/ui/Sparkline';
import type { ServerSocketApi } from '@/features/live';
import { t } from '@/i18n';
import { stripAnsi } from '@/lib/ansi';
import { formatDuration, formatMB } from '@/lib/format';
import { useLive } from '@/stores/live';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';

const EMPTY: { t: number; cpu: number; mem: number; players: number }[] = [];

function SparkCard({ label, value, sub, data, color, max }: { label: string; value: string; sub?: string; data: [number[], number[]]; color: string; max?: number }) {
  return (
    <div className="card overflow-hidden">
      <div className="flex items-baseline justify-between px-4 pt-3.5 text-[13px]">
        <span className="text-muted">{label}</span>
        <span className="font-semibold tabular-nums">
          {value}
          {sub && <span className="ml-1 font-normal text-faint">{sub}</span>}
        </span>
      </div>
      <div className="mt-1">
        {data[0].length > 0 ? (
          <Sparkline data={data} color={color} max={max} height={46} label={t('{label} history', { label })} />
        ) : (
          <div className="flex h-[46px] items-end px-4 pb-2 text-xs text-faint">{t('No data while offline')}</div>
        )}
      </div>
    </div>
  );
}

export function StatsAside({ server }: { server: Server }) {
  const history = useLive((s) => s.serverHistory[server.id] ?? EMPTY);
  const online = !!server.stats && (server.status === 'running' || server.status === 'starting');
  const cpuCap = server.limits.cpuPercent || undefined;

  const series = useMemo(() => {
    const ts = history.map((h) => h.t);
    return {
      cpu: [ts, history.map((h) => h.cpu)] as [number[], number[]],
      mem: [ts, history.map((h) => h.mem)] as [number[], number[]],
      players: [ts, history.map((h) => h.players)] as [number[], number[]],
    };
  }, [history]);
  const shown = online ? series : { cpu: [[], []] as [number[], number[]], mem: [[], []] as [number[], number[]], players: [[], []] as [number[], number[]] };

  const row = (k: string, v: string, tone?: 'on' | 'off') => (
    <div className="flex justify-between gap-3">
      <dt className="text-muted">{k}</dt>
      <dd className={clsx('text-right', tone === 'on' && 'text-running', tone === 'off' && 'text-faint')}>{v}</dd>
    </div>
  );

  return (
    <aside className="grid gap-3 sm:grid-cols-3 xl:grid-cols-1" aria-label={t('Live stats')}>
      <SparkCard label={t('CPU')} value={online ? `${Math.round(server.stats!.cpu)}%` : '—'} sub={cpuCap ? `/ ${cpuCap}%` : undefined} data={shown.cpu} color="#6655E0" max={cpuCap} />
      <SparkCard label={t('Memory')} value={online ? formatMB(server.stats!.memoryMB) : '—'} sub={`/ ${formatMB(server.limits.memoryMB, 0)}`} data={shown.mem} color="#8B7CF0" max={server.limits.memoryMB} />
      <SparkCard label={t('Players')} value={online ? String(server.stats!.players) : '—'} sub={online ? `/ ${server.stats!.maxPlayers}` : undefined} data={shown.players} color="#60A5FA" max={online ? Math.max(4, server.stats!.maxPlayers) : undefined} />
      <div className="card p-4 text-[13px] sm:col-span-3 xl:col-span-1">
        <h2 className="mb-3 font-semibold">{t('Overview')}</h2>
        <dl className="space-y-2">
          {row(t('Uptime'), online ? formatDuration(server.stats!.uptimeSec) : '—')}
          {row(t('Ports'), server.ports.map((p) => `${p.port}/${p.protocol}`).join(', ') || '—')}
          {row(t('Auto-start on boot'), server.autoStart ? t('On') : t('Off'), server.autoStart ? 'on' : 'off')}
          {row(t('Auto-restart on crash'), server.autoRestart ? t('On') : t('Off'), server.autoRestart ? 'on' : 'off')}
          {row(t('Sleep when empty'), server.sleepWhenEmptyMin ? t('{n} min', { n: server.sleepWhenEmptyMin }) : t('Off'), server.sleepWhenEmptyMin ? 'on' : 'off')}
        </dl>
        <Link to={`/servers/${server.id}/settings`} className="mt-3 inline-block text-[13px] font-medium text-accent-text hover:text-white">
          {t('Change settings')}
        </Link>
      </div>
    </aside>
  );
}

export function InstallBanner({ server, sock }: { server: Server; sock: ServerSocketApi }) {
  const failed = server.status === 'install_failed';
  const pct = Math.round((sock.install.progress ?? 0) * 100);
  const last = sock.install.lines[sock.install.lines.length - 1];
  return (
    <div className={clsx('card flex flex-wrap items-center gap-4 p-4', failed ? 'border-[#5A1F24] bg-[#1c0d10]' : 'border-accent-line bg-accent-soft')} role="status">
      {!failed && <LoaderCircle className="size-5 animate-spin text-accent-text" aria-hidden />}
      <div className="min-w-0 flex-1">
        <div className="font-semibold">{failed ? t('Installation failed') : t('Installing… {pct}%', { pct })}</div>
        <div className="mt-0.5 truncate font-mono text-xs text-muted">{last ? stripAnsi(last) : t('Waiting for the installer…')}</div>
        {!failed && (
          <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-black/30">
            <div className="h-full rounded-full bg-accent transition-[width] duration-500" style={{ width: `${Math.max(2, pct)}%` }} />
          </div>
        )}
      </div>
      {failed && (
        <Button
          variant="primary"
          icon={<RotateCw className="size-4" />}
          onClick={async () => {
            if (!(await confirm({ title: t('Reinstall {name}?', { name: server.name }), description: t('The install runs again from the blueprint.'), confirmLabel: t('Reinstall') }))) return;
            void toast.promise(serversApi.reinstall(server.id), { loading: t('Starting reinstall…'), success: t('Reinstall started'), error: t('Could not reinstall') }).catch(() => {});
          }}
        >
          {t('Retry install')}
        </Button>
      )}
    </div>
  );
}
