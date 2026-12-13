import { t } from '@/i18n';

export function passwordChecks(pw: string) {
  return [
    { ok: pw.length >= 8, label: t('At least 8 characters') },
    { ok: /[A-Za-z]/.test(pw) && /\d/.test(pw), label: t('Letters and numbers') },
    { ok: pw.length >= 12, label: t('12+ characters (recommended)'), optional: true },
  ];
}
