import { getLocale, t } from '@/i18n';

export function formatBytes(bytes: number, digits = 1): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)));
  const v = bytes / 1024 ** i;
  return `${v.toFixed(i === 0 || v >= 100 ? 0 : digits)} ${units[i]}`;
}

export const formatMB = (mb: number, digits = 1) => formatBytes(mb * 1024 * 1024, digits);

/** "4 GB" for slider values: whole GB when possible. */
export function formatMemory(mb: number): string {
  if (mb >= 1024) {
    const gb = mb / 1024;
    return `${Number.isInteger(gb) ? gb : gb.toFixed(1)} GB`;
  }
  return `${mb} MB`;
}

export function formatDuration(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return '—';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m`;
  return `${Math.floor(sec)}s`;
}

const rtfCache = new Map<string, Intl.RelativeTimeFormat>();
function rtf() {
  const l = getLocale();
  let f = rtfCache.get(l);
  if (!f) {
    f = new Intl.RelativeTimeFormat(l, { numeric: 'auto' });
    rtfCache.set(l, f);
  }
  return f;
}

export function timeAgo(iso: string | null | undefined, now = Date.now()): string {
  if (!iso) return t('never');
  const ms = new Date(iso).getTime();
  if (Number.isNaN(ms)) return '—';
  const diff = (ms - now) / 1000;
  const abs = Math.abs(diff);
  if (abs < 45) return diff <= 0 ? t('just now') : t('in a few seconds');
  const steps: [number, Intl.RelativeTimeFormatUnit][] = [
    [60, 'minute'],
    [3600, 'hour'],
    [86400, 'day'],
    [604800, 'week'],
    [2629800, 'month'],
    [31557600, 'year'],
  ];
  let unit: Intl.RelativeTimeFormatUnit = 'second';
  let div = 1;
  for (const [s, u] of steps) {
    if (abs >= s) {
      unit = u;
      div = s;
    }
  }
  return rtf().format(Math.round(diff / div), unit);
}

export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  const sameYear = d.getFullYear() === new Date().getFullYear();
  return d.toLocaleString(getLocale(), {
    month: 'short',
    day: 'numeric',
    year: sameYear ? undefined : 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function formatDate(iso: string | null | undefined): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleDateString(getLocale(), { year: 'numeric', month: 'short', day: 'numeric' });
}

export const pct = (n: number) => `${Math.round(n)}%`;

export function clamp(n: number, min: number, max: number) {
  return Math.min(max, Math.max(min, n));
}
