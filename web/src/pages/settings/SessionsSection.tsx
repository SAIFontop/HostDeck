import { useQueryClient } from '@tanstack/react-query';
import { LogOut, Monitor, MonitorSmartphone, Smartphone, SquareTerminal, Tablet } from 'lucide-react';
import { useState } from 'react';
import { useNavigate } from 'react-router';
import { errorMessage } from '@/api/client';
import { authApi } from '@/api/endpoints';
import { qk, useSessions } from '@/api/queries';
import type { Session } from '@/api/types';
import { Button } from '@/components/ui/Button';
import { Badge, CardHeader, EmptyState, ErrorState, Skeleton } from '@/components/ui/Feedback';
import { t } from '@/i18n';
import { formatDateTime, timeAgo } from '@/lib/format';
import { useNow } from '@/lib/useNow';
import { parseUserAgent, type DeviceKind } from '@/lib/useragent';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';

function DeviceIcon({ kind }: { kind: DeviceKind }) {
  const cls = 'size-5';
  if (kind === 'mobile') return <Smartphone className={cls} aria-hidden />;
  if (kind === 'tablet') return <Tablet className={cls} aria-hidden />;
  if (kind === 'cli') return <SquareTerminal className={cls} aria-hidden />;
  return <Monitor className={cls} aria-hidden />;
}

const ACTIVE_MS = 5 * 60_000;

export function SessionsSection() {
  const sessions = useSessions();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [busy, setBusy] = useState<string | null>(null);
  const now = useNow(30_000);

  const list = [...(sessions.data ?? [])].sort((a, b) => (a.current === b.current ? b.lastSeenAt.localeCompare(a.lastSeenAt) : a.current ? -1 : 1));
  const others = list.filter((s) => !s.current);

  const revoke = async (s: Session) => {
    const ua = parseUserAgent(s.userAgent);
    const ok = await confirm({
      title: s.current ? t('Sign out of this device?') : t('Revoke this session?'),
      description: s.current
        ? t('You will be returned to the sign-in page.')
        : t('{browser} on {os} ({ip}) is signed out immediately and has to sign in again.', { browser: ua.browser, os: ua.os, ip: s.ip }),
      confirmLabel: s.current ? t('Sign out') : t('Revoke'),
      danger: true,
    });
    if (!ok) return;
    setBusy(s.id);
    try {
      await authApi.revokeSession(s.id);
      if (s.current) {
        qc.clear();
        navigate('/login', { replace: true });
        return;
      }
      qc.setQueryData<Session[]>(qk.sessions, (l) => l?.filter((x) => x.id !== s.id));
      toast.success(t('Session revoked'));
    } catch (e) {
      toast.error(t('Could not revoke session'), errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const revokeOthers = async () => {
    const ok = await confirm({
      title: t.plural(others.length, 'Sign out {n} other session?', 'Sign out {n} other sessions?'),
      description: t('Every device except this one is signed out. Do this if you signed in on a shared computer or think your password leaked.'),
      confirmLabel: t('Sign out others'),
      danger: true,
    });
    if (!ok) return;
    setBusy('others');
    try {
      await authApi.revokeOthers();
      qc.setQueryData<Session[]>(qk.sessions, (l) => l?.filter((x) => x.current));
      toast.success(t('Signed out all other sessions'));
    } catch (e) {
      toast.error(t('Could not sign out other sessions'), errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <section className="card overflow-hidden" aria-label={t('Sessions')}>
      <CardHeader
        title={t('Active sessions')}
        description={t('Devices currently signed in to your account. Revoke anything you don’t recognise.')}
        action={
          others.length > 0 && (
            <Button size="sm" variant="subtle-danger" icon={<LogOut className="size-3.5" />} loading={busy === 'others'} onClick={revokeOthers}>
              {t('Sign out all other sessions')}
            </Button>
          )
        }
      />
      {sessions.isPending ? (
        <div className="space-y-3 p-4">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-14 w-full" />
          ))}
        </div>
      ) : sessions.error ? (
        <ErrorState error={sessions.error} onRetry={() => void sessions.refetch()} />
      ) : list.length === 0 ? (
        <EmptyState compact icon={<MonitorSmartphone />} title={t('No sessions')} />
      ) : (
        <ul className="divide-y divide-line">
          {list.map((s) => {
            const ua = parseUserAgent(s.userAgent);
            const active = s.current || now - new Date(s.lastSeenAt).getTime() < ACTIVE_MS;
            return (
              <li key={s.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-4 sm:px-5">
                <span className={`flex size-11 shrink-0 items-center justify-center rounded-xl border ${s.current ? 'border-accent-line bg-accent-soft text-accent-text' : 'border-border bg-raised text-muted'}`}>
                  <DeviceIcon kind={ua.device} />
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-semibold">
                      {ua.browser} <span className="font-normal text-muted">{t('on')}</span> {ua.os}
                    </span>
                    {s.current && <Badge tone="accent">{t('This device')}</Badge>}
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-x-2.5 text-xs text-muted">
                    <span className="font-mono">{s.ip}</span>
                    <span aria-hidden>·</span>
                    <span className="inline-flex items-center gap-1.5" title={formatDateTime(s.lastSeenAt)}>
                      {active && <span className="size-1.5 rounded-full bg-running" aria-hidden />}
                      {s.current ? t('Active now') : t('Last seen {when}', { when: timeAgo(s.lastSeenAt) })}
                    </span>
                    <span aria-hidden>·</span>
                    <span title={formatDateTime(s.createdAt)}>{t('Signed in {when}', { when: timeAgo(s.createdAt) })}</span>
                  </div>
                  <div className="mt-1 truncate font-mono text-[11px] text-faint" title={s.userAgent}>
                    {s.userAgent}
                  </div>
                </div>
                <Button size="sm" variant={s.current ? 'ghost' : 'secondary'} loading={busy === s.id} onClick={() => revoke(s)}>
                  {s.current ? t('Sign out') : t('Revoke')}
                </Button>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
