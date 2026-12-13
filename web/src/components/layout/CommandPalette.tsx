import { useQueryClient } from '@tanstack/react-query';
import { clsx } from 'clsx';
import {
  Archive,
  ArrowRight,
  CalendarClock,
  CornerDownLeft,
  FolderOpen,
  Info,
  KeyRound,
  LayoutDashboard,
  LogOut,
  MonitorSmartphone,
  Play,
  Plus,
  RotateCw,
  ScrollText,
  Search,
  Server,
  Square,
  SquareTerminal,
  UserRound,
  Users,
} from 'lucide-react';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useNavigate } from 'react-router';
import { authApi, serversApi } from '@/api/endpoints';
import { useServers } from '@/api/queries';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { canStart, canStop } from '@/lib/status';
import { toast } from '@/stores/toasts';
import { useUi } from '@/stores/ui';
import { ServerIcon } from '../ServerIcon';
import { Kbd, StatusBadge } from '../ui/Feedback';

type Command = {
  id: string;
  group: string;
  label: string;
  keywords?: string;
  icon: ReactNode;
  aside?: ReactNode;
  run: () => void;
};

/** Subsequence fuzzy score: higher is better, -1 = no match. */
function score(query: string, text: string): number {
  if (!query) return 0;
  const q = query.toLowerCase();
  const s = text.toLowerCase();
  const idx = s.indexOf(q);
  if (idx >= 0) return 1000 - idx * 2 - (s.length - q.length) * 0.1;
  let qi = 0;
  let last = -1;
  let gaps = 0;
  for (let i = 0; i < s.length && qi < q.length; i++) {
    if (s[i] === q[qi]) {
      if (last >= 0) gaps += i - last - 1;
      last = i;
      qi++;
    }
  }
  return qi === q.length ? 500 - gaps : -1;
}

export function CommandPalette() {
  const open = useUi((s) => s.paletteOpen);
  const setOpen = useUi((s) => s.setPalette);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setOpen(!useUi.getState().paletteOpen);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [setOpen]);

  if (!open) return null;
  return <Palette onClose={() => setOpen(false)} />;
}

