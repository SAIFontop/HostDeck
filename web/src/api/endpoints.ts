import { api, apiUrl } from './client';
import type {
  AuditEntry,
  Backup,
  Blueprint,
  FileEntry,
  Limits,
  PowerAction,
  Role,
  Schedule,
  ScheduleAction,
  Server,
  Session,
  StoredKey,
  SystemInfo,
  User,
} from './types';

const enc = encodeURIComponent;

export const setupApi = {
  status: () => api<{ needsSetup: boolean }>('/setup/status', { silent401: true }),
  create: (username: string, password: string) =>
    api<{ user: User }>('/setup', { method: 'POST', body: { username, password }, silent401: true }),
};

export const authApi = {
  me: () => api<{ user: User }>('/auth/me', { silent401: true }),
  login: (username: string, password: string, totp?: string) =>
    api<{ user: User }>('/auth/login', {
      method: 'POST',
      body: totp ? { username, password, totp } : { username, password },
      silent401: true,
    }),
  logout: () => api('/auth/logout', { method: 'POST', silent401: true }),
  sessions: () => api<Session[]>('/auth/sessions'),
  revokeSession: (id: string) => api(`/auth/sessions/${enc(id)}`, { method: 'DELETE' }),
  revokeOthers: () => api('/auth/sessions', { method: 'DELETE' }),
  changePassword: (current: string, next: string) =>
    api('/auth/password', { method: 'POST', body: { current, next } }),
  totpSetup: () => api<{ secret: string; otpauthUrl: string }>('/auth/totp/setup', { method: 'POST' }),
  totpEnable: (code: string) =>
    api<{ recoveryCodes: string[] }>('/auth/totp/enable', { method: 'POST', body: { code } }),
  totpDisable: (code: string) => api('/auth/totp/disable', { method: 'POST', body: { code } }),
};

export const usersApi = {
  list: () => api<User[]>('/users'),
  create: (username: string, password: string, role: Role) =>
    api<User>('/users', { method: 'POST', body: { username, password, role } }),
  update: (id: string, patch: { role?: Role; password?: string }) =>
    api<User>(`/users/${enc(id)}`, { method: 'PATCH', body: patch }),
  remove: (id: string) => api(`/users/${enc(id)}`, { method: 'DELETE' }),
};

export const systemApi = {
  info: () => api<SystemInfo>('/system'),
  blueprints: () => api<Blueprint[]>('/blueprints'),
  keys: () => api<StoredKey[]>('/keys'),
  setKey: (id: string, value: string) => api<StoredKey>(`/keys/${enc(id)}`, { method: 'PUT', body: { value } }),
  removeKey: (id: string) => api(`/keys/${enc(id)}`, { method: 'DELETE' }),
  audit: (limit = 100) => api<AuditEntry[]>('/audit', { query: { limit } }),
};

export type CreateServerBody = {
  name: string;
  blueprintId: string;
  variables: Record<string, string>;
  agreements: Record<string, boolean>;
  keys: Record<string, string>;
  limits: Limits;
};
export type ServerPatch = Partial<
  Pick<Server, 'name' | 'variables' | 'limits' | 'autoStart' | 'autoRestart' | 'sleepWhenEmptyMin'>
>;

export const serversApi = {
  list: () => api<Server[]>('/servers'),
  get: (id: string) => api<Server>(`/servers/${enc(id)}`),
  create: (body: CreateServerBody) => api<Server>('/servers', { method: 'POST', body }),
  update: (id: string, patch: ServerPatch) => api<Server>(`/servers/${enc(id)}`, { method: 'PATCH', body: patch }),
  remove: (id: string) => api(`/servers/${enc(id)}`, { method: 'DELETE' }),
  power: (id: string, action: PowerAction) =>
    api(`/servers/${enc(id)}/power`, { method: 'POST', body: { action } }),
  command: (id: string, command: string) =>
    api(`/servers/${enc(id)}/command`, { method: 'POST', body: { command } }),
  reinstall: (id: string) => api(`/servers/${enc(id)}/reinstall`, { method: 'POST' }),
  logs: (id: string, lines = 500) => api<{ lines: string[] }>(`/servers/${enc(id)}/logs`, { query: { lines } }),
};

export const filesApi = {
  list: (id: string, path: string) => api<FileEntry[]>(`/servers/${enc(id)}/files`, { query: { path } }),
  read: (id: string, path: string) =>
    api<string>(`/servers/${enc(id)}/files/content`, { query: { path }, text: true }),
  write: (id: string, path: string, content: string) =>
    api(`/servers/${enc(id)}/files/content`, { method: 'PUT', query: { path }, raw: content }),
  downloadUrl: (id: string, path: string) => apiUrl(`/servers/${enc(id)}/files/download`, { path }),
  upload: (id: string, dir: string, files: File[]) => {
    const form = new FormData();
    for (const f of files) form.append('file', f, f.name);
    return api(`/servers/${enc(id)}/files/upload`, { method: 'POST', query: { path: dir }, raw: form });
  },
  mkdir: (id: string, path: string) => api(`/servers/${enc(id)}/files/mkdir`, { method: 'POST', body: { path } }),
  rename: (id: string, from: string, to: string) =>
    api(`/servers/${enc(id)}/files/rename`, { method: 'POST', body: { from, to } }),
  remove: (id: string, paths: string[]) =>
    api(`/servers/${enc(id)}/files/delete`, { method: 'POST', body: { paths } }),
};

export const backupsApi = {
  list: (id: string) => api<Backup[]>(`/servers/${enc(id)}/backups`),
  create: (id: string, name?: string) =>
    api<Backup>(`/servers/${enc(id)}/backups`, { method: 'POST', body: name ? { name } : {} }),
  restore: (id: string, bid: string) =>
    api(`/servers/${enc(id)}/backups/${enc(bid)}/restore`, { method: 'POST' }),
  remove: (id: string, bid: string) => api(`/servers/${enc(id)}/backups/${enc(bid)}`, { method: 'DELETE' }),
};

export type ScheduleBody = { name: string; cron: string; actions: ScheduleAction[]; enabled: boolean };

export const schedulesApi = {
  list: (id: string) => api<Schedule[]>(`/servers/${enc(id)}/schedules`),
  create: (id: string, body: ScheduleBody) =>
    api<Schedule>(`/servers/${enc(id)}/schedules`, { method: 'POST', body }),
  update: (id: string, sid: string, patch: Partial<ScheduleBody>) =>
    api<Schedule>(`/servers/${enc(id)}/schedules/${enc(sid)}`, { method: 'PATCH', body: patch }),
  remove: (id: string, sid: string) => api(`/servers/${enc(id)}/schedules/${enc(sid)}`, { method: 'DELETE' }),
};
