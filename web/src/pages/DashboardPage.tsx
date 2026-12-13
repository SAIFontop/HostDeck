import { Cpu, HardDrive, MemoryStick, Plus, Server as ServerIcon, Users } from 'lucide-react';
import { useMemo, type ReactNode } from 'react';
import { useServers, useSystem } from '@/api/queries';
import { ServerCard, ServerCardSkeleton } from '@/components/ServerCard';
import { ButtonLink } from '@/components/ui/Button';
import { EmptyState, ErrorState, Meter, PageHeader, Skeleton } from '@/components/ui/Feedback';
import { Sparkline } from '@/components/ui/Sparkline';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { formatMB } from '@/lib/format';
import { useLive, type SeriesPoint } from '@/stores/live';

function StatTile({
  label,
  icon,
  value,
  sub,
  percent,
  color,
  history,
  loading,
}: {
  label: string;
  icon: ReactNode;
  value: ReactNode;
  sub?: ReactNode;
  percent?: number;
  color?: string;
  history?: SeriesPoint[];
  loading?: boolean;
}) {
  const data = useMemo<[number[], number[]]>(() => [history?.map((p) => p.t) ?? [], history?.map((p) => p.v) ?? []], [history]);
  return (
    <section className="card relative overflow-hidden p-3.5 sm:p-[18px]" aria-label={label}>
      <div className="flex items-center justify-between text-[13px] text-muted">
        <span>{label}</span>
        <span className="text-faint [&>svg]:size-4" aria-hidden>{icon}</span>
      </div>
      {loading ? (
        <div className="mt-3 space-y-3">
          <Skeleton className="h-7 w-24" />
          <Skeleton className="h-1.5 w-full" />
        </div>
      ) : (
        <>
          <div className="mt-2 flex flex-wrap items-baseline gap-x-1.5">
            <span className="text-[22px] font-bold tracking-[-0.5px] tabular-nums sm:text-[26px]">{value}</span>
            {sub && <span className="truncate text-xs text-muted sm:text-[13px]">{sub}</span>}
          </div>
          {history && history.length > 1 ? (
            <div className="-mx-3.5 -mb-3.5 mt-1 sm:-mx-[18px] sm:-mb-[18px]">
              <Sparkline data={data} color={color} height={40} max={100} label={t('{label} over the last few minutes', { label })} />
            </div>
          ) : (
            percent !== undefined && <Meter className="mt-3" value={percent} color={color} label={label} />
          )}
        </>
      )}
    </section>
  );
}

export function DashboardPage() {
  const user = useCurrentUser();
  const servers = useServers();
  const systemQ = useSystem();
  const liveSystem = useLive((s) => s.system);
  const cpuHistory = useLive((s) => s.cpuHistory);
  const memHistory = useLive((s) => s.memHistory);
  const system = liveSystem ?? systemQ.data;

  const list = useMemo(() => servers.data ?? [], [servers.data]);
  const running = list.filter((s) => s.status === 'running').length;
  const players = list.reduce((a, s) => a + (s.stats?.players ?? 0), 0);
  const slots = list.filter((s) => s.stats).reduce((a, s) => a + (s.stats?.maxPlayers ?? 0), 0);
  const withPlayers = list.filter((s) => (s.stats?.players ?? 0) > 0).length;

  const sorted = useMemo(() => {
    const rank: Record<string, number> = { crashed: 0, install_failed: 0, installing: 1, starting: 2, stopping: 2, running: 3, sleeping: 4, stopped: 5 };
    return [...list].sort((a, b) => (rank[a.status] ?? 9) - (rank[b.status] ?? 9) || a.name.localeCompare(b.name));
  }, [list]);

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('Dashboard')}
        description={
          !servers.data
            ? t('Loading servers…')
            : list.length === 0
              ? t('Running on {host}. Create a server to get started.', { host: system?.hostname ?? t('this machine') })
              : t('{running} of {total} servers running on {host}', { running, total: list.length, host: system?.hostname ?? t('this machine') })
        }
        actions={
          isAdmin(user) && (
            <ButtonLink to="/servers/new" variant="primary" icon={<Plus className="size-4" strokeWidth={2.5} />}>
              {t('New server')}
            </ButtonLink>
          )
        }
      />

      <div className="grid grid-cols-2 gap-2.5 sm:gap-3.5 xl:grid-cols-4">
        <StatTile
          label={t('CPU usage')}
          icon={<Cpu />}
          loading={!system}
          value={system ? `${Math.round(system.cpu.usage)}%` : ''}
          sub={system ? t.plural(system.cpu.cores, '{n} core', '{n} cores') : ''}
          percent={system?.cpu.usage}
          history={cpuHistory}
          color="#6655E0"
        />
        <StatTile
          label={t('Memory')}
          icon={<MemoryStick />}
          loading={!system}
          value={system ? formatMB(system.memory.usedMB) : ''}
          sub={system ? `/ ${formatMB(system.memory.totalMB, 0)}` : ''}
          percent={system ? (system.memory.usedMB / system.memory.totalMB) * 100 : 0}
          history={memHistory}
          color="#8B7CF0"
        />
        <StatTile
          label={t('Disk')}
          icon={<HardDrive />}
          loading={!system}
          value={system ? formatMB(system.disk.usedMB, 0) : ''}
          sub={system ? `/ ${formatMB(system.disk.totalMB, 1)}` : ''}
          percent={system ? (system.disk.usedMB / system.disk.totalMB) * 100 : 0}
          color="#22C55E"
        />
        <StatTile
          label={t('Players online')}
          icon={<Users />}
          loading={servers.isPending}
          value={players.toLocaleString()}
          sub={t.plural(withPlayers, 'on {n} server', 'across {n} servers')}
          percent={slots ? (players / slots) * 100 : 0}
          color="#60A5FA"
        />
      </div>

      <section aria-labelledby="servers-heading" className="space-y-3.5">
        <div className="flex items-center justify-between">
          <h2 id="servers-heading" className="text-[15px] font-semibold">
            {t('Servers')}
          </h2>
          {list.length > 0 && (
            <ButtonLink to="/servers" variant="ghost" size="sm">
              {t('View all')}
            </ButtonLink>
          )}
        </div>
        {servers.isPending ? (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,320px),1fr))] gap-3.5">
            {Array.from({ length: 6 }, (_, i) => (
              <ServerCardSkeleton key={i} />
            ))}
          </div>
        ) : servers.error ? (
          <div className="card">
            <ErrorState error={servers.error} onRetry={() => void servers.refetch()} title={t("Couldn't load servers")} />
          </div>
        ) : list.length === 0 ? (
          <div className="card">
            <EmptyState
              icon={<ServerIcon />}
              title={t('No servers yet')}
              description={t('Pick a game, accept its agreements and HostDeck installs everything for you. It takes a couple of minutes.')}
              action={
                isAdmin(user) && (
                  <ButtonLink to="/servers/new" variant="primary" icon={<Plus className="size-4" />}>
                    {t('Create your first server')}
                  </ButtonLink>
                )
              }
            />
          </div>
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,320px),1fr))] gap-3.5">
            {sorted.map((s) => (
              <ServerCard key={s.id} server={s} />
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
