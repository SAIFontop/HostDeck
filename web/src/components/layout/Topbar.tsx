import { useQueryClient } from '@tanstack/react-query';
import { ChevronDown, LogOut, Menu as MenuIcon, MonitorSmartphone, Search, ShieldCheck, UserRound } from 'lucide-react';
import { useNavigate } from 'react-router';
import { authApi } from '@/api/endpoints';
import { useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { useUi } from '@/stores/ui';
import { Logo } from '../GameIcon';
import { Kbd } from '../ui/Feedback';
import { Menu } from '../ui/Menu';

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform);

export function Topbar() {
  const user = useCurrentUser();
  const setPalette = useUi((s) => s.setPalette);
  const setMobileNav = useUi((s) => s.setMobileNav);
  const navigate = useNavigate();
  const qc = useQueryClient();

  const signOut = async () => {
    try {
      await authApi.logout();
    } finally {
      qc.clear();
      navigate('/login', { replace: true });
    }
  };

  return (
    <header className="sticky top-0 z-30 flex h-16 items-center gap-3 border-b border-line bg-bg/85 px-4 backdrop-blur-md sm:px-6 lg:px-8">
      <button
        type="button"
        onClick={() => setMobileNav(true)}
        className="-ml-1 flex size-10 items-center justify-center rounded-lg text-muted hover:bg-raised hover:text-text lg:hidden"
        aria-label={t('Open navigation')}
      >
        <MenuIcon className="size-5" />
      </button>
      <div className="flex items-center gap-2 lg:hidden">
        <Logo size={26} />
        <span className="hidden font-bold min-[400px]:inline">HostDeck</span>
      </div>

      <button
        type="button"
        onClick={() => setPalette(true)}
        className="ml-auto flex h-10 items-center gap-2.5 rounded-lg border border-border bg-surface px-3 text-sm text-faint transition-colors hover:border-[#323845] hover:text-muted sm:w-72 lg:ml-0"
        aria-label={t('Search and commands')}
        aria-keyshortcuts={isMac ? 'Meta+K' : 'Control+K'}
      >
        <Search className="size-4 shrink-0" aria-hidden />
        <span className="hidden min-w-0 flex-1 truncate whitespace-nowrap text-left sm:inline">{t('Search servers, pages, actions…')}</span>
        <span className="hidden items-center gap-1 sm:flex">
          <Kbd>{isMac ? '⌘' : 'Ctrl'}</Kbd>
          <Kbd>K</Kbd>
        </span>
      </button>

      <div className="flex items-center gap-2 lg:ml-auto">
        <Menu
          label={t('Account')}
          trigger={(p) => (
            <button
              type="button"
              {...p}
              className="flex h-10 items-center gap-2.5 rounded-lg pr-2 pl-1.5 text-sm hover:bg-raised"
              aria-label={t('Account menu for {name}', { name: user.username })}
            >
              <span className="flex size-7 items-center justify-center rounded-full bg-gradient-to-br from-accent to-[#3d2fb0] text-xs font-bold text-white uppercase">
                {user.username.slice(0, 1)}
              </span>
              <span className="hidden text-left leading-tight md:block">
                <span className="block text-[13px] font-semibold">{user.username}</span>
                <span className="block text-[11px] text-muted capitalize">{t(user.role)}</span>
              </span>
              <ChevronDown className="hidden size-3.5 text-muted md:block" aria-hidden />
            </button>
          )}
          items={[
            { label: t('Account'), icon: <UserRound />, onSelect: () => navigate('/settings/account') },
            { label: t('Sessions'), icon: <MonitorSmartphone />, onSelect: () => navigate('/settings/sessions') },
            { label: t('Two-factor authentication'), icon: <ShieldCheck />, onSelect: () => navigate('/settings/account#2fa'), hint: user.totpEnabled ? t('On') : t('Off') },
            'separator',
            { label: t('Sign out'), icon: <LogOut />, onSelect: signOut, danger: true },
          ]}
        />
      </div>
    </header>
  );
}
