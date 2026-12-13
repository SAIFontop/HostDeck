import type { Server } from '@/api/types';
import { t } from '@/i18n';
import { formatDuration } from './format';

export function serverAddress(s: Server): string | null {
  const port = s.ports.find((p) => p.name === 'game') ?? s.ports[0];
  return port ? `${location.hostname}:${port.port}` : null;
}

export function cpuShare(s: Server): number {
  if (!s.stats) return 0;
  const cap = s.limits.cpuPercent > 0 ? s.limits.cpuPercent : 100;
  return Math.min(100, (s.stats.cpu / cap) * 100);
}

export function stateLine(s: Server): string {
  switch (s.status) {
    case 'running':
      return s.stats ? t('Up {d}', { d: formatDuration(s.stats.uptimeSec) }) : t('Running');
    case 'starting':
      return t('Starting…');
    case 'stopping':
      return t('Stopping…');
    case 'sleeping':
      return t('Wakes on join');
    case 'crashed':
      return t('Crashed · see console');
    case 'installing':
      return t('Installing…');
    case 'install_failed':
      return t('Install failed · see console');
    default:
      return t('Stopped');
  }
}
