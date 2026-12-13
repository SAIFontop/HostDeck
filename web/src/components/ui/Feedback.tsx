import { clsx } from 'clsx';
import { CircleExclamationPoint, LoaderCircle, RefreshCw } from 'lucide-react';
import type { CSSProperties, ReactNode } from 'react';
import type { ServerStatus } from '@/api/types';
import { errorMessage } from '@/api/client';
import { t } from '@/i18n';
import { statusMeta } from '@/lib/status';
import { Button } from './Button';

export function Skeleton({ className, style }: { className?: string; style?: CSSProperties }) {
  return <div className={clsx('skeleton', className)} style={style} aria-hidden />;
}

export function Spinner({ className, label }: { className?: string; label?: string }) {
  return (
    <span role="status" className="inline-flex items-center gap-2 text-muted">
      <LoaderCircle className={clsx('size-4 animate-spin', className)} aria-hidden />
      <span className={label ? 'text-sm' : 'sr-only'}>{label ?? t('Loading…')}</span>
    </span>
  );
}

export function EmptyState({
  icon,
  title,
  description,
  action,
  className,
  compact,
}: {
  icon?: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
  className?: string;
  compact?: boolean;
}) {
  return (
    <div className={clsx('flex flex-col items-center justify-center text-center', compact ? 'px-6 py-10' : 'px-6 py-16', className)}>
      {icon && (
        <div className="mb-4 flex size-12 items-center justify-center rounded-xl border border-border bg-raised text-accent-text [&>svg]:size-5.5">
          {icon}
        </div>
      )}
      <h3 className="text-[15px] font-semibold text-text">{title}</h3>
      {description && <p className="mt-1.5 max-w-sm text-[13px] text-muted">{description}</p>}
      {action && <div className="mt-5 flex flex-wrap justify-center gap-2">{action}</div>}
    </div>
  );
}

export function ErrorState({ error, onRetry, title, className }: { error: unknown; onRetry?: () => void; title?: string; className?: string }) {
  return (
    <div className={clsx('flex flex-col items-center justify-center px-6 py-14 text-center', className)} role="alert">
      <div className="mb-4 flex size-12 items-center justify-center rounded-xl border border-[#5A1F24] bg-[#2A0F12] text-crashed">
        <CircleExclamationPoint className="size-5.5" aria-hidden />
      </div>
      <h3 className="text-[15px] font-semibold">{title ?? t("Couldn't load this")}</h3>
      <p className="mt-1.5 max-w-sm text-[13px] text-muted">{errorMessage(error)}</p>
      {onRetry && (
        <Button className="mt-5" size="sm" icon={<RefreshCw className="size-3.5" />} onClick={onRetry}>
          {t('Try again')}
        </Button>
      )}
    </div>
  );
}

export function StatusBadge({ status, className, size = 'md' }: { status: ServerStatus; className?: string; size?: 'sm' | 'md' }) {
  const m = statusMeta(status);
  return (
    <span
      className={clsx(
        'inline-flex shrink-0 items-center gap-1.5 rounded-full font-semibold whitespace-nowrap',
        size === 'sm' ? 'px-2 py-0.5 text-[11px]' : 'px-2.5 py-1 text-xs',
        className,
      )}
      style={{ color: m.color, background: m.bg }}
    >
      <span className="relative flex size-1.5">
        {m.pulse && <span className="absolute inline-flex size-full animate-ping rounded-full opacity-75" style={{ background: m.color }} />}
        <span className="relative inline-flex size-1.5 rounded-full" style={{ background: m.color }} />
      </span>
      {m.label}
    </span>
  );
}

export function Badge({
  children,
  tone = 'neutral',
  className,
}: {
  children: ReactNode;
  tone?: 'neutral' | 'accent' | 'green' | 'amber' | 'red' | 'blue';
  className?: string;
}) {
  const tones = {
    neutral: 'bg-raised text-muted border-border',
    accent: 'bg-accent-soft text-accent-text border-accent-line',
    green: 'bg-[#0F2A1A] text-running border-[#1F5A36]',
    amber: 'bg-[#1A1608] text-starting border-[#4A3B10]',
    red: 'bg-[#2A0F12] text-crashed border-[#5A1F24]',
    blue: 'bg-[#0e1a2d] text-sleeping border-[#1d3557]',
  };
  return (
    <span className={clsx('inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] font-semibold whitespace-nowrap', tones[tone], className)}>
      {children}
    </span>
  );
}

export function Meter({ value, color, className, label }: { value: number; color?: string; className?: string; label?: string }) {
  const v = Math.max(0, Math.min(100, value));
  const c = color ?? (v >= 90 ? '#F87171' : v >= 75 ? '#FBBF24' : '#6655E0');
  return (
    <div
      className={clsx('h-1.5 overflow-hidden rounded-full bg-line', className)}
      role="meter"
      aria-valuenow={Math.round(v)}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-label={label}
    >
      <div className="h-full rounded-full transition-[width] duration-700 ease-out" style={{ width: `${v}%`, background: c }} />
    </div>
  );
}

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd className={clsx('inline-flex h-5 min-w-5 items-center justify-center rounded border border-border bg-raised px-1 font-sans text-[11px] font-medium text-muted', className)}>
      {children}
    </kbd>
  );
}

export function Card({ children, className, as: As = 'div' }: { children: ReactNode; className?: string; as?: 'div' | 'section' | 'article' }) {
  return <As className={clsx('card', className)}>{children}</As>;
}

export function CardHeader({ title, description, action, className }: { title: ReactNode; description?: ReactNode; action?: ReactNode; className?: string }) {
  return (
    <div className={clsx('flex flex-wrap items-start justify-between gap-3 border-b border-line px-5 py-4', className)}>
      <div className="min-w-0">
        <h2 className="text-[15px] font-semibold">{title}</h2>
        {description && <p className="mt-0.5 text-[13px] text-muted">{description}</p>}
      </div>
      {action && <div className="flex flex-wrap items-center gap-2">{action}</div>}
    </div>
  );
}

export function PageHeader({ title, description, actions, back }: { title: ReactNode; description?: ReactNode; actions?: ReactNode; back?: ReactNode }) {
  return (
    <header className="flex flex-wrap items-center justify-between gap-4">
      <div className="flex min-w-0 items-center gap-3.5">
        {back}
        <div className="min-w-0">
          <h1 className="truncate text-[22px] font-bold tracking-[-0.4px] sm:text-[26px]">{title}</h1>
          {description && <div className="mt-1 text-sm text-muted">{description}</div>}
        </div>
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2.5">{actions}</div>}
    </header>
  );
}