function Palette({ onClose }: { onClose: () => void }) {
  const navigate = useNavigate();
  const user = useCurrentUser();
  const serversData = useServers().data;
  const servers = useMemo(() => serversData ?? [], [serversData]);
  const qc = useQueryClient();
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const prevFocus = useRef<HTMLElement | null>(null);

  useEffect(() => {
    prevFocus.current = document.activeElement as HTMLElement | null;
    input.current?.focus();
    return () => prevFocus.current?.focus?.();
  }, []);

  const commands = useMemo<Command[]>(() => {
    const go = (to: string) => () => navigate(to);
    const power = (id: string, name: string, action: 'start' | 'stop' | 'restart') => () =>
      void toast
        .promise(serversApi.power(id, action), {
          loading: t('Sending {action} to {name}…', { action, name }),
          success: action === 'start' ? t('Starting {name}', { name }) : action === 'stop' ? t('Stopping {name}', { name }) : t('Restarting {name}', { name }),
          error: t('Could not {action} {name}', { action, name }),
        })
        .catch(() => {});
    const nav = t('Navigate');
    const cmds: Command[] = [
      { id: 'nav-dash', group: nav, label: t('Dashboard'), icon: <LayoutDashboard />, run: go('/') },
      { id: 'nav-servers', group: nav, label: t('Servers'), icon: <Server />, run: go('/servers') },
      { id: 'nav-backups', group: nav, label: t('Backups'), icon: <Archive />, run: go('/backups') },
      ...(isAdmin(user)
        ? [
            { id: 'nav-new', group: t('Actions'), label: t('Create a new server'), keywords: 'add install new game', icon: <Plus />, run: go('/servers/new') },
            { id: 'nav-users', group: nav, label: t('Users'), icon: <Users />, run: go('/users') },
          ]
        : []),
      { id: 'set-account', group: t('Settings'), label: t('Account & password'), keywords: 'password 2fa totp', icon: <UserRound />, run: go('/settings/account') },
      { id: 'set-sessions', group: t('Settings'), label: t('Active sessions'), keywords: 'devices sign out revoke', icon: <MonitorSmartphone />, run: go('/settings/sessions') },
      { id: 'set-keys', group: t('Settings'), label: t('Keys & accounts'), keywords: 'license cfx steam gslt curseforge api', icon: <KeyRound />, run: go('/settings/keys') },
      ...(isAdmin(user)
        ? [{ id: 'set-audit', group: t('Settings'), label: t('Audit log'), keywords: 'history events', icon: <ScrollText />, run: go('/settings/audit') }]
        : []),
      { id: 'set-about', group: t('Settings'), label: t('About HostDeck'), keywords: 'version system info', icon: <Info />, run: go('/settings/about') },
    ];
    for (const s of servers) {
      const g = t('Servers');
      cmds.push({
        id: `srv-${s.id}`,
        group: g,
        label: s.name,
        keywords: `${s.game} ${s.status}`,
        icon: <ServerIcon server={s} size={20} className="rounded-[5px]" />,
        aside: <StatusBadge status={s.status} size="sm" />,
        run: go(`/servers/${s.id}`),
      });
      const a = t('Server actions');
      cmds.push({ id: `con-${s.id}`, group: a, label: t('Console: {name}', { name: s.name }), icon: <SquareTerminal />, run: go(`/servers/${s.id}/console`) });
      cmds.push({ id: `fil-${s.id}`, group: a, label: t('Files: {name}', { name: s.name }), icon: <FolderOpen />, run: go(`/servers/${s.id}/files`) });
      cmds.push({ id: `sch-${s.id}`, group: a, label: t('Schedules: {name}', { name: s.name }), icon: <CalendarClock />, run: go(`/servers/${s.id}/schedules`) });
      if (canStart(s.status)) cmds.push({ id: `start-${s.id}`, group: a, label: t('Start {name}', { name: s.name }), icon: <Play className="text-running" />, run: power(s.id, s.name, 'start') });
      if (canStop(s.status)) {
        cmds.push({ id: `restart-${s.id}`, group: a, label: t('Restart {name}', { name: s.name }), icon: <RotateCw />, run: power(s.id, s.name, 'restart') });
        cmds.push({ id: `stop-${s.id}`, group: a, label: t('Stop {name}', { name: s.name }), icon: <Square className="text-crashed" />, run: power(s.id, s.name, 'stop') });
      }
    }
    cmds.push({
      id: 'signout',
      group: t('Account'),
      label: t('Sign out'),
      keywords: 'logout log out',
      icon: <LogOut />,
      run: () => {
        void authApi.logout().finally(() => {
          qc.clear();
          navigate('/login', { replace: true });
        });
      },
    });
    return cmds;
  }, [servers, user, navigate, qc]);

  const results = useMemo(() => {
    const q = query.trim();
    if (!q) return commands.filter((c) => !c.id.startsWith('con-') && !c.id.startsWith('fil-') && !c.id.startsWith('sch-') && !c.id.startsWith('start-') && !c.id.startsWith('stop-') && !c.id.startsWith('restart-'));
    return commands
      .map((c) => ({ c, s: Math.max(score(q, c.label), score(q, c.keywords ?? '') - 100, score(q, c.group) - 300) }))
      .filter((x) => x.s >= 0)
      .sort((a, b) => b.s - a.s)
      .slice(0, 30)
      .map((x) => x.c);
  }, [commands, query]);

  const activeIndex = Math.min(active, Math.max(0, results.length - 1));

  useEffect(() => {
    list.current?.querySelector<HTMLElement>(`[data-index="${activeIndex}"]`)?.scrollIntoView({ block: 'nearest' });
  }, [activeIndex]);

  const run = (c: Command | undefined) => {
    if (!c) return;
    onClose();
    c.run();
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActive((activeIndex + 1) % Math.max(1, results.length));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActive((activeIndex - 1 + results.length) % Math.max(1, results.length));
    } else if (e.key === 'Enter') {
      e.preventDefault();
      run(results[activeIndex]);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
    } else if (e.key === 'Tab') {
      e.preventDefault();
    }
  };

  // Group while keeping order of results.
  const groups: { name: string; items: { c: Command; i: number }[] }[] = [];
  results.forEach((c, i) => {
    let g = groups.find((x) => x.name === c.group);
    if (!g) groups.push((g = { name: c.group, items: [] }));
    g.items.push({ c, i });
  });

  return createPortal(
    <div className="fixed inset-0 z-[55] flex items-start justify-center px-3 pt-[10vh] sm:pt-[14vh]" onKeyDown={onKeyDown}>
      <div className="absolute inset-0 animate-fade-in bg-black/60 backdrop-blur-[2px]" onClick={onClose} aria-hidden />
      <div
        role="dialog"
        aria-modal="true"
        aria-label={t('Command palette')}
        className="relative w-full max-w-[620px] animate-pop-in overflow-hidden rounded-2xl border border-border bg-[#141821] shadow-[0_32px_90px_-12px_rgba(0,0,0,.8)]"
      >
        <div className="flex items-center gap-3 border-b border-line px-4">
          <Search className="size-4.5 shrink-0 text-muted" aria-hidden />
          <input
            ref={input}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActive(0);
            }}
            placeholder={t('Type a command or search…')}
            className="h-14 min-w-0 flex-1 bg-transparent text-[15px] text-text outline-none placeholder:text-faint"
            role="combobox"
            aria-expanded="true"
            aria-controls="palette-list"
            aria-activedescendant={results[activeIndex] ? `pal-${results[activeIndex].id}` : undefined}
            aria-autocomplete="list"
          />
          <Kbd>Esc</Kbd>
        </div>
        <div ref={list} id="palette-list" role="listbox" className="max-h-[min(440px,60vh)] overflow-y-auto p-2">
          {results.length === 0 && <div className="px-3 py-10 text-center text-sm text-muted">{t('No results for “{q}”', { q: query })}</div>}
          {groups.map((g) => (
            <div key={g.name} role="group" aria-label={g.name} className="mb-1">
              <div className="px-3 pt-2 pb-1 text-[11px] font-semibold tracking-wide text-faint uppercase">{g.name}</div>
              {g.items.map(({ c, i }) => (
                <div
                  key={c.id}
                  id={`pal-${c.id}`}
                  role="option"
                  aria-selected={i === activeIndex}
                  data-index={i}
                  onMouseMove={() => i !== activeIndex && setActive(i)}
                  onClick={() => run(c)}
                  className={clsx(
                    'flex h-11 cursor-pointer items-center gap-3 rounded-lg px-3 text-sm [&>svg]:size-4 [&>svg]:shrink-0',
                    i === activeIndex ? 'bg-raised text-text' : 'text-[#c8ccd8]',
                  )}
                >
                  <span className="flex size-5 shrink-0 items-center justify-center text-muted [&>svg]:size-4">{c.icon}</span>
                  <span className="min-w-0 flex-1 truncate">{c.label}</span>
                  {c.aside}
                  {i === activeIndex && <CornerDownLeft className="size-3.5 text-faint" aria-hidden />}
                </div>
              ))}
            </div>
          ))}
        </div>
        <div className="flex items-center gap-4 border-t border-line px-4 py-2.5 text-xs text-faint">
          <span className="flex items-center gap-1.5">
            <Kbd>↑</Kbd>
            <Kbd>↓</Kbd> {t('navigate')}
          </span>
          <span className="flex items-center gap-1.5">
            <Kbd>↵</Kbd> {t('open')}
          </span>
          <span className="ml-auto hidden items-center gap-1 sm:flex">
            HostDeck <ArrowRight className="size-3" aria-hidden />
          </span>
        </div>
      </div>
    </div>,
    document.body,
  );
}
