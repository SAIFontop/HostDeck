# HostDeck API contract (v1)

This file is the contract between the backend (`internal/`) and the panel (`web/`). Change it first, then code.

- Base path `/api`. JSON in and out (`Content-Type: application/json`) unless stated.
- Default listen address `:8420`.
- Auth: HttpOnly cookie `hd_session` (SameSite=Strict). Every non-GET request must also send header
  `X-HostDeck: 1` (CSRF guard); the server rejects mutating requests without it with 403.
- Errors: HTTP status + `{"error":{"code":"snake_case","message":"Human text"}}`.
  Codes: `unauthorized`, `forbidden`, `not_found`, `validation`, `conflict`, `setup_required`, `totp_required`, `internal`.
- Times are RFC 3339 strings. IDs are strings.

## Types

```ts
type Role = "owner" | "admin" | "user";
type User = { id: string; username: string; role: Role; totpEnabled: boolean; createdAt: string };

type Session = { id: string; current: boolean; userAgent: string; ip: string; createdAt: string; lastSeenAt: string };

type ServerStatus = "installing" | "install_failed" | "stopped" | "starting" | "running" | "stopping" | "crashed" | "sleeping";

type Port = { name: string; port: number; protocol: "tcp" | "udp" | "both" };

type Limits = { memoryMB: number; cpuPercent: number; diskMB: number }; // cpuPercent: 100 = one core, 0 = unlimited

type Stats = { cpu: number; memoryMB: number; players: number; maxPlayers: number; uptimeSec: number };

type Server = {
  id: string; name: string; blueprintId: string; game: string; // game = blueprint display name
  status: ServerStatus; variables: Record<string, string>; limits: Limits; ports: Port[];
  autoStart: boolean; autoRestart: boolean; sleepWhenEmptyMin: number; // 0 = off
  createdAt: string; stats: Stats | null;
};

type BlueprintVariable = { key: string; label: string; type: "text" | "number" | "select" | "boolean";
  default: string; options?: string[]; required?: boolean; description?: string };
type BlueprintAgreement = { id: string; label: string; url: string; required: boolean };
type BlueprintKey = { id: string; label: string; url: string; required: boolean; pattern?: string; placeholder?: string; description?: string };

type Blueprint = {
  id: string; name: string; category: string; description: string; icon: string; os: ("linux" | "windows")[];
  variables: BlueprintVariable[]; agreements: BlueprintAgreement[]; keys: BlueprintKey[];
  ports: { name: string; default: number; protocol: "tcp" | "udp" | "both" }[];
  requirements: { minMemoryMB: number; recommendedMemoryMB: number };
};

type StoredKey = { id: string; label: string; url: string; set: boolean; masked: string }; // masked e.g. "cfxk_••••3f9a"

type FileEntry = { name: string; isDir: boolean; size: number; modTime: string };
type Backup = { id: string; name: string; size: number; createdAt: string; status: "creating" | "ready" | "failed" };
type ScheduleAction = { type: "command" | "restart" | "backup" | "start" | "stop"; payload?: string };
type Schedule = { id: string; name: string; cron: string; actions: ScheduleAction[]; enabled: boolean; lastRunAt: string | null; nextRunAt: string | null };

type SystemInfo = { version: string; os: string; arch: string; hostname: string;
  cpu: { model: string; cores: number; usage: number }; memory: { totalMB: number; usedMB: number };
  disk: { totalMB: number; usedMB: number }; uptimeSec: number };
```

