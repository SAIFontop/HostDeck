import { clsx } from 'clsx';
import { ArrowRight, CircleCheck, CircleExclamationPoint, LoaderCircle, Play } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router';
import { serversApi } from '@/api/endpoints';
import type { Server } from '@/api/types';
import { ServerIcon } from '@/components/ServerIcon';
import { Button } from '@/components/ui/Button';
import { useServerSocket } from '@/features/live';
import { t } from '@/i18n';
import { stripAnsi } from '@/lib/ansi';
import { toast } from '@/stores/toasts';

export function InstallProgress({ server }: { server: Server }) {
  const sock = useServerSocket(server.id);
  const navigate = useNavigate();
  const [sawInstalling, setSawInstalling] = useState(server.status === 'installing');
  const logRef = useRef<HTMLDivElement>(null);
  const [starting, setStarting] = useState(false);

  const status = sock.status ?? server.status;
  if (status === 'installing' && !sawInstalling) setSawInstalling(true);

  const progress = sock.install.progress ?? 0;
  const failed = status === 'install_failed';
  const done = !failed && sawInstalling && status !== 'installing';
  const pct = done ? 100 : Math.round(progress * 100);

  useEffect(() => {
    const el = logRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [sock.install.lines.length]);

  const start = async () => {
    setStarting(true);
    try {
      await serversApi.power(server.id, 'start');
      navigate(`/servers/${server.id}/console`);
    } catch (e) {
      toast.error(t('Could not start'), e instanceof Error ? e.message : undefined);
      setStarting(false);
    }
  };

  return (
    <div className="card animate-slide-up overflow-hidden">
      <div className="flex flex-wrap items-center gap-4 border-b border-line p-5 sm:p-6">
        <ServerIcon server={server} size={48} />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2 text-[15px] font-semibold">
            {failed ? (
              <CircleExclamationPoint className="size-4.5 text-crashed" aria-hidden />
            ) : done ? (
              <CircleCheck className="size-4.5 text-running" aria-hidden />
            ) : (
              <LoaderCircle className="size-4.5 animate-spin text-accent-text" aria-hidden />
            )}
            <span role="status">{failed ? t('Install failed') : done ? t('{name} is ready', { name: server.name }) : t('Installing {game}…', { game: server.game })}</span>
          </div>
          <p className="mt-1 text-[13px] text-muted">
            {failed
              ? t('Check the log below, fix the cause, then reinstall from the server’s Settings tab.')
              : done
                ? t('Everything is downloaded and configured. Start it whenever you like.')
                : t('Downloading and configuring. You can leave this page; installation continues in the background.')}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {done && (
            <Button variant="primary" icon={<Play className="size-4" fill="currentColor" />} onClick={start} loading={starting}>
              {t('Start server')}
            </Button>
          )}
          <Button iconRight={<ArrowRight className="size-4" />} onClick={() => navigate(`/servers/${server.id}`)}>
            {t('Open server')}
          </Button>
        </div>
      </div>
      <div className="px-5 pt-5 sm:px-6">
        <div className="mb-2 flex justify-between text-[13px]">
          <span className="text-muted">{t('Progress')}</span>
          <span className="font-semibold tabular-nums">{pct}%</span>
        </div>
        <div className="h-2 overflow-hidden rounded-full bg-line" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={t('Install progress')}>
          <div
            className={clsx('h-full rounded-full transition-[width] duration-500 ease-out', failed ? 'bg-crashed' : done ? 'bg-running' : 'bg-accent')}
            style={{ width: `${Math.max(pct, 2)}%` }}
          />
        </div>
      </div>
      <div className="p-5 sm:p-6">
        <div ref={logRef} className="h-[320px] overflow-y-auto rounded-xl border border-line bg-console p-4 font-mono text-[12.5px] leading-relaxed" aria-label={t('Install log')} role="log">
          {sock.install.lines.length === 0 ? (
            <span className="text-faint">{t('Waiting for the installer…')}</span>
          ) : (
            sock.install.lines.map((l, i) => {
              const plain = stripAnsi(l);
              return (
                <div key={i} className={clsx('break-words whitespace-pre-wrap', /complete|ready/i.test(plain) ? 'text-running' : /error|fail/i.test(plain) ? 'text-crashed' : 'text-[#c8ccd8]')}>
                  {plain}
                </div>
              );
            })
          )}
        </div>
      </div>
    </div>
  );
}
