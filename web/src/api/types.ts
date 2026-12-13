// Mirrors docs/API.md (the binding contract). Keep in sync with it.

export type Role = 'owner' | 'admin' | 'user';
export type User = { id: string; username: string; role: Role; totpEnabled: boolean; createdAt: string };

export type Session = {
  id: string;
  current: boolean;
  userAgent: string;
  ip: string;
  createdAt: string;
  lastSeenAt: string;
};

export type ServerStatus =
  | 'installing'
  | 'install_failed'
  | 'stopped'
  | 'starting'
  | 'running'
  | 'stopping'
  | 'crashed'
  | 'sleeping';

export type Protocol = 'tcp' | 'udp' | 'both';
export type Port = { name: string; port: number; protocol: Protocol };

/** cpuPercent: 100 = one core, 0 = unlimited */
export type Limits = { memoryMB: number; cpuPercent: number; diskMB: number };

export type Stats = { cpu: number; memoryMB: number; players: number; maxPlayers: number; uptimeSec: number };

export type Server = {
  id: string;
  name: string;
  blueprintId: string;
  game: string;
  status: ServerStatus;
  variables: Record<string, string>;
  limits: Limits;
  ports: Port[];
  autoStart: boolean;
  autoRestart: boolean;
  /** 0 = off */
  sleepWhenEmptyMin: number;
  createdAt: string;
  stats: Stats | null;
};

export type BlueprintVariable = {
  key: string;
  label: string;
  type: 'text' | 'number' | 'select' | 'boolean';
  default: string;
  options?: string[];
  required?: boolean;
  description?: string;
};
export type BlueprintAgreement = { id: string; label: string; url: string; required: boolean };
export type BlueprintKey = {
  id: string;
  label: string;
  url: string;
  required: boolean;
  pattern?: string;
  placeholder?: string;
  description?: string;
};

export type Blueprint = {
  id: string;
  name: string;
  category: string;
  description: string;
  icon: string;
  /** Same-origin URL of the official artwork (cached by the backend). */
  image?: string;
  imageFit?: 'cover' | 'contain';
  os: ('linux' | 'windows')[];
  variables: BlueprintVariable[];
  agreements: BlueprintAgreement[];
  keys: BlueprintKey[];
  ports: { name: string; default: number; protocol: Protocol }[];
  requirements: { minMemoryMB: number; recommendedMemoryMB: number };
};

export type StoredKey = { id: string; label: string; url: string; set: boolean; masked: string };

export type FileEntry = { name: string; isDir: boolean; size: number; modTime: string };
export type Backup = {
  id: string;
  name: string;
  size: number;
  createdAt: string;
  status: 'creating' | 'ready' | 'failed';
};
export type ScheduleActionType = 'command' | 'restart' | 'backup' | 'start' | 'stop';
export type ScheduleAction = { type: ScheduleActionType; payload?: string };
export type Schedule = {
  id: string;
  name: string;
  cron: string;
  actions: ScheduleAction[];
  enabled: boolean;
  lastRunAt: string | null;
  nextRunAt: string | null;
};

export type SystemInfo = {
  version: string;
  os: string;
  arch: string;
  hostname: string;
  cpu: { model: string; cores: number; usage: number };
  memory: { totalMB: number; usedMB: number };
  disk: { totalMB: number; usedMB: number };
  uptimeSec: number;
};

export type AuditEntry = { id: string; user: string; action: string; target: string; ip: string; at: string };

export type PowerAction = 'start' | 'stop' | 'restart' | 'kill';

export type ErrorCode =
  | 'unauthorized'
  | 'forbidden'
  | 'not_found'
  | 'validation'
  | 'conflict'
  | 'setup_required'
  | 'totp_required'
  | 'internal';

// WebSocket messages
export type ServerWsIn =
  | { type: 'history'; lines: string[] }
  | { type: 'status'; status: ServerStatus }
  | { type: 'console'; line: string }
  | { type: 'stats'; stats: Stats }
  | { type: 'install'; line: string; progress?: number };
export type ServerWsOut = { type: 'command'; command: string } | { type: 'power'; action: PowerAction };

export type FeedWsIn =
  | { type: 'server.status'; id: string; status: ServerStatus }
  | { type: 'server.stats'; id: string; stats: Stats }
  | { type: 'system'; system: SystemInfo };
