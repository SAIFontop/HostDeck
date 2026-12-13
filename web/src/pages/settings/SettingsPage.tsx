import { clsx } from 'clsx';
import { Info, KeyRound, MonitorSmartphone, ScrollText, UserRound, Users } from 'lucide-react';
import { Navigate, NavLink, useParams } from 'react-router';
import { PageHeader } from '@/components/ui/Feedback';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { UsersPanel } from '../UsersPanel';
import { AboutSection } from './AboutSection';
import { AccountSection } from './AccountSection';
import { AuditSection } from './AuditSection';
import { KeysSection } from './KeysSection';
import { SessionsSection } from './SessionsSection';

const SECTIONS = (admin: boolean) =>
  [
    { id: 'account', label: t('Account'), icon: UserRound },
    { id: 'sessions', label: t('Sessions'), icon: MonitorSmartphone },
    { id: 'keys', label: t('Keys & accounts'), icon: KeyRound },
    ...(admin
      ? [
          { id: 'users', label: t('Users & roles'), icon: Users },
          { id: 'audit', label: t('Audit log'), icon: ScrollText },
        ]
      : []),
    { id: 'about', label: t('About'), icon: Info },
  ] as const;

export default function SettingsPage() {
  const { section = 'account' } = useParams();
  const user = useCurrentUser();
  const sections = SECTIONS(isAdmin(user));
  if (!sections.some((s) => s.id === section)) return <Navigate to="/settings/account" replace />;

  return (
    <div className="space-y-6">
      <PageHeader title={t('Settings')} />
      <div className="grid items-start gap-6 xl:grid-cols-[220px_minmax(0,1fr)]">
        <nav aria-label={t('Settings sections')} className="-mx-4 overflow-x-auto px-4 [scrollbar-width:none] xl:sticky xl:top-24 xl:mx-0 xl:overflow-visible xl:px-0">
          <ul className="flex gap-1 xl:flex-col">
            {sections.map((s) => (
              <li key={s.id}>
                <NavLink
                  to={`/settings/${s.id}`}
                  className={({ isActive }) =>
                    clsx(
                      'flex h-10 items-center gap-2.5 rounded-lg px-3 text-sm whitespace-nowrap transition-colors',
                      isActive ? 'bg-raised font-semibold text-text' : 'text-muted hover:bg-raised/60 hover:text-text',
                    )
                  }
                >
                  <s.icon className="size-4 shrink-0" aria-hidden />
                  {s.label}
                </NavLink>
              </li>
            ))}
          </ul>
        </nav>
        <div className="min-w-0">
          {section === 'account' && <AccountSection />}
          {section === 'sessions' && <SessionsSection />}
          {section === 'keys' && <KeysSection />}
          {section === 'users' && <UsersPanel />}
          {section === 'audit' && <AuditSection />}
          {section === 'about' && <AboutSection />}
        </div>
      </div>
    </div>
  );
}
