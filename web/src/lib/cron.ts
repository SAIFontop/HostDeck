import { t } from '@/i18n';

export type CronPreset = { id: string; label: string; cron: string };

export const cronPresets = (): CronPreset[] => [
  { id: 'every15', label: t('Every 15 minutes'), cron: '*/15 * * * *' },
  { id: 'hourly', label: t('Every hour'), cron: '0 * * * *' },
  { id: 'every6h', label: t('Every 6 hours'), cron: '0 */6 * * *' },
  { id: 'daily4', label: t('Daily at 04:00'), cron: '0 4 * * *' },
  { id: 'nightly', label: t('Daily at midnight'), cron: '0 0 * * *' },
  { id: 'weekly', label: t('Weekly, Monday 04:00'), cron: '0 4 * * 1' },
  { id: 'monthly', label: t('Monthly, 1st at 04:00'), cron: '0 4 1 * *' },
];

const RANGES: [number, number][] = [
  [0, 59],
  [0, 23],
  [1, 31],
  [1, 12],
  [0, 7],
];

function validField(f: string, [min, max]: [number, number]): boolean {
  return f.split(',').every((part) => {
    const [range, step] = part.split('/');
    if (step !== undefined && !/^\d+$/.test(step)) return false;
    if (range === '*') return true;
    const [a, b] = range.split('-');
    const inRange = (x: string) => /^\d+$/.test(x) && +x >= min && +x <= max;
    return b === undefined ? inRange(a) : inRange(a) && inRange(b) && +a <= +b;
  });
}

export function validateCron(expr: string): boolean {
  const parts = expr.trim().split(/\s+/);
  if (parts.length !== 5) return false;
  return parts.every((p, i) => validField(p, RANGES[i]));
}

const DAYS = () => [t('Sunday'), t('Monday'), t('Tuesday'), t('Wednesday'), t('Thursday'), t('Friday'), t('Saturday'), t('Sunday')];
const pad = (n: string) => n.padStart(2, '0');

/** Plain-English description for common shapes; falls back to the raw expression. */
export function describeCron(expr: string): string {
  if (!validateCron(expr)) return t('Invalid schedule');
  const [min, hour, dom, mon, dow] = expr.trim().split(/\s+/);
  const isNum = (s: string) => /^\d+$/.test(s);
  const step = (s: string) => s.match(/^\*\/(\d+)$/)?.[1];

  if (expr.trim() === '* * * * *') return t('Every minute');
  if (step(min) && hour === '*' && dom === '*' && mon === '*' && dow === '*')
    return t('Every {n} minutes', { n: step(min)! });
  if (isNum(min) && hour === '*' && dom === '*' && mon === '*' && dow === '*')
    return min === '0' ? t('Every hour, on the hour') : t('Every hour at :{m}', { m: pad(min) });
  if (isNum(min) && step(hour) && dom === '*' && mon === '*' && dow === '*')
    return t('Every {n} hours at :{m}', { n: step(hour)!, m: pad(min) });
  if (isNum(min) && isNum(hour)) {
    const time = `${pad(hour)}:${pad(min)}`;
    if (dom === '*' && mon === '*' && dow === '*') return t('Every day at {time}', { time });
    if (dom === '*' && mon === '*' && isNum(dow)) return t('Every {day} at {time}', { day: DAYS()[+dow], time });
    if (dom === '*' && mon === '*' && dow === '1-5') return t('Weekdays at {time}', { time });
    if (dom === '*' && mon === '*' && (dow === '0,6' || dow === '6,0')) return t('Weekends at {time}', { time });
    if (isNum(dom) && mon === '*' && dow === '*') return t('Day {d} of every month at {time}', { d: dom, time });
  }
  return t('Custom: {expr}', { expr });
}
