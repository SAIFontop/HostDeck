# HostDeck

Self-hosted game server manager. One binary, one command to install, a professional web panel to
install, run, monitor, back up and update any game server on your own machine (Windows or Linux).

Free and open. No account, no subscription, no telemetry. Works fully offline.

## Layout

| Path | What |
|---|---|
| `cmd/hostdeck/` | Entry point: `run`, `install-service`, `reset-password`, `version` |
| `internal/` | Backend (Go): API, auth & sessions, server manager, supervisor, files, backups, metrics |
| `internal/blueprint/` | Game template engine (parse YAML, install, start/stop spec) |
| `blueprints/` | Official game templates (`*.yaml`), embedded in the binary |
| `web/` | Panel UI (React + TypeScript + Vite + Tailwind), built into `web/dist` and embedded |
| `installer/` | `install.sh` (Linux) and `install.ps1` (Windows) |
| `docs/` | `SPEC.md` product spec, `API.md` API contract, `BLUEPRINTS.md` template format |
| `scripts/` | Build scripts |

## Build

```powershell
./scripts/build.ps1          # builds web, then the Go binary into ./dist
```

Dev mode:

```powershell
go run ./cmd/hostdeck run --dev        # API on http://localhost:8420
cd web; npm run dev                    # UI on http://localhost:5173 (proxies /api)
```

Data lives in `./data` in dev, and in `/var/lib/hostdeck` (Linux) or `C:\ProgramData\HostDeck` (Windows) when installed.

## License

[MIT](LICENSE)
