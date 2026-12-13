import { useEffect, useMemo, useRef, useState } from 'react';
import { qk, queryClient, setServerStats, setServerStatus } from '@/api/queries';
import { LiveSocket, type SocketState } from '@/api/socket';
import type { FeedWsIn, PowerAction, Server, ServerStatus, ServerWsIn, ServerWsOut, Stats } from '@/api/types';
import { useLive } from '@/stores/live';

/** Dashboard feed (`/api/ws`): keeps server list + system info live. Mounted once in the shell. */
export function useDashboardFeed() {
  useEffect(() => {
    const live = useLive.getState();
    const sock = new LiveSocket<FeedWsIn>('/ws', {
      onState: (s) => live.setConnected(s === 'open'),
      onMessage: (m) => {
        switch (m.type) {
          case 'server.status': {
            const known = queryClient.getQueryData<Server[]>(qk.servers)?.some((s) => s.id === m.id);
            if (known) setServerStatus(m.id, m.status);
            else void queryClient.invalidateQueries({ queryKey: qk.servers, exact: true });
            break;
          }
          case 'server.stats':
            setServerStats(m.id, m.stats);
            useLive.getState().pushServerStats(m.id, m.stats);
            break;
          case 'system':
            useLive.getState().pushSystem(m.system);
            queryClient.setQueryData(qk.system, m.system);
            break;
        }
      },
    });
    return () => sock.close();
  }, []);
}

export type ConsoleSink = {
  history: (lines: string[]) => void;
  line: (line: string) => void;
};

export type ServerSocketApi = {
  state: SocketState;
  status: ServerStatus | null;
  stats: Stats | null;
  install: { lines: string[]; progress: number | null };
  send: (msg: ServerWsOut) => boolean;
  command: (cmd: string) => boolean;
  power: (action: PowerAction) => boolean;
  /** Console output subscription (xterm writes directly, no React re-render per line). */
  subscribe: (sink: ConsoleSink) => () => void;
};

/** Per-server socket (`/api/servers/{id}/ws`): console, status, stats, install progress. */
export function useServerSocket(id: string): ServerSocketApi {
  const [state, setState] = useState<SocketState>('connecting');
  const [status, setStatus] = useState<ServerStatus | null>(null);
  const [stats, setStats] = useState<Stats | null>(null);
  const [install, setInstall] = useState<{ lines: string[]; progress: number | null }>({ lines: [], progress: null });
  const sockRef = useRef<LiveSocket<ServerWsIn, ServerWsOut> | null>(null);
  const sinks = useRef(new Set<ConsoleSink>());
  const buffer = useRef<string[]>([]);

  useEffect(() => {
    buffer.current = [];
    const sock = new LiveSocket<ServerWsIn, ServerWsOut>(`/servers/${encodeURIComponent(id)}/ws`, {
      onState: setState,
      onMessage: (m) => {
        switch (m.type) {
          case 'history':
            buffer.current = m.lines.slice(-1000);
            sinks.current.forEach((s) => s.history(m.lines));
            break;
          case 'console':
            buffer.current.push(m.line);
            if (buffer.current.length > 2000) buffer.current.splice(0, 1000);
            sinks.current.forEach((s) => s.line(m.line));
            break;
          case 'status':
            setStatus(m.status);
            setServerStatus(id, m.status);
            if (m.status === 'installing') setInstall({ lines: [], progress: 0 });
            break;
          case 'stats':
            setStats(m.stats);
            setServerStats(id, m.stats);
            useLive.getState().pushServerStats(id, m.stats);
            break;
          case 'install':
            setInstall((prev) => ({
              lines: [...prev.lines, m.line].slice(-500),
              progress: m.progress ?? prev.progress,
            }));
            buffer.current.push(m.line);
            sinks.current.forEach((s) => s.line(m.line));
            break;
        }
      },
    });
    sockRef.current = sock;
    return () => {
      sock.close();
      sockRef.current = null;
    };
  }, [id]);

  const actions = useMemo<Pick<ServerSocketApi, 'send' | 'command' | 'power' | 'subscribe'>>(() => {
    const send = (msg: ServerWsOut) => sockRef.current?.send(msg) ?? false;
    return {
      send,
      command: (command) => send({ type: 'command', command }),
      power: (action) => send({ type: 'power', action }),
      subscribe: (sink) => {
        sinks.current.add(sink);
        if (buffer.current.length) sink.history(buffer.current.slice());
        return () => {
          sinks.current.delete(sink);
        };
      },
    };
  }, []);

  return { state, status, stats, install, ...actions };
}
