import { Copy, Play, Users } from 'lucide-react';
import { Link } from 'react-router';
import { serversApi } from '@/api/endpoints';
import type { Server } from '@/api/types';
import { t } from '@/i18n';
import { copyText } from '@/lib/download';
import { formatMB } from '@/lib/format';
import { cpuShare, serverAddress, stateLine } from '@/lib/server';
import { canStart, statusMeta } from '@/lib/status';
import { toast } from '@/stores/toasts';
import { ServerIcon } from './ServerIcon';
import { Meter, Skeleton, StatusBadge } from './ui/Feedback';

export function ServerCard({ server: s }: { server: Server }) {
  const addr = serverAddress(s);
  const meta = statusMeta(s.status);
  const live = !!s.stats && (s.status === 'running' || s.status === 'starting');
  const memPct = live ? (s.stats!.memoryMB / Math.max(1, s.limits.memoryMB)) * 100 : 0;
  const players = s.stats ? `${s.stats.players} / ${s.stats.maxPlayers}` : `0 / ${s.variables.max_players ?? '—'}`;

  return (
    <article
      className="group relative flex flex-col gap-4 rounded-card border border-line bg-surface p-[18px] transition-[border-color,box-shadow,transform] duration-200 hover:-translate-y-px hover:border-[#323846] hover:shadow-[0_12px_32px_-16px_rgba(0,0,0,.8)] focus-within:border-accent-line"
      style={{ boxShadow: s.status === 'crashed' ? `inset 0 0 0 1px ${meta.ring}` : undefined }}
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <ServerIcon server={s} />
          <div className="min-w-0">
            <h3 className="truncate text-[15px] font-semibold">
              <Link to={`/servers/${s.id}`} className="outline-none after:absolute after:inset-0 after:rounded-card focus-visible:after:outline-2 focus-visible:after:outline-accent-text">
                {s.name}
              </Link>
            </h3>
            <p className="truncate text-xs text-muted">{s.game}</p>
          </div>
        </div>
        <StatusBadge status={s.status} />
      </div>

      {s.status === 'installing' ? (
        <div className="space-y-2">
          <div className="flex justify-between text-xs text-muted">
            <span>{t('Installing files…')}</span>
          </div>
          <div className="h-1.5 overflow-hidden rounded-full bg-line">
            <div className="h-full w-1/3 animate-[shimmer_1.6s_linear_infinite] rounded-full bg-[linear-gradient(90deg,transparent,#6655E0,transparent)] bg-[length:200%_100%]" />
          </div>
        </div>
      ) : (
        <div className="grid grid-cols-3 gap-3 text-xs">
          <div className="min-w-0">
            <div className="text-muted">{t('Players')}</div>
            <div className="mt-1 flex items-center gap-1.5 text-sm font-semibold tabular-nums">
              <Users className="size-3.5 text-faint" aria-hidden />
              {players}
            </div>
          </div>
          <div className="min-w-0">
            <div className="text-muted">{t('CPU')}</div>
            <div className="mt-1 text-sm font-semibold tabular-nums">{live ? `${Math.round(s.stats!.cpu)}%` : '—'}</div>
            <Meter className="mt-1.5 h-1" value={live ? cpuShare(s) : 0} label={t('CPU usage')} />
          </div>
          <div className="min-w-0">
            <div className="text-muted">{t('RAM')}</div>
            <div className="mt-1 truncate text-sm font-semibold tabular-nums" title={`${formatMB(s.limits.memoryMB)} ${t('limit')}`}>
              {live ? formatMB(s.stats!.memoryMB) : '—'}
            </div>
            <Meter className="mt-1.5 h-1" value={memPct} label={t('Memory usage')} />
          </div>
        </div>
      )}

      <div className="flex items-center justify-between gap-2 border-t border-line pt-3 text-xs text-muted">
        {addr ? (
          <button
            type="button"
            onClick={async () => {
              if (await copyText(addr)) toast.success(t('Address copied'), addr);
            }}
            className="relative z-10 -ml-1 inline-flex min-w-0 items-center gap-1.5 rounded px-1 py-0.5 font-mono text-[12px] hover:bg-raised hover:text-text"
            title={t('Copy address')}
          >
            <span className="truncate">{addr}</span>
            <Copy className="size-3 shrink-0 opacity-0 transition-opacity group-hover:opacity-100" aria-hidden />
          </button>
        ) : (
          <span />
        )}
        <span className="flex shrink-0 items-center gap-2">
          {s.status !== 'crashed' && <span>{stateLine(s)}</span>}
          {canStart(s.status) && (
            <button
              type="button"
              onClick={() =>
                void toast
                  .promise(serversApi.power(s.id, 'start'), { loading: t('Starting {name}…', { name: s.name }), success: t('Start sent to {name}', { name: s.name }), error: t('Could not start') })
                  .catch(() => {})
              }
              className="relative z-10 -my-1 inline-flex h-7 items-center gap-1 rounded-md border border-[#1F5A36] bg-[#0F2A1A] px-2 text-[12px] font-semibold text-running transition-colors hover:bg-[#143a24]"
              aria-label={t('Start {name}', { name: s.name })}
            >
              <Play className="size-3" fill="currentColor" aria-hidden />
              {t('Start')}
            </button>
          )}
        </span>
      </div>

    </article>
  );
}

export function ServerCardSkeleton() {
  return (
    <div className="flex flex-col gap-4 rounded-card border border-line bg-surface p-[18px]">
      <div className="flex items-center gap-3">
        <Skeleton className="size-10 rounded-[10px]" />
        <div className="flex-1 space-y-2">
          <Skeleton className="h-3.5 w-36" />
          <Skeleton className="h-3 w-24" />
        </div>
        <Skeleton className="h-6 w-20 rounded-full" />
      </div>
      <div className="grid grid-cols-3 gap-3">
        {[0, 1, 2].map((i) => (
          <div key={i} className="space-y-2">
            <Skeleton className="h-3 w-12" />
            <Skeleton className="h-4 w-16" />
          </div>
        ))}
      </div>
      <Skeleton className="h-3 w-full" />
    </div>
  );
}
