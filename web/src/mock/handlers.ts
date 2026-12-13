import type { Limits, Role, Schedule, Server, StoredKey, User } from '@/api/types';
import { audit, blueprints, db, save, uid, type MockFile } from './db';
import { command, install, power, setStatus, systemInfo } from './sim';

export class HttpError extends Error {
  status: number;
  code: string;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

export type Req = {
  method: string;
  path: string;
  query: URLSearchParams;
  headers: Headers;
  json: () => unknown;
  text: () => string;
  form: () => FormData | null;
};
export type Res = { status: number; body?: unknown; text?: string; blob?: Blob; contentType?: string };

type Handler = (req: Req, params: Record<string, string>) => Res | Promise<Res>;
const routes: { method: string; re: RegExp; keys: string[]; handler: Handler }[] = [];

function route(method: string, pattern: string, handler: Handler) {
  const keys: string[] = [];
  const re = new RegExp(
    '^' + pattern.replace(/\{(\w+)\}/g, (_, k: string) => (keys.push(k), '([^/]+)')) + '$',
  );
  routes.push({ method, re, keys, handler });
}

const ok = (body?: unknown, status = 200): Res => ({ status, body });
const noContent = (): Res => ({ status: 204 });
const accepted = (): Res => ({ status: 202 });
const fail = (status: number, code: string, message: string): never => {
  throw new HttpError(status, code, message);
};

const publicUser = (u: User & { password?: string }): User => ({
  id: u.id,
  username: u.username,
  role: u.role,
  totpEnabled: u.totpEnabled,
  createdAt: u.createdAt,
});

function me() {
  if (!db.sessionId || !db.currentUserId) fail(401, 'unauthorized', 'Not signed in.');
  const u = db.users.find((x) => x.id === db.currentUserId);
  if (!u) fail(401, 'unauthorized', 'Not signed in.');
  return u!;
}
function requireAdmin() {
  const u = me();
  if (u.role === 'user') fail(403, 'forbidden', 'Only owners and admins can do that.');
  return u;
}
function server(id: string): Server {
  const s = db.servers.find((x) => x.id === id);
  if (!s) fail(404, 'not_found', 'Server not found.');
  return s!;
}

function signIn(userId: string) {
  db.currentUserId = userId;
  db.sessionId = 'sess-current';
  const cur = db.sessions.find((s) => s.current);
  const now = new Date().toISOString();
  if (cur) Object.assign(cur, { createdAt: now, lastSeenAt: now, userAgent: navigator.userAgent });
  else db.sessions.unshift({ id: 'sess-current', current: true, userAgent: navigator.userAgent, ip: '127.0.0.1', createdAt: now, lastSeenAt: now });
  save();
}

// ---------------- setup & auth ----------------
route('GET', '/setup/status', () => ok({ needsSetup: db.needsSetup }));
route('POST', '/setup', (req) => {
  if (!db.needsSetup) fail(409, 'conflict', 'HostDeck is already set up.');
  const { username, password } = req.json() as { username: string; password: string };
  if (!username || username.length < 3) fail(422, 'validation', 'Username must be at least 3 characters.');
  if (!password || password.length < 8) fail(422, 'validation', 'Password must be at least 8 characters.');
  const user = { id: uid('u-'), username, role: 'owner' as Role, totpEnabled: false, createdAt: new Date().toISOString(), password };
  db.users = [user];
  db.needsSetup = false;
  signIn(user.id);
  audit('setup.complete', username);
  return ok({ user: publicUser(user) });
});

route('POST', '/auth/login', (req) => {
  if (db.needsSetup) fail(409, 'setup_required', 'Create the owner account first.');
  const { username, password, totp } = req.json() as { username: string; password: string; totp?: string };
  const u = db.users.find((x) => x.username.toLowerCase() === String(username).toLowerCase());
  // Demo: any password works except "wrong"; stored passwords are honoured when set.
  if (!u || password === 'wrong' || (u.password && u.password !== password)) {
    fail(401, 'unauthorized', 'Wrong username or password.');
  }
  if (u!.totpEnabled) {
    if (!totp) fail(401, 'totp_required', 'Enter the 6-digit code from your authenticator app.');
    if (!/^\d{6}$/.test(totp!) && !/^[a-z0-9]{4}-[a-z0-9]{4}$/i.test(totp!)) fail(401, 'unauthorized', 'That code is not valid.');
    if (totp === '000000') fail(401, 'unauthorized', 'That code is not valid.');
  }
  signIn(u!.id);
  audit('auth.login', u!.username);
  return ok({ user: publicUser(u!) });
});
route('POST', '/auth/logout', () => {
  db.sessionId = null;
  db.currentUserId = null;
  save();
  return noContent();
});
route('GET', '/auth/me', () => ok({ user: publicUser(me()) }));
route('GET', '/auth/sessions', () => {
  me();
  const cur = db.sessions.find((s) => s.current);
  if (cur) cur.lastSeenAt = new Date().toISOString();
  return ok(db.sessions);
});
route('DELETE', '/auth/sessions/{sid}', (_r, p) => {
  me();
  const s = db.sessions.find((x) => x.id === p.sid);
  if (!s) fail(404, 'not_found', 'Session not found.');
  if (s!.current) {
    db.sessionId = null;
    db.currentUserId = null;
  }
  db.sessions = db.sessions.filter((x) => x.id !== p.sid);
  audit('session.revoke', p.sid);
  return noContent();
});
route('DELETE', '/auth/sessions', () => {
  me();
  db.sessions = db.sessions.filter((x) => x.current);
  audit('session.revoke_others', me().username);
  return noContent();
});
route('POST', '/auth/password', (req) => {
  const u = me();
  const { current, next } = req.json() as { current: string; next: string };
  if (current === 'wrong' || (u.password && u.password !== current)) fail(422, 'validation', 'Current password is wrong.');
  if (!next || next.length < 8) fail(422, 'validation', 'New password must be at least 8 characters.');
  u.password = next;
  db.sessions = db.sessions.filter((x) => x.current);
  audit('auth.password.change', u.username);
  return noContent();
});
route('POST', '/auth/totp/setup', () => {
  const u = me();
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  const secret = Array.from({ length: 32 }, () => alphabet[Math.floor(Math.random() * 32)]).join('');
  db.pendingTotpSecret = secret;
  return ok({ secret, otpauthUrl: `otpauth://totp/HostDeck:${encodeURIComponent(u.username)}?secret=${secret}&issuer=HostDeck&algorithm=SHA1&digits=6&period=30` });
});
route('POST', '/auth/totp/enable', (req) => {
  const u = me();
  const { code } = req.json() as { code: string };
  if (!db.pendingTotpSecret) fail(409, 'conflict', 'Start 2FA setup first.');
  if (!/^\d{6}$/.test(code) || code === '000000') fail(422, 'validation', 'That code did not match. Check the time on your phone and try again.');
  u.totpEnabled = true;
  db.pendingTotpSecret = null;
  audit('auth.totp.enable', u.username);
  const rc = () => Math.random().toString(36).slice(2, 6) + '-' + Math.random().toString(36).slice(2, 6);
  return ok({ recoveryCodes: Array.from({ length: 10 }, rc) });
});
route('POST', '/auth/totp/disable', (req) => {
  const u = me();
  const { code } = req.json() as { code: string };
  if (!/^\d{6}$/.test(code) || code === '000000') fail(422, 'validation', 'That code is not valid.');
  u.totpEnabled = false;
  audit('auth.totp.disable', u.username);
  return noContent();
});

// ---------------- users ----------------
route('GET', '/users', () => {
  requireAdmin();
  return ok(db.users.map(publicUser));
});
route('POST', '/users', (req) => {
  const actor = requireAdmin();
  const { username, password, role } = req.json() as { username: string; password: string; role: Role };
  if (!/^[a-zA-Z0-9_.-]{3,32}$/.test(username ?? '')) fail(422, 'validation', 'Username must be 3–32 letters, numbers, dots, dashes or underscores.');
  if (!password || password.length < 8) fail(422, 'validation', 'Password must be at least 8 characters.');
  if (role === 'owner') fail(422, 'validation', 'There can only be one owner.');
  if (actor.role === 'admin' && role === 'admin') fail(403, 'forbidden', 'Only the owner can create admins.');
  if (db.users.some((u) => u.username.toLowerCase() === username.toLowerCase())) fail(409, 'conflict', 'That username is taken.');
  const u = { id: uid('u-'), username, password, role, totpEnabled: false, createdAt: new Date().toISOString() };
  db.users.push(u);
  audit('user.create', username);
  return ok(publicUser(u), 201);
});
route('PATCH', '/users/{uid}', (req, p) => {
  requireAdmin();
  const u = db.users.find((x) => x.id === p.uid);
  if (!u) fail(404, 'not_found', 'User not found.');
  const patch = req.json() as { role?: Role; password?: string };
  if (patch.role) {
    if (u!.role === 'owner') fail(422, 'validation', "The owner's role can't be changed.");
    if (patch.role === 'owner') fail(422, 'validation', 'There can only be one owner.');
    u!.role = patch.role;
  }
  if (patch.password) {
    if (patch.password.length < 8) fail(422, 'validation', 'Password must be at least 8 characters.');
    u!.password = patch.password;
  }
  audit('user.update', u!.username);
  return ok(publicUser(u!));
});
route('DELETE', '/users/{uid}', (_r, p) => {
  const actor = requireAdmin();
  const u = db.users.find((x) => x.id === p.uid);
  if (!u) fail(404, 'not_found', 'User not found.');
  if (u!.role === 'owner') fail(422, 'validation', "The owner can't be deleted.");
  if (u!.id === actor.id) fail(422, 'validation', "You can't delete yourself.");
  db.users = db.users.filter((x) => x.id !== p.uid);
  audit('user.delete', u!.username);
  return noContent();
});

// ---------------- system ----------------
route('GET', '/system', () => (me(), ok(systemInfo())));
route('GET', '/blueprints', () => (me(), ok(blueprints)));

const keyCatalog = (): { id: string; label: string; url: string }[] => {
  const map = new Map<string, { id: string; label: string; url: string }>();
  for (const b of blueprints) for (const k of b.keys) if (!map.has(k.id)) map.set(k.id, { id: k.id, label: k.label, url: k.url });
  if (!map.has('curseforge')) map.set('curseforge', { id: 'curseforge', label: 'CurseForge API key', url: 'https://console.curseforge.com/' });
  map.set('steam_web', { id: 'steam_web', label: 'Steam Web API key', url: 'https://steamcommunity.com/dev/apikey' });
  return [...map.values()];
};
const mask = (v: string) => {
  const m = v.match(/^([a-z]+_)/i);
  const prefix = m ? m[1] : '';
  return `${prefix}••••${v.slice(-4)}`;
};
const storedKey = (k: { id: string; label: string; url: string }): StoredKey => ({
  ...k,
  set: !!db.keys[k.id],
  masked: db.keys[k.id] ? mask(db.keys[k.id]) : '',
});
const keyPattern = (id: string) => {
  for (const b of blueprints) for (const k of b.keys) if (k.id === id && k.pattern) return new RegExp(k.pattern);
  if (id === 'steam_web') return /^[A-F0-9]{32}$/;
  return null;
};

route('GET', '/keys', () => (me(), ok(keyCatalog().map(storedKey))));
route('PUT', '/keys/{kid}', (req, p) => {
  requireAdmin();
  const k = keyCatalog().find((x) => x.id === p.kid);
  if (!k) fail(404, 'not_found', 'Unknown key.');
  const { value } = req.json() as { value: string };
  const re = keyPattern(p.kid);
  if (!value || (re && !re.test(value))) fail(422, 'validation', `That doesn't look like a valid ${k!.label}.`);
  db.keys[p.kid] = value;
  audit('key.set', p.kid);
  return ok(storedKey(k!));
});
route('DELETE', '/keys/{kid}', (_r, p) => {
  requireAdmin();
  delete db.keys[p.kid];
  audit('key.delete', p.kid);
  return noContent();
});
route('GET', '/audit', (req) => {
  requireAdmin();
  const limit = Number(req.query.get('limit') ?? 100);
  return ok(db.audit.slice(0, limit));
});

// ---------------- servers ----------------
route('GET', '/servers', () => (me(), ok(db.servers)));
route('GET', '/servers/{id}', (_r, p) => (me(), ok(server(p.id))));
route('POST', '/servers', (req) => {
  requireAdmin();
  const body = req.json() as {
    name: string;
    blueprintId: string;
    variables: Record<string, string>;
    agreements: Record<string, boolean>;
    keys: Record<string, string>;
    limits: Limits;
  };
  const bp = blueprints.find((b) => b.id === body.blueprintId);
  if (!bp) fail(422, 'validation', 'Unknown game.');
  if (!body.name?.trim()) fail(422, 'validation', 'Give the server a name.');
  for (const a of bp!.agreements) if (a.required && !body.agreements?.[a.id]) fail(422, 'validation', `You must accept: ${a.label}.`);
  for (const k of bp!.keys) {
    const v = body.keys?.[k.id] ?? db.keys[k.id];
    if (k.required && !v) fail(422, 'validation', `${k.label} is required.`);
    if (v && k.pattern && !new RegExp(k.pattern).test(v)) fail(422, 'validation', `${k.label} has the wrong format.`);
  }
  for (const v of bp!.variables) if (v.required && !body.variables?.[v.key]?.toString().trim()) fail(422, 'validation', `${v.label} is required.`);
  for (const [k, v] of Object.entries(body.keys ?? {})) if (v) db.keys[k] = v;

  const used = new Set(db.servers.flatMap((s) => s.ports.map((pt) => pt.port)));
  const ports = bp!.ports.map((pt) => {
    let port = pt.default;
    while (used.has(port)) port++;
    used.add(port);
    return { name: pt.name, port, protocol: pt.protocol };
  });
  const s: Server = {
    id: uid('srv-'),
    name: body.name.trim(),
    blueprintId: bp!.id,
    game: bp!.name,
    status: 'installing',
    variables: body.variables,
    limits: body.limits,
    ports,
    autoStart: true,
    autoRestart: true,
    sleepWhenEmptyMin: 0,
    createdAt: new Date().toISOString(),
    stats: null,
  };
  db.servers.push(s);
  db.files[s.id] = {
    '/logs': { isDir: true, size: 0, modTime: s.createdAt },
    '/README.txt': { isDir: false, size: 64, modTime: s.createdAt, content: `Installed by HostDeck from blueprint ${bp!.id}.\n` },
  };
  audit('server.create', s.name);
  setTimeout(() => install(s.id), 300);
  return ok(s, 201);
});
route('PATCH', '/servers/{id}', (req, p) => {
  me();
  const s = server(p.id);
  const patch = req.json() as Partial<Server>;
  if (patch.name !== undefined && !patch.name.trim()) fail(422, 'validation', 'Name cannot be empty.');
  const allowed: (keyof Server)[] = ['name', 'variables', 'limits', 'autoStart', 'autoRestart', 'sleepWhenEmptyMin'];
  for (const k of allowed) if (patch[k] !== undefined) (s as Record<string, unknown>)[k] = patch[k];
  if (s.stats && patch.variables?.max_players) s.stats.maxPlayers = Number(patch.variables.max_players) || s.stats.maxPlayers;
  save();
  audit('server.update', s.name);
  return ok(s);
});
route('DELETE', '/servers/{id}', (_r, p) => {
  requireAdmin();
  const s = server(p.id);
  db.servers = db.servers.filter((x) => x.id !== p.id);
  delete db.files[p.id];
  delete db.backups[p.id];
  delete db.schedules[p.id];
  audit('server.delete', s.name);
  return noContent();
});
route('POST', '/servers/{id}/power', (req, p) => {
  me();
  const s = server(p.id);
  const { action } = req.json() as { action: 'start' | 'stop' | 'restart' | 'kill' };
  if (s.status === 'installing') fail(409, 'conflict', 'The server is still installing.');
  power(p.id, action);
  audit(`server.power.${action}`, s.name);
  return accepted();
});
route('POST', '/servers/{id}/command', (req, p) => {
  me();
  server(p.id);
  const { command: cmd } = req.json() as { command: string };
  command(p.id, cmd);
  return accepted();
});
route('POST', '/servers/{id}/reinstall', (_r, p) => {
  requireAdmin();
  const s = server(p.id);
  if (s.status === 'running' || s.status === 'starting') fail(409, 'conflict', 'Stop the server before reinstalling.');
  install(p.id);
  audit('server.reinstall', s.name);
  return accepted();
});
route('GET', '/servers/{id}/logs', (req, p) => {
  me();
  server(p.id);
  const n = Number(req.query.get('lines') ?? 500);
  return ok({ lines: (db.consoles[p.id] ?? []).slice(-n) });
});

// ---------------- files ----------------
function normPath(p: string | null): string {
  const raw = (p ?? '/').replace(/\\/g, '/');
  const parts: string[] = [];
  for (const seg of raw.split('/')) {
    if (!seg || seg === '.') continue;
    if (seg === '..') fail(422, 'validation', 'Path escapes the server folder.');
    parts.push(seg);
  }
  return '/' + parts.join('/');
}
const parentOf = (p: string) => (p.lastIndexOf('/') <= 0 ? '/' : p.slice(0, p.lastIndexOf('/')));
const baseName = (p: string) => p.slice(p.lastIndexOf('/') + 1);
const fsOf = (id: string) => (db.files[id] ??= {});

route('GET', '/servers/{id}/files', (req, p) => {
  me();
  server(p.id);
  const dir = normPath(req.query.get('path'));
  const fs = fsOf(p.id);
  if (dir !== '/' && !fs[dir]?.isDir) fail(404, 'not_found', 'Folder not found.');
  const entries = Object.entries(fs)
    .filter(([path]) => path !== '/' && parentOf(path) === dir)
    .map(([path, e]) => ({ name: baseName(path), isDir: e.isDir, size: e.isDir ? 0 : e.size, modTime: e.modTime }));
  entries.sort((a, b) => (a.isDir === b.isDir ? a.name.localeCompare(b.name) : a.isDir ? -1 : 1));
  return ok(entries);
});
route('GET', '/servers/{id}/files/content', (req, p) => {
  me();
  const path = normPath(req.query.get('path'));
  const e = fsOf(server(p.id).id)[path];
  if (!e || e.isDir) fail(404, 'not_found', 'File not found.');
  if (e!.content === undefined) fail(422, 'validation', 'This file is binary and cannot be edited.');
  return { status: 200, text: e!.content, contentType: 'text/plain; charset=utf-8' };
});
route('PUT', '/servers/{id}/files/content', (req, p) => {
  me();
  const path = normPath(req.query.get('path'));
  const fs = fsOf(server(p.id).id);
  if (parentOf(path) !== '/' && !fs[parentOf(path)]?.isDir) fail(404, 'not_found', 'Folder not found.');
  const content = req.text();
  fs[path] = { isDir: false, size: new Blob([content]).size, modTime: new Date().toISOString(), content };
  save();
  audit('file.write', `${server(p.id).name}:${path}`);
  return noContent();
});
route('GET', '/servers/{id}/files/download', (req, p) => {
  me();
  const path = normPath(req.query.get('path'));
  const e = fsOf(server(p.id).id)[path];
  if (!e || e.isDir) fail(404, 'not_found', 'File not found.');
  const blob = e!.content !== undefined ? new Blob([e!.content]) : new Blob([`(mock binary placeholder for ${baseName(path)}, ${e!.size} bytes)`]);
  return { status: 200, blob, contentType: 'application/octet-stream' };
});
route('POST', '/servers/{id}/files/upload', async (req, p) => {
  me();
  const dir = normPath(req.query.get('path'));
  const fs = fsOf(server(p.id).id);
  const form = req.form();
  if (!form) fail(422, 'validation', 'Expected multipart form data.');
  for (const v of form!.getAll('file')) {
    if (!(v instanceof File)) continue;
    const isText = v.size < 512 * 1024 && (/^text\//.test(v.type) || /\.(txt|cfg|ini|json|ya?ml|properties|toml|lua|js|sh|md|log|xml|conf)$/i.test(v.name));
    const content = isText ? await v.text() : undefined;
    fs[(dir === '/' ? '' : dir) + '/' + v.name] = { isDir: false, size: v.size, modTime: new Date().toISOString(), content };
  }
  save();
  return noContent();
});
route('POST', '/servers/{id}/files/mkdir', (req, p) => {
  me();
  const path = normPath((req.json() as { path: string }).path);
  const fs = fsOf(server(p.id).id);
  if (fs[path]) fail(409, 'conflict', 'Something with that name already exists.');
  fs[path] = { isDir: true, size: 0, modTime: new Date().toISOString() };
  save();
  return noContent();
});
route('POST', '/servers/{id}/files/rename', (req, p) => {
  me();
  const body = req.json() as { from: string; to: string };
  const from = normPath(body.from);
  const to = normPath(body.to);
  const fs = fsOf(server(p.id).id);
  if (!fs[from]) fail(404, 'not_found', 'File not found.');
  if (fs[to]) fail(409, 'conflict', 'Something with that name already exists.');
  for (const key of Object.keys(fs)) {
    if (key === from || key.startsWith(from + '/')) {
      fs[to + key.slice(from.length)] = fs[key];
      delete fs[key];
    }
  }
  save();
  return noContent();
});
route('POST', '/servers/{id}/files/delete', (req, p) => {
  me();
  const { paths } = req.json() as { paths: string[] };
  const fs = fsOf(server(p.id).id);
  for (const raw of paths) {
    const path = normPath(raw);
    if (path === '/') fail(422, 'validation', "The server root can't be deleted.");
    for (const key of Object.keys(fs)) if (key === path || key.startsWith(path + '/')) delete fs[key];
  }
  save();
  audit('file.delete', `${server(p.id).name}: ${paths.length} item(s)`);
  return noContent();
});

// ---------------- backups ----------------
const dirSize = (fs: Record<string, MockFile>) => Object.values(fs).reduce((a, e) => a + e.size, 0);

route('GET', '/servers/{id}/backups', (_r, p) => (me(), server(p.id), ok(db.backups[p.id] ?? [])));
route('POST', '/servers/{id}/backups', (req, p) => {
  me();
  const s = server(p.id);
  const { name } = (req.json() ?? {}) as { name?: string };
  const b = { id: uid('b-'), name: name?.trim() || 'Manual backup', size: 0, createdAt: new Date().toISOString(), status: 'creating' as const };
  (db.backups[p.id] ??= []).unshift(b);
  save();
  audit('backup.create', s.name);
  setTimeout(() => {
    const found = db.backups[p.id]?.find((x) => x.id === b.id);
    if (found) {
      found.status = 'ready';
      // Grow from the last finished backup when there is one, so sizes stay consistent.
      const prev = db.backups[p.id]?.find((x) => x.id !== b.id && x.status === 'ready');
      const base = prev ? prev.size : Math.max(dirSize(fsOf(p.id)), 12_000_000);
      found.size = base + Math.floor(Math.random() * 6_000_000);
      save();
    }
  }, 4000);
  return ok(b, 201);
});
route('POST', '/servers/{id}/backups/{bid}/restore', (_r, p) => {
  me();
  const s = server(p.id);
  const b = db.backups[p.id]?.find((x) => x.id === p.bid);
  if (!b) fail(404, 'not_found', 'Backup not found.');
  if (b!.status !== 'ready') fail(409, 'conflict', 'Only finished backups can be restored.');
  const wasRunning = s.status === 'running';
  if (wasRunning) power(p.id, 'stop');
  audit('backup.restore', `${s.name}: ${b!.name}`);
  if (s.status !== 'running') setStatus(p.id, s.status);
  return accepted();
});
route('DELETE', '/servers/{id}/backups/{bid}', (_r, p) => {
  me();
  server(p.id);
  db.backups[p.id] = (db.backups[p.id] ?? []).filter((x) => x.id !== p.bid);
  save();
  return noContent();
});

// ---------------- schedules ----------------
function nextRun(cron: string): string | null {
  // Rough "next run" for the demo: next whole hour matching the hour field if numeric.
  const [m, h] = cron.split(/\s+/);
  const d = new Date();
  d.setSeconds(0, 0);
  if (/^\d+$/.test(m)) d.setMinutes(+m);
  if (/^\d+$/.test(h)) d.setHours(+h);
  while (d.getTime() <= Date.now()) d.setTime(d.getTime() + (/^\d+$/.test(h) ? 86_400_000 : 3_600_000));
  return d.toISOString();
}

route('GET', '/servers/{id}/schedules', (_r, p) => (me(), server(p.id), ok(db.schedules[p.id] ?? [])));
route('POST', '/servers/{id}/schedules', (req, p) => {
  me();
  server(p.id);
  const body = req.json() as Omit<Schedule, 'id' | 'lastRunAt' | 'nextRunAt'>;
  if (!body.name?.trim()) fail(422, 'validation', 'Give the schedule a name.');
  if (!body.actions?.length) fail(422, 'validation', 'Add at least one action.');
  const s: Schedule = { ...body, id: uid('s-'), lastRunAt: null, nextRunAt: body.enabled ? nextRun(body.cron) : null };
  (db.schedules[p.id] ??= []).push(s);
  save();
  return ok(s, 201);
});
route('PATCH', '/servers/{id}/schedules/{sid}', (req, p) => {
  me();
  const s = db.schedules[p.id]?.find((x) => x.id === p.sid);
  if (!s) fail(404, 'not_found', 'Schedule not found.');
  Object.assign(s!, req.json() as Partial<Schedule>);
  s!.nextRunAt = s!.enabled ? nextRun(s!.cron) : null;
  save();
  return ok(s);
});
route('DELETE', '/servers/{id}/schedules/{sid}', (_r, p) => {
  me();
  db.schedules[p.id] = (db.schedules[p.id] ?? []).filter((x) => x.id !== p.sid);
  save();
  return noContent();
});

export async function handle(req: Req): Promise<Res> {
  for (const r of routes) {
    if (r.method !== req.method) continue;
    const m = req.path.match(r.re);
    if (!m) continue;
    const params: Record<string, string> = {};
    r.keys.forEach((k, i) => (params[k] = decodeURIComponent(m[i + 1])));
    if (req.method !== 'GET' && req.headers.get('X-HostDeck') !== '1') {
      fail(403, 'forbidden', 'Missing X-HostDeck header.');
    }
    return r.handler(req, params);
  }
  fail(404, 'not_found', `No mock route for ${req.method} ${req.path}`);
  return { status: 500 };
}
