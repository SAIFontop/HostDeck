import { clsx } from 'clsx';
import { ChevronsLeft, ChevronsRight, X } from 'lucide-react';
import { useEffect } from 'react';
import { NavLink, useLocation } from 'react-router';
import { useSystem } from '@/api/queries';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { formatDuration } from '@/lib/format';
import { useLive } from '@/stores/live';
import { useUi } from '@/stores/ui';
import { Logo } from '../GameIcon';
import { navItems } from './nav';

function NavList({ collapsed, onNavigate }: { collapsed: boolean; onNavigate?: () => void }) {
  const user = useCurrentUser();
  return (
    <nav aria-label={t('Main')} className="flex flex-col gap-0.5">
      {navItems()
        .filter((n) => !n.adminOnly || isAdmin(user))
        .map((n) => (
          <NavLink
            key={n.to}
            to={n.to}
            end={n.end}
            onClick={onNavigate}
            title={collapsed ? n.label : undefined}
            className={({ isActive }) =>
              clsx(
                'group relative flex h-10 items-center gap-3 rounded-lg text-sm transition-colors',
                collapsed ? 'justify-center px-0' : 'px-3',
                isActive ? 'bg-raised font-semibold text-text' : 'text-muted hover:bg-raised/60 hover:text-text',
              )
            }
          >
            {({ isActive }) => (
              <>
                {isActive && <span className="absolute top-2 bottom-2 left-0 w-[3px] rounded-r bg-accent" aria-hidden />}
                <n.icon className={clsx('size-[18px] shrink-0', isActive ? 'text-accent-text' : 'text-faint group-hover:text-muted')} aria-hidden />
                <span className={clsx(collapsed && 'sr-only')}>{n.label}</span>
              </>
            )}
          </NavLink>
        ))}
    </nav>
  );
}

function NodeCard({ collapsed }: { collapsed: boolean }) {
  const system = useSystem().data;
  const connected = useLive((s) => s.connected);
  if (collapsed) {
    return (
      <div className="flex justify-center py-2" title={connected ? t('Live connection active') : t('Reconnecting…')}>
        <span className={clsx('size-2.5 rounded-full', connected ? 'bg-running shadow-[0_0_10px_rgba(74,222,128,.6)]' : 'animate-pulse bg-starting')} />
      </div>
    );
  }
  return (
    <div className="rounded-xl border border-line bg-[#151821] p-3.5">
      <div className="flex items-center justify-between text-xs text-muted">
        <span>{t('Node')}</span>
        <span className={clsx('inline-flex items-center gap-1.5 font-medium', connected ? 'text-running' : 'text-starting')}>
          <span className={clsx('size-1.5 rounded-full', connected ? 'bg-running' : 'animate-pulse bg-starting')} aria-hidden />
          {connected ? t('Online') : t('Reconnecting')}
        </span>
      </div>
      {system ? (
        <>
          <div className="mt-1.5 truncate text-[13px] font-semibold" title={system.hostname}>
            {system.hostname}
          </div>
          <div className="mt-0.5 truncate text-xs text-muted" title={`${system.os} · ${system.arch}`}>
            {system.os}
          </div>
          <div className="mt-0.5 text-xs text-muted">
            {t('Up {d}', { d: formatDuration(system.uptimeSec) })} · v{system.version.split(' ')[0]}
          </div>
        </>
      ) : (
        <div className="mt-2 space-y-1.5">
          <div className="skeleton h-3.5 w-24" />
          <div className="skeleton h-3 w-32" />
        </div>
      )}
    </div>
  );
}

export function Sidebar() {
  const collapsed = useUi((s) => s.sidebarCollapsed);
  const toggle = useUi((s) => s.toggleSidebar);
  return (
    <aside
      className={clsx(
        'sticky top-0 hidden h-dvh shrink-0 flex-col border-r border-line bg-sidebar transition-[width] duration-200 lg:flex',
        collapsed ? 'w-[72px] px-3' : 'w-[244px] px-3.5',
      )}
    >
      <div className={clsx('flex h-16 items-center', collapsed ? 'justify-center' : 'gap-2.5 px-1.5')}>
        <Logo />
        {!collapsed && <span className="text-[17px] font-bold tracking-[-0.2px]">HostDeck</span>}
      </div>
      <div className="mt-2 flex-1 overflow-y-auto">
        <NavList collapsed={collapsed} />
      </div>
      <div className="space-y-2 pb-4">
        <NodeCard collapsed={collapsed} />
        <button
          type="button"
          onClick={toggle}
          className={clsx(
            'flex h-9 w-full items-center gap-2 rounded-lg text-[13px] text-faint hover:bg-raised hover:text-text',
            collapsed ? 'justify-center' : 'px-3',
          )}
          aria-label={collapsed ? t('Expand sidebar') : t('Collapse sidebar')}
          title={collapsed ? t('Expand sidebar') : t('Collapse sidebar')}
        >
          {collapsed ? <ChevronsRight className="size-4" /> : <ChevronsLeft className="size-4" />}
          {!collapsed && t('Collapse')}
        </button>
      </div>
    </aside>
  );
}

export function MobileNav() {
  const open = useUi((s) => s.mobileNavOpen);
  const setOpen = useUi((s) => s.setMobileNav);
  const location = useLocation();

  useEffect(() => {
    setOpen(false);
  }, [location.pathname, setOpen]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
    window.addEventListener('keydown', onKey);
    document.body.style.overflow = 'hidden';
    return () => {
      window.removeEventListener('keydown', onKey);
      document.body.style.overflow = '';
    };
  }, [open, setOpen]);

  if (!open) return null;
  return (
    <div className="fixed inset-0 z-40 lg:hidden" role="dialog" aria-modal="true" aria-label={t('Navigation')}>
      <div className="absolute inset-0 animate-fade-in bg-black/60" onClick={() => setOpen(false)} aria-hidden />
      <aside className="absolute inset-y-0 left-0 flex w-[280px] max-w-[85vw] animate-[slide-in_200ms_ease-out] flex-col border-r border-line bg-sidebar px-3.5 pb-[env(safe-area-inset-bottom)]">
        <div className="flex h-16 items-center justify-between gap-2.5 px-1.5">
          <div className="flex items-center gap-2.5">
            <Logo />
            <span className="text-[17px] font-bold">HostDeck</span>
          </div>
          <button
            type="button"
            onClick={() => setOpen(false)}
            className="flex size-10 items-center justify-center rounded-lg text-muted hover:bg-raised hover:text-text"
            aria-label={t('Close navigation')}
            autoFocus
          >
            <X className="size-5" />
          </button>
        </div>
        <div className="mt-2 flex-1 overflow-y-auto">
          <NavList collapsed={false} onNavigate={() => setOpen(false)} />
        </div>
        <div className="pb-4">
          <NodeCard collapsed={false} />
        </div>
      </aside>
    </div>
  );
}
