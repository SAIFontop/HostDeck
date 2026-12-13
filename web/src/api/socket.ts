import { api, wsUrl } from './client';

// Close codes a server may use to reject the handshake for auth reasons.
const AUTH_CLOSE_CODES = new Set([1008, 4401, 4403]);

export type SocketState = 'connecting' | 'open' | 'closed';

type Handlers<In> = {
  onMessage: (msg: In) => void;
  onState?: (s: SocketState) => void;
};

/**
 * JSON WebSocket with exponential-backoff reconnect.
 * Auth is the session cookie (same origin), so nothing to attach.
 */
export class LiveSocket<In, Out = unknown> {
  private ws: WebSocket | null = null;
  private attempts = 0;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private stopped = false;
  private readonly path: string;
  private readonly handlers: Handlers<In>;

  constructor(path: string, handlers: Handlers<In>) {
    this.path = path;
    this.handlers = handlers;
    this.connect();
  }

  private connect() {
    if (this.stopped) return;
    this.handlers.onState?.('connecting');
    let ws: WebSocket;
    try {
      ws = new WebSocket(wsUrl(this.path));
    } catch {
      this.schedule();
      return;
    }
    this.ws = ws;
    ws.onopen = () => {
      this.attempts = 0;
      this.handlers.onState?.('open');
    };
    ws.onmessage = (ev) => {
      if (typeof ev.data !== 'string') return;
      try {
        this.handlers.onMessage(JSON.parse(ev.data) as In);
      } catch {
        /* ignore malformed frames */
      }
    };
    ws.onclose = (ev) => {
      this.ws = null;
      if (this.stopped) return;
      this.handlers.onState?.('closed');
      // A WS handshake can't return 401, so ask the REST API whether the session is still valid.
      // On 401 the client's global handler sends the user to the login page.
      if (AUTH_CLOSE_CODES.has(ev.code) || this.attempts === 2) api('/auth/me').catch(() => {});
      this.schedule();
    };
    ws.onerror = () => ws.close();
  }

  private schedule() {
    if (this.stopped) return;
    const delay = Math.min(15_000, 500 * 2 ** this.attempts++) + Math.random() * 300;
    this.timer = setTimeout(() => this.connect(), delay);
  }

  send(msg: Out): boolean {
    if (this.ws?.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify(msg));
      return true;
    }
    return false;
  }

  close() {
    this.stopped = true;
    if (this.timer) clearTimeout(this.timer);
    this.ws?.close();
    this.ws = null;
  }
}
