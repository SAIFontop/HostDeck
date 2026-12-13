import { FlaskConical } from 'lucide-react';
import { t } from '@/i18n';

export const isMock = import.meta.env.VITE_MOCK === '1';

/** Thin notice that the panel runs against the in-browser mock backend. */
export function MockBanner() {
  if (!isMock) return null;
  return (
    <div className="relative z-10 flex flex-wrap items-center justify-center gap-x-3 gap-y-1 border-b border-accent-line bg-accent-soft px-4 py-1.5 text-center text-xs text-accent-text">
      <span className="inline-flex items-center gap-1.5 font-semibold">
        <FlaskConical className="size-3.5" aria-hidden />
        {t('Demo mode')}
      </span>
      <span className="hidden text-[#c9c2fb]/80 sm:inline">{t('Mock backend in your browser. Any username and password signs in.')}</span>
      <a className="font-medium underline underline-offset-2 hover:text-white" href="?mock-reset">
        {t('Reset demo')}
      </a>
      <a className="font-medium underline underline-offset-2 hover:text-white" href="?mock-first-run">
        {t('Try first-run setup')}
      </a>
    </div>
  );
}
