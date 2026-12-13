/**
 * In-app mock backend (VITE_MOCK=1). Patches window.fetch for /api/* and window.WebSocket for
 * /api/ws and /api/servers/{id}/ws, so the app code talks to it exactly as it would to the
 * real Go backend. Loaded with a dynamic import, so production builds never include it.
 */
import type { FeedWsIn, ServerWsIn, ServerWsOut } from '@/api/types';
import { db, resetDb } from './db';
import { handle, HttpError, type Req } from './handlers';
import { command, consoleHistory, power, startSim, subscribeFeed, subscribeServer } from './sim';

const latency = () => new Promise((r) => setTimeout(r, 120 + Math.random() * 260));

function installFetch() {
  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, location.href);
    if (url.origin !== location.origin || !url.pathname.startsWith('/api/')) return real(input, init);

    const method = (init?.method ?? (input instanceof Request ? input.method : 'GET')).toUpperCase();
    const headers = new Headers(init?.headers ?? (input instanceof Request ? input.headers : undefined));
    const body = init?.body;
    let textBody = '';
    if (typeof body === 'string') textBody = body;
    const req: Req = {
      method,
      path: url.pathname.slice(4),
      query: url.searchParams,
      headers,
      json: () => (textBody ? JSON.parse(textBody) : undefined),
      text: () => textBody,
      form: () => (body instanceof FormData ? body : null),
    };
    await latency();
    try {
      const res = await handle(req);
      if (res.blob) return new Response(res.blob, { status: res.status, headers: { 'Content-Type': res.contentType ?? 'application/octet-stream' } });
      if (res.text !== undefined) return new Response(res.text, { status: res.status, headers: { 'Content-Type': res.contentType ?? 'text/plain' } });
      if (res.status === 204 || res.status === 202 || res.body === undefined) return new Response(null, { status: res.status });
      return new Response(JSON.stringify(res.body), { status: res.status, headers: { 'Content-Type': 'application/json' } });
    } catch (e) {
      if (e instanceof HttpError) {
        return new Response(JSON.stringify({ error: { code: e.code, message: e.message } }), {
          status: e.status,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      console.error('[mock]', e);
      return new Response(JSON.stringify({ error: { code: 'internal', message: String(e) } }), { status: 500 });
    }
  };
}

type Listener = (ev: Event) => void;

class MockWebSocket extends EventTarget {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  readonly CONNECTING = 0;
  readonly OPEN = 1;
  readonly CLOSING = 2;
  readonly CLOSED = 3;

  readyState = 0;
  readonly url: string;
  protocol = '';
  extensions = '';
  binaryType: BinaryType = 'blob';
  bufferedAmount = 0;
  onopen: Listener | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  onerror: Listener | null = null;
  private unsub: (() => void) | null = null;
  private serverId: string | null = null;

  constructor(url: string | URL) {
    super();
    this.url = String(url);
    const path = new URL(this.url).pathname;
    setTimeout(() => this.open(path), 80);
  }

  private open(path: string) {
    if (this.readyState !== 0) return;
    if (!db.sessionId) {
      this.finish(1008, 'unauthorized');
      return;
    }
    this.readyState = 1;
    const ev = new Event('open');
    this.onopen?.(ev);
    this.dispatchEvent(ev);
    if (path === '/api/ws') {
      this.unsub = subscribeFeed((m: FeedWsIn) => this.deliver(m));
      return;
    }
    const m = path.match(/^\/api\/servers\/([^/]+)\/ws$/);
    const server = m && db.servers.find((s) => s.id === decodeURIComponent(m[1]));
    if (!server) {
      this.finish(1008, 'not_found');
      return;
    }
    this.serverId = server.id;
    this.deliver({ type: 'history', lines: consoleHistory(server.id) } satisfies ServerWsIn);
    this.deliver({ type: 'status', status: server.status } satisfies ServerWsIn);
    if (server.stats) this.deliver({ type: 'stats', stats: server.stats } satisfies ServerWsIn);
    this.unsub = subscribeServer(server.id, (msg) => this.deliver(msg));
  }

  private deliver(msg: unknown) {
    if (this.readyState !== 1) return;
    const ev = new MessageEvent('message', { data: JSON.stringify(msg) });
    this.onmessage?.(ev);
    this.dispatchEvent(ev);
  }

  send(data: string) {
    if (this.readyState !== 1 || !this.serverId) return;
    try {
      const msg = JSON.parse(data) as ServerWsOut;
      if (msg.type === 'command') command(this.serverId, msg.command);
      if (msg.type === 'power') power(this.serverId, msg.action);
    } catch {
      /* ignore */
    }
  }

  close() {
    this.finish(1000, '');
  }

  private finish(code: number, reason: string) {
    if (this.readyState === 3) return;
    this.readyState = 3;
    this.unsub?.();
    this.unsub = null;
    const ev = new CloseEvent('close', { code, reason, wasClean: code === 1000 });
    this.onclose?.(ev);
    this.dispatchEvent(ev);
  }
}

function installWebSocket() {
  const Real = window.WebSocket;
  const Patched = function (this: unknown, url: string | URL, protocols?: string | string[]) {
    const u = new URL(String(url), location.href);
    if (u.host === location.host && u.pathname.startsWith('/api/')) return new MockWebSocket(u);
    return new Real(url, protocols);
  } as unknown as typeof WebSocket;
  Object.assign(Patched, { CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3 });
  window.WebSocket = Patched;
}

export function installMock() {
  const params = new URLSearchParams(location.search);
  if (params.has('mock-reset') || params.has('mock-first-run')) {
    resetDb({ firstRun: params.has('mock-first-run') });
    params.delete('mock-reset');
    params.delete('mock-first-run');
    const qs = params.toString();
    location.replace(location.pathname + (qs ? '?' + qs : ''));
    return false;
  }
  installFetch();
  installWebSocket();
  startSim();
  console.info('%cHostDeck mock mode%c — data lives in localStorage (hd.mock.db). Add ?mock-reset or ?mock-first-run to the URL to start over.', 'color:#A99FF7;font-weight:600', 'color:inherit');
  return true;
}
