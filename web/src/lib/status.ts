import type { ServerStatus } from '@/api/types';
import { t } from '@/i18n';

export type StatusMeta = { label: string; color: string; bg: string; ring: string; pulse: boolean };

export function statusMeta(status: ServerStatus): StatusMeta {
  switch (status) {
    case 'running':
      return { label: t('Running'), color: '#4ADE80', bg: 'rgba(34,197,94,.12)', ring: 'rgba(74,222,128,.25)', pulse: false };
    case 'starting':
      return { label: t('Starting'), color: '#FBBF24', bg: 'rgba(245,158,11,.12)', ring: 'rgba(251,191,36,.25)', pulse: true };
    case 'stopping':
      return { label: t('Stopping'), color: '#FBBF24', bg: 'rgba(245,158,11,.12)', ring: 'rgba(251,191,36,.25)', pulse: true };
    case 'sleeping':
      return { label: t('Sleeping'), color: '#60A5FA', bg: 'rgba(59,130,246,.12)', ring: 'rgba(96,165,250,.25)', pulse: false };
    case 'crashed':
      return { label: t('Crashed'), color: '#F87171', bg: 'rgba(239,68,68,.12)', ring: 'rgba(248,113,113,.25)', pulse: false };
    case 'install_failed':
      return { label: t('Install failed'), color: '#F87171', bg: 'rgba(239,68,68,.12)', ring: 'rgba(248,113,113,.25)', pulse: false };
    case 'installing':
      return { label: t('Installing'), color: '#A99FF7', bg: 'rgba(102,85,224,.18)', ring: 'rgba(169,159,247,.3)', pulse: true };
    case 'stopped':
    default:
      return { label: t('Stopped'), color: '#9AA2B5', bg: 'rgba(138,146,166,.12)', ring: 'rgba(138,146,166,.25)', pulse: false };
  }
}

export const isOnline = (s: ServerStatus) => s === 'running' || s === 'starting' || s === 'stopping';
export const isBusy = (s: ServerStatus) => s === 'starting' || s === 'stopping' || s === 'installing';
export const canStart = (s: ServerStatus) => s === 'stopped' || s === 'crashed' || s === 'sleeping';
export const canStop = (s: ServerStatus) => s === 'running' || s === 'starting';
