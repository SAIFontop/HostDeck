import type { ReactNode } from 'react';
import { Logo } from '@/components/GameIcon';
import { MockBanner } from '@/components/layout/MockBanner';
import { t } from '@/i18n';

export function AuthLayout({ title, subtitle, children, footer }: { title: string; subtitle?: ReactNode; children: ReactNode; footer?: ReactNode }) {
  return (
    <div className="relative flex min-h-dvh flex-col overflow-hidden bg-bg">
      <div
        aria-hidden
        className="pointer-events-none absolute -top-40 left-1/2 h-[520px] w-[900px] -translate-x-1/2 rounded-full opacity-60 blur-3xl"
        style={{ background: 'radial-gradient(closest-side, rgba(102,85,224,.28), transparent)' }}
      />
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 opacity-[0.035]"
        style={{
          backgroundImage: 'linear-gradient(#fff 1px, transparent 1px), linear-gradient(90deg, #fff 1px, transparent 1px)',
          backgroundSize: '48px 48px',
          maskImage: 'radial-gradient(ellipse at top, black 20%, transparent 70%)',
        }}
      />
      <MockBanner />
      <main className="relative flex flex-1 items-center justify-center px-4 py-10">
        <div className="w-full max-w-[400px] animate-slide-up">
          <div className="mb-8 flex flex-col items-center text-center">
            <Logo size={44} />
            <h1 className="mt-5 text-2xl font-bold tracking-[-0.4px]">{title}</h1>
            {subtitle && <p className="mt-2 text-sm text-muted">{subtitle}</p>}
          </div>
          <div className="card p-6 shadow-[0_24px_60px_-24px_rgba(0,0,0,.8)] sm:p-7">{children}</div>
          {footer && <div className="mt-6 text-center text-[13px] text-muted">{footer}</div>}
        </div>
      </main>
      <footer className="relative pb-6 text-center text-xs text-faint">
        HostDeck · {t('Self-hosted game server manager')}
      </footer>
    </div>
  );
}
