<p align="center">
  <img src="docs/assets/social-preview.png" alt="HostDeck: run any game server on your own machine from one panel" width="100%">
</p>

<p align="center">
  <b>The self-hosted game server panel that installs in one command.</b><br>
  Minecraft, FiveM, CS2, Rust, Palworld, Valheim and more. One binary, no Docker, no database, no subscription.
</p>

<p align="center">
  <a href="https://github.com/SAIFontop/HostDeck/releases/latest"><img src="https://img.shields.io/github/v/release/SAIFontop/HostDeck?style=for-the-badge&color=6655E0&labelColor=0B0D12&label=release" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-6655E0?style=for-the-badge&labelColor=0B0D12" alt="MIT license"></a>
  <img src="https://img.shields.io/badge/Windows%20%7C%20Linux-6655E0?style=for-the-badge&labelColor=0B0D12&label=runs%20on" alt="Windows and Linux">
  <img src="https://img.shields.io/badge/Go%20%2B%20React-6655E0?style=for-the-badge&labelColor=0B0D12&label=built%20with" alt="Go and React">
  <a href="https://github.com/SAIFontop/HostDeck/stargazers"><img src="https://img.shields.io/github/stars/SAIFontop/HostDeck?style=for-the-badge&color=6655E0&labelColor=0B0D12" alt="Stars"></a>
</p>

<p align="center">
  <a href="#-install-in-one-command">Install</a> ·
  <a href="#-features">Features</a> ·
  <a href="#-supported-games">Games</a> ·
  <a href="#-screenshots">Screenshots</a> ·
  <a href="#-add-any-game">Add a game</a> ·
  <a href="#-roadmap">Roadmap</a>
</p>

---

## ⚡ Install in one command

**Linux** (Ubuntu, Debian, Fedora, Arch… with systemd, amd64 or arm64):

```bash
curl -fsSL https://raw.githubusercontent.com/SAIFontop/HostDeck/main/installer/install.sh | sudo sh
```

**Windows** (PowerShell as Administrator):

```powershell
irm https://raw.githubusercontent.com/SAIFontop/HostDeck/main/installer/install.ps1 | iex
```

Then open **`http://YOUR-SERVER-IP:8420`**, create your owner account, and pick a game.

