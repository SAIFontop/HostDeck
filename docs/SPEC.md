# HostDeck — Product spec

## Product
- Software the customer installs on **their own** machine (PC, VPS or dedicated). We host nothing.
- **One price: $5, one-time.** Free updates. License key activates once, then works offline.
- English UI (i18n-ready). Not tied to any single game.
- One binary (Go) with the web UI embedded. No Docker, no external database required.

## Modes
| Mode | Use |
|---|---|
| `standalone` (default) | Panel + agent in one process on one machine |
| `master` | Panel that also controls remote nodes |
| `node` | Agent only, connected to a master over gRPC + mTLS (phase 7) |

## Stack
| Part | Choice |
|---|---|
| Backend | Go 1.26, `net/http` + `chi`, `log/slog` |
| DB | SQLite (`modernc.org/sqlite`, no CGO), WAL mode, migrations in `internal/db/migrations` |
| Realtime | WebSocket (`github.com/coder/websocket`) |
| Templates | YAML blueprints (`gopkg.in/yaml.v3`) |
| Files | Built-in file API + SFTP (`pkg/sftp`) |
| Backups | zstd tar snapshots (phase 1), Kopia/S3 later |
| Metrics | `gopsutil` |
| Frontend | React 19, TypeScript, Vite, TailwindCSS, TanStack Query, Zustand, xterm.js, Monaco, uPlot, Lucide |
| Isolation | Linux: dedicated user + cgroups v2. Windows: Job Objects (memory/CPU limits) |
| License | Ed25519-signed key bound to machine fingerprint |

## Features (v1 target)
- First-run setup wizard (owner account).
- **Accounts & multi-session auth**: argon2id passwords, server-side sessions (cookie `hd_session`),
  list active sessions per user (device, IP, last seen), revoke one or all others, optional TOTP 2FA,
  roles: owner / admin / user, per-server permissions, audit log.
- Create server from a blueprint in 3 steps: game → keys & agreements → resources.
  Agreements (e.g. Minecraft EULA) and keys (Cfx.re license, Steam GSLT, CurseForge API) are entered
  **in the UI** with a "Get it here ↗" link; HostDeck writes them into the right files.
- Power: start / stop / restart / kill. Auto-start on boot, auto-restart on crash (with crash-loop guard).
- Live console over WebSocket with command input and history.
- File manager: browse, edit (Monaco), upload, download, rename, delete, mkdir. Jailed to the server dir.
- Backups: manual + scheduled, restore, retention.
- Schedules: cron → command / restart / backup / start / stop.
- Live stats: CPU, RAM, players, uptime. Host stats on dashboard.
- Settings → Keys & Accounts: all keys in one place, masked, encrypted at rest.
- Sleep-when-empty and safe auto-update (phase 6).
- Mod manager: Modrinth (no key), CurseForge (key) (phase 6).

## Design
Dark UI. Tokens: bg `#0B0D12`, surface `#12151C`, raised `#1A1E27`, border `#262B36`, text `#E6E8EE`,
muted `#8A92A6`, accent `#6655E0`, accent text `#A99FF7`, running `#4ADE80`, starting `#FBBF24`,
sleeping `#60A5FA`, crashed `#F87171`. Fonts: Inter (UI), JetBrains Mono (console/code). Radius 10–12px cards, 8px controls.
Reference mockup: https://claude.ai/artifact/2PM9ZhjBuYmeftHtEzVLL8

## Phases
1. Core: auth/sessions, server manager, supervisor, blueprint engine, Minecraft + FiveM. Panel UI.
2. Windows + Linux service install, installers.
3. SteamCMD games, 12+ blueprints.
4. Backups + schedules.
5. Mods, sleep-on-idle, safe update, Discord.
6. Multi-node.
7. Licensing, self-update, release.
