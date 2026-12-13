import type { ErrorCode } from './types';

export class ApiError extends Error {
  readonly status: number;
  readonly code: ErrorCode | string;

  constructor(status: number, code: ErrorCode | string, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

export const isApiError = (e: unknown, code?: string): e is ApiError =>
  e instanceof ApiError && (code === undefined || e.code === code);

/** Human-readable message for any thrown value. */
export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  if (e instanceof TypeError) return 'Cannot reach HostDeck. Check that the service is running.';
  if (e instanceof Error) return e.message;
  return 'Something went wrong.';
}

type Listener = (e: ApiError) => void;
const unauthorizedListeners = new Set<Listener>();
/** Called whenever a request (other than auth probes) comes back 401 `unauthorized`. */
export function onUnauthorized(fn: Listener): () => void {
  unauthorizedListeners.add(fn);
  return () => unauthorizedListeners.delete(fn);
}

export type RequestOptions = {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  body?: unknown;
  /** Raw body (string / Blob / FormData) sent as-is. */
  raw?: BodyInit;
  query?: Record<string, string | number | undefined>;
  /** Parse the response as text instead of JSON. */
  text?: boolean;
  signal?: AbortSignal;
  /** Do not broadcast 401s (used by the auth probe and login). */
  silent401?: boolean;
};

export function apiUrl(path: string, query?: RequestOptions['query']): string {
  let url = '/api' + path;
  if (query) {
    const qs = new URLSearchParams();
    for (const [k, v] of Object.entries(query)) if (v !== undefined) qs.set(k, String(v));
    const s = qs.toString();
    if (s) url += '?' + s;
  }
  return url;
}

export async function api<T = void>(path: string, opts: RequestOptions = {}): Promise<T> {
  const method = opts.method ?? 'GET';
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (method !== 'GET') headers['X-HostDeck'] = '1';
  let body: BodyInit | undefined;
  if (opts.raw !== undefined) {
    body = opts.raw;
    if (typeof opts.raw === 'string') headers['Content-Type'] = 'text/plain; charset=utf-8';
  } else if (opts.body !== undefined) {
    body = JSON.stringify(opts.body);
    headers['Content-Type'] = 'application/json';
  }

  const res = await fetch(apiUrl(path, opts.query), {
    method,
    headers,
    body,
    credentials: 'same-origin',
    signal: opts.signal,
  });

  if (!res.ok) {
    let code = 'internal';
    let message = res.statusText || `Request failed (${res.status})`;
    try {
      const data = (await res.json()) as { error?: { code?: string; message?: string } };
      if (data?.error) {
        code = data.error.code ?? code;
        message = data.error.message ?? message;
      }
    } catch {
      if (res.status === 401) code = 'unauthorized';
      else if (res.status === 403) code = 'forbidden';
      else if (res.status === 404) code = 'not_found';
    }
    const err = new ApiError(res.status, code, message);
    if (res.status === 401 && code === 'unauthorized' && !opts.silent401) {
      unauthorizedListeners.forEach((fn) => fn(err));
    }
    throw err;
  }

  if (res.status === 204 || res.status === 202) {
    // 202 may or may not carry a body; we never need it.
    return undefined as T;
  }
  if (opts.text) return (await res.text()) as T;
  const ct = res.headers.get('content-type') ?? '';
  if (!ct.includes('json')) return (await res.text()) as T;
  return (await res.json()) as T;
}

export function wsUrl(path: string): string {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${location.host}/api${path}`;
}