**Just want to try it?** Download `hostdeck-windows-amd64.exe` from [Releases](https://github.com/SAIFontop/HostDeck/releases/latest) and double-click it. The panel opens in your browser; keep the window open while you use it. Windows may show *"Windows protected your PC"* because the file is not code-signed yet: click **More info → Run anyway**.

The installer downloads the binary from [Releases](https://github.com/SAIFontop/HostDeck/releases/latest), checks its SHA256, registers it to start at boot and opens the panel port. Prefer doing it by hand? Download `hostdeck-<os>-<arch>` and run `hostdeck run`.

## ✨ Features

|  |  |
|---|---|
| 🎮 **Pick a game, click Create** | Java, .NET and SteamCMD are fetched for you. Versions are listed live from the official sources. |
| 📝 **No config files to edit** | EULAs, license keys and settings are filled in the panel, with a **Get it here** link next to every key. |
| 🖥️ **Live console** | Real-time output over WebSocket, command history, colors, download log. |
| 📁 **File manager** | Browse, upload, edit with a full code editor (syntax highlighting), extract archives. |
| 💾 **Backups** | Compressed snapshots (tar + zstd), one-click restore, scheduled backups. |
| ⏰ **Schedules** | Cron jobs for restarts, backups, start/stop or any console command. |
| 📈 **Live stats** | CPU, memory, disk and players per server and for the whole machine. |
| 🧱 **Resource limits** | Memory and CPU caps per server (Job Objects on Windows, cgroups v2 on Linux). |
| 🔁 **Self-healing** | Auto-restart on crash, auto-start on boot, graceful stop with the game's own command. |
| 🔐 **Secure by default** | Argon2id passwords, 2FA (TOTP) with recovery codes, session list with remote sign-out, CSRF protection. |
| 👥 **Multi-user** | Owner, admin and user roles. |
| 📦 **One file** | A single Go binary with the panel embedded. No Docker, no external database (SQLite inside). |

## 🎮 Supported games

| Family | Templates |
|---|---|
| **Minecraft** | Paper · Vanilla · Fabric · Forge · Bedrock · Velocity proxy |
| **Cfx.re** | FiveM (GTA V, with txAdmin) · RedM (RDR2) |
| **Steam** | Counter-Strike 2 · Rust (Oxide) · Palworld · Valheim · ARK: Survival Ascended · Project Zomboid · 7 Days to Die · Satisfactory · Enshrouded · Garry's Mod |
| **Other** | Terraria (tModLoader) · **Any SteamCMD app by App ID** |

Missing your game? [Add it in a few lines of YAML](#-add-any-game) or [open an issue](https://github.com/SAIFontop/HostDeck/issues/new).

## 📸 Screenshots

<table>
  <tr>
    <td width="50%"><img src="docs/assets/create.png" alt="Pick a game"><p align="center"><b>Pick a game</b></p></td>
    <td width="50%"><img src="docs/assets/keys.png" alt="Keys and agreements in the panel"><p align="center"><b>Keys and EULAs right in the panel</b></p></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/assets/console.png" alt="Live console"><p align="center"><b>Live console and stats</b></p></td>
    <td width="50%"><img src="docs/assets/files.png" alt="File manager"><p align="center"><b>File manager</b></p></td>
  </tr>
</table>

<sub>Screenshots use the built-in demo data (`npm run dev:mock` in `web/`).</sub>

## 🧩 Add any game

Every game is a small YAML **blueprint**: what to download, which variables to ask for, how to start, stop and detect "ready". Save it in the `blueprints` folder of the data directory (`/var/lib/hostdeck/blueprints` on Linux, `C:\ProgramData\HostDeck\blueprints` on Windows), restart HostDeck, and it shows up in the panel. A file with the same `id` as a built-in game replaces it.

```yaml
id: my-game
name: My Game
category: steam
os: [linux, windows]
requirements: { runtime: none, steamcmd: true, minMemoryMB: 2048 }
variables:
  - { key: max_players, label: Max players, type: number, default: "16" }
ports:
  - { name: game, default: 27015, protocol: udp }
install:
  - steamcmd: { app: "123456" }
start:
  linux:   { exe: MyGameServer.x86_64, args: [-port, "{{ .port_game }}", -players, "{{ .max_players }}"] }
  windows: { exe: MyGameServer.exe,    args: [-port, "{{ .port_game }}", -players, "{{ .max_players }}"] }
  readyPattern: '(?i)server started'
stop: { command: quit, timeoutSec: 30 }
```

Full reference: [docs/BLUEPRINTS.md](docs/BLUEPRINTS.md).

## 🛠️ Build from source

Needs Go 1.26+ and Node 20+.

```powershell
./scripts/build.ps1 -Version 0.1.0     # builds the panel, then binaries + SHA256SUMS into ./dist
```

Dev mode:

```bash
go run ./cmd/hostdeck run --dev        # API on http://localhost:8420
cd web && npm run dev                  # UI on http://localhost:5173 (proxies /api)
cd web && npm run dev:mock             # UI only, with demo data, no backend needed
```

| Path | What |
|---|---|
| `cmd/hostdeck/` | Entry point: `run`, `reset-password`, `version` |
| `internal/` | Backend: API, auth, server manager, supervisor, files, backups, metrics, scheduler |
| `internal/blueprint/` | Game template engine |
| `blueprints/` | Official game templates, embedded in the binary |
| `web/` | Panel UI (React, TypeScript, Vite, Tailwind) |
| `installer/` | `install.sh` (Linux) and `install.ps1` (Windows) |
| `docs/` | Spec, API contract, blueprint format |

## 🗺️ Roadmap

HostDeck is young. Already working: everything in [Features](#-features). Next up:

- [ ] SFTP access
- [ ] Per-server permissions for users
- [ ] Disk quotas
- [ ] Sleep when empty (wake on join)
- [ ] Native Windows service and one-click self-update
- [ ] More real-world testing of every Steam template

Ideas and bug reports are welcome in [Issues](https://github.com/SAIFontop/HostDeck/issues).

## 🤝 Contributing

Pull requests are welcome, especially new game blueprints. Run `go test ./...` and `npm run lint` in `web/` before opening one.

If HostDeck saves you time, **give it a ⭐**. It helps other people find it.

## 📄 License

[MIT](LICENSE) © SAIF. Game names and artwork belong to their owners; HostDeck is not affiliated with any game publisher.
