import { Check } from 'lucide-react';
import { t } from '@/i18n';
import { passwordChecks } from '@/lib/password';

export function PasswordChecklist({ password }: { password: string }) {
  return (
    <ul className="mt-2 space-y-1" aria-label={t('Password requirements')}>
      {passwordChecks(password).map((c) => (
        <li key={c.label} className={`flex items-center gap-2 text-xs ${c.ok ? 'text-running' : 'text-muted'}`}>
          <span className={`flex size-3.5 items-center justify-center rounded-full ${c.ok ? 'bg-running/15' : 'bg-raised'}`}>
            {c.ok && <Check className="size-2.5" strokeWidth={3} aria-hidden />}
          </span>
          {c.label}
          <span className="sr-only">{c.ok ? t('(met)') : t('(not met)')}</span>
        </li>
      ))}
    </ul>
  );
}