## Setup & auth
| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/setup/status` | – | `{needsSetup: boolean}` |
| POST | `/api/setup` | `{username, password}` | `{user: User}` + session cookie. 409 if already set up |
| POST | `/api/auth/login` | `{username, password, totp?}` | `{user: User}` + cookie. 401 `totp_required` when 2FA on and code missing |
| POST | `/api/auth/logout` | – | 204 |
| GET | `/api/auth/me` | – | `{user: User}` or 401 |
| GET | `/api/auth/sessions` | – | `Session[]` (current user) |
| DELETE | `/api/auth/sessions/{id}` | – | 204 |
| DELETE | `/api/auth/sessions` | – | 204, revokes all **other** sessions |
| POST | `/api/auth/password` | `{current, next}` | 204, revokes other sessions |
| POST | `/api/auth/totp/setup` | – | `{secret, otpauthUrl}` |
| POST | `/api/auth/totp/enable` | `{code}` | `{recoveryCodes: string[]}` |
| POST | `/api/auth/totp/disable` | `{code}` | 204 |

## Users (owner/admin)
| GET | `/api/users` | – | `User[]` |
|---|---|---|---|
| POST | `/api/users` | `{username, password, role}` | `User` |
| PATCH | `/api/users/{id}` | `{role?, password?}` | `User` |
| DELETE | `/api/users/{id}` | – | 204 |

## System
| GET | `/api/system` | – | `SystemInfo` |
|---|---|---|---|
| GET | `/api/blueprints` | – | `Blueprint[]` |
| GET | `/api/blueprints/{id}/variables/{key}/options` | – | `string[]` (dynamic select lists, e.g. game versions) |
| GET | `/api/blueprints/{id}/image` | – | official artwork, fetched once from the publisher (allowlisted hosts) and cached in `data/cache/images`. `Blueprint` gains `image?` (this URL) and `imageFit?: "cover" \| "contain"` |
| GET | `/api/keys` | – | `StoredKey[]` (every key any blueprint declares, plus `curseforge`, `steam_web`) |
| PUT | `/api/keys/{id}` | `{value}` | `StoredKey` (validated against pattern) |
| DELETE | `/api/keys/{id}` | – | 204 |
| GET | `/api/audit?limit=100` | – | `{id, user, action, target, ip, at}[]` |

## Servers
| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/servers` | – | `Server[]` |
| POST | `/api/servers` | `{name, blueprintId, variables, agreements: Record<id, boolean>, keys: Record<id, string>, limits}` | `Server` (status `installing`). Keys given here are stored globally too. 422 `validation` if a required agreement/key is missing |
| GET | `/api/servers/{id}` | – | `Server` |
| PATCH | `/api/servers/{id}` | `{name?, variables?, limits?, autoStart?, autoRestart?, sleepWhenEmptyMin?}` | `Server` |
| DELETE | `/api/servers/{id}` | – | 204 (stops it, deletes files) |
| POST | `/api/servers/{id}/power` | `{action: "start"|"stop"|"restart"|"kill"}` | 202 |
| POST | `/api/servers/{id}/command` | `{command}` | 202 |
| POST | `/api/servers/{id}/reinstall` | – | 202 |
| GET | `/api/servers/{id}/logs?lines=500` | – | `{lines: string[]}` |

### Files (paths are relative to the server root, `/` = root; `..` escapes are rejected)
| GET | `/api/servers/{id}/files?path=/` | – | `FileEntry[]` (dirs first) |
|---|---|---|---|
| GET | `/api/servers/{id}/files/content?path=` | – | raw text (max 5 MB) |
| PUT | `/api/servers/{id}/files/content?path=` | raw body | 204 |
| GET | `/api/servers/{id}/files/download?path=` | – | file stream |
| POST | `/api/servers/{id}/files/upload?path=/dir` | multipart `file` (many) | 204 |
| POST | `/api/servers/{id}/files/mkdir` | `{path}` | 204 |
| POST | `/api/servers/{id}/files/rename` | `{from, to}` | 204 |
| POST | `/api/servers/{id}/files/delete` | `{paths: string[]}` | 204 |

### Backups & schedules
| GET | `/api/servers/{id}/backups` | – | `Backup[]` |
|---|---|---|---|
| POST | `/api/servers/{id}/backups` | `{name?}` | `Backup` |
| POST | `/api/servers/{id}/backups/{bid}/restore` | – | 202 |
| DELETE | `/api/servers/{id}/backups/{bid}` | – | 204 |
| GET | `/api/servers/{id}/schedules` | – | `Schedule[]` |
| POST | `/api/servers/{id}/schedules` | `{name, cron, actions, enabled}` | `Schedule` |
| PATCH | `/api/servers/{id}/schedules/{sid}` | partial | `Schedule` |
| DELETE | `/api/servers/{id}/schedules/{sid}` | – | 204 |

## WebSockets (cookie auth; JSON text frames)

`GET /api/servers/{id}/ws` — one server.
- On connect server sends `{type:"history", lines: string[]}` (last 200 console lines) and `{type:"status", status}`.
- Server → client: `{type:"console", line}`, `{type:"status", status}`, `{type:"stats", stats: Stats}` (every 2 s while running),
  `{type:"install", line, progress?: number /*0..1*/}`.
- Client → server: `{type:"command", command}`, `{type:"power", action}`.

`GET /api/ws` — dashboard feed.
- Server → client: `{type:"server.status", id, status}`, `{type:"server.stats", id, stats}`, `{type:"system", system: SystemInfo}` (every 5 s).
