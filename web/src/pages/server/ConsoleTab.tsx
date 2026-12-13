import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { Terminal } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';
import { clsx } from 'clsx';
import { ArrowDownToLine, ChevronRight, Download, Eraser, SendHorizontal } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { serversApi } from '@/api/endpoints';
import type { Server } from '@/api/types';
import { IconButton } from '@/components/ui/Button';
import type { ServerSocketApi } from '@/features/live';
import { t } from '@/i18n';
import { colorize, stripAnsi } from '@/lib/ansi';
import { saveBlob } from '@/lib/download';
import { toast } from '@/stores/toasts';

const HISTORY_MAX = 100;
const historyKey = (id: string) => `hd.cmdhistory.${id}`;

function loadHistory(id: string): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(historyKey(id)) ?? '[]');
    return Array.isArray(v) ? v.filter((x) => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

const theme = {
  background: '#08090D',
  foreground: '#C8CCD8',
  cursor: '#A99FF7',
  cursorAccent: '#08090D',
  selectionBackground: 'rgba(102,85,224,.45)',
  black: '#1A1E27',
  red: '#F87171',
  green: '#4ADE80',
  yellow: '#FBBF24',
  blue: '#60A5FA',
  magenta: '#A99FF7',
  cyan: '#67E8F9',
  white: '#E6E8EE',
  brightBlack: '#5B6378',
  brightRed: '#FCA5A5',
  brightGreen: '#86EFAC',
  brightYellow: '#FDE68A',
  brightBlue: '#93C5FD',
  brightMagenta: '#C9C2FB',
  brightCyan: '#A5F3FC',
  brightWhite: '#FFFFFF',
};

export function ConsoleTab({ server, sock }: { server: Server; sock: ServerSocketApi }) {
  const host = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const [atBottom, setAtBottom] = useState(true);
  const [cmd, setCmd] = useState('');
  const [history, setHistory] = useState<string[]>(() => loadHistory(server.id));
  const [cursor, setCursor] = useState<number | null>(null);
  const draft = useRef('');
  const input = useRef<HTMLInputElement>(null);
  const { subscribe } = sock;

  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const term = new Terminal({
      theme,
      fontFamily: "'JetBrains Mono Variable', 'JetBrains Mono', ui-monospace, Consolas, monospace",
      fontSize: window.matchMedia('(max-width: 639px)').matches ? 11.5 : 12.5,
      lineHeight: 1.35,
      convertEol: true,
      disableStdin: true,
      cursorBlink: false,
      cursorStyle: 'bar',
      cursorInactiveStyle: 'none',
      scrollback: 5000,
      allowProposedApi: false,
      screenReaderMode: false,
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.loadAddon(new WebLinksAddon((_e, uri) => window.open(uri, '_blank', 'noopener,noreferrer')));
    term.open(el);
    termRef.current = term;
    const doFit = () => {
      try {
        fit.fit();
      } catch {
        /* element hidden */
      }
    };
    doFit();
    void document.fonts?.ready.then(doFit);
    const ro = new ResizeObserver(doFit);
    ro.observe(el);
    const scrollSub = term.onScroll(() => {
      const b = term.buffer.active;
      setAtBottom(b.viewportY >= b.baseY);
    });
    const unsub = subscribe({
      history: (lines) => {
        term.reset();
        if (lines.length === 0) term.writeln(`\x1b[90m${t('No console output yet.')}\x1b[0m`);
        for (const l of lines) term.writeln(colorize(l));
      },
      line: (l) => {
        const b = term.buffer.active;
        const stick = b.viewportY >= b.baseY;
        term.writeln(colorize(l));
        if (stick) term.scrollToBottom();
      },
    });
    return () => {
      unsub();
      scrollSub.dispose();
      ro.disconnect();
      term.dispose();
      termRef.current = null;
    };
  }, [subscribe]);

  const online = server.status === 'running' || server.status === 'starting';

  const send = async (e: React.FormEvent) => {
    e.preventDefault();
    const c = cmd.trim();
    if (!c) return;
    const next = [...history.filter((h) => h !== c), c].slice(-HISTORY_MAX);
    setHistory(next);
    localStorage.setItem(historyKey(server.id), JSON.stringify(next));
    setCmd('');
    setCursor(null);
    termRef.current?.scrollToBottom();
    if (!sock.command(c)) {
      try {
        await serversApi.command(server.id, c);
      } catch (err) {
        toast.error(t('Command not sent'), err instanceof Error ? err.message : undefined);
      }
    }
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowUp') {
      if (!history.length) return;
      e.preventDefault();
      if (cursor === null) draft.current = cmd;
      const i = cursor === null ? history.length - 1 : Math.max(0, cursor - 1);
      setCursor(i);
      setCmd(history[i]);
    } else if (e.key === 'ArrowDown') {
      if (cursor === null) return;
      e.preventDefault();
      const i = cursor + 1;
      if (i >= history.length) {
        setCursor(null);
        setCmd(draft.current);
      } else {
        setCursor(i);
        setCmd(history[i]);
      }
    } else if (e.key === 'Escape') {
      setCmd('');
      setCursor(null);
    }
  };

  const downloadLog = async () => {
    try {
      const { lines } = await serversApi.logs(server.id, 5000);
      saveBlob(new Blob([lines.map(stripAnsi).join('\n') + '\n'], { type: 'text/plain' }), `${server.name.replace(/[^\w.-]+/g, '_')}-console.log`);
    } catch (e) {
      toast.error(t('Could not download the log'), e instanceof Error ? e.message : undefined);
    }
  };

  const conn = sock.state;

  return (
    <section aria-label={t('Console')} className="flex min-w-0 flex-col overflow-hidden rounded-card border border-line bg-console">
      <div className="flex items-center justify-between gap-2 border-b border-[#1A1D26] py-1.5 pr-1.5 pl-4 text-xs text-muted">
        <span className="flex items-center gap-2">
          <span
            className={clsx('size-1.5 rounded-full', conn === 'open' ? 'bg-running' : conn === 'connecting' ? 'animate-pulse bg-starting' : 'bg-crashed')}
            aria-hidden
          />
          {conn === 'open' ? t('Live console') : conn === 'connecting' ? t('Connecting…') : t('Disconnected, retrying…')}
        </span>
        <span className="flex items-center gap-0.5">
          <IconButton size="sm" label={t('Clear screen')} onClick={() => termRef.current?.clear()}>
            <Eraser className="size-3.5" />
          </IconButton>
          <IconButton size="sm" label={t('Download log')} onClick={downloadLog}>
            <Download className="size-3.5" />
          </IconButton>
        </span>
      </div>
      <div className="relative h-[clamp(320px,calc(100dvh-420px),640px)] min-h-[320px]">
        <div ref={host} className="absolute inset-0" />
        {!atBottom && (
          <button
            type="button"
            onClick={() => {
              termRef.current?.scrollToBottom();
              setAtBottom(true);
            }}
            className="absolute right-4 bottom-3 z-10 inline-flex h-8 items-center gap-1.5 rounded-full border border-border bg-raised/95 px-3 text-xs font-medium text-text shadow-lg hover:bg-hover"
          >
            <ArrowDownToLine className="size-3.5" aria-hidden />
            {t('Jump to latest')}
          </button>
        )}
      </div>
      <form onSubmit={send} className="flex gap-2 border-t border-[#1A1D26] p-2.5">
        <label className="flex h-10 min-w-0 flex-1 items-center gap-2 rounded-control border border-border bg-surface px-3 focus-within:border-accent focus-within:ring-2 focus-within:ring-accent/30">
          <ChevronRight className="size-4 shrink-0 text-accent-text" aria-hidden />
          <span className="sr-only">{t('Console command')}</span>
          <input
            ref={input}
            value={cmd}
            onChange={(e) => {
              setCmd(e.target.value);
              setCursor(null);
            }}
            onKeyDown={onKeyDown}
            placeholder={online ? t('Type a command, ↑ for history') : t('Server is offline. Start it to run commands.')}
            className="h-full min-w-0 flex-1 bg-transparent font-mono text-[13px] text-text outline-none"
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            enterKeyHint="send"
          />
        </label>
        <button
          type="submit"
          disabled={!cmd.trim()}
          className="inline-flex h-10 items-center gap-2 rounded-control bg-accent px-4 text-sm font-semibold text-white hover:bg-accent-hover disabled:opacity-50"
        >
          <SendHorizontal className="size-4" aria-hidden />
          <span className="max-sm:sr-only">{t('Send')}</span>
        </button>
      </form>
    </section>
  );
}
