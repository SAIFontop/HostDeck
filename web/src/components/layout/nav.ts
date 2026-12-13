import { Archive, LayoutDashboard, Server, Settings, Users, type LucideIcon } from 'lucide-react';
import { t } from '@/i18n';

export type NavItem = { to: string; label: string; icon: LucideIcon; adminOnly?: boolean; end?: boolean };

export const navItems = (): NavItem[] => [
  { to: '/', label: t('Dashboard'), icon: LayoutDashboard, end: true },
  { to: '/servers', label: t('Servers'), icon: Server },
  { to: '/backups', label: t('Backups'), icon: Archive },
  { to: '/users', label: t('Users'), icon: Users, adminOnly: true },
  { to: '/settings', label: t('Settings'), icon: Settings },
];
