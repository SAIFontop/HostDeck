# Blueprint format

A blueprint is one YAML file in `blueprints/` describing how to install, start, stop and update a game server.
Go types live in `internal/blueprint/types.go` (the source of truth; this doc explains them).

Official blueprints are embedded in the binary. Your own go in `<data dir>/blueprints/*.yaml` and load at startup; one with the same `id` as an official blueprint replaces it. Invalid files are logged and skipped.

```yaml
id: minecraft-paper            # unique, [a-z0-9-]
name: Minecraft (Paper)
category: minecraft            # minecraft | cfx | steam | other
description: High-performance Minecraft Java server with plugin support.
icon: minecraft                # icon key the UI maps to an image
os: [linux, windows]

requirements:
  runtime: java                # java | dotnet | none  (engine provisions it into the cache dir)
  javaVersion: "21"            # may use a template: "{{ javaFor .version }}"
  steamcmd: false
  minMemoryMB: 1024
  recommendedMemoryMB: 4096

variables:                     # shown in the create wizard
  - key: version
    label: Version
    type: select               # text | number | select | boolean
    default: latest
    optionsFrom: papermc       # optional dynamic source the engine resolves (papermc, vanilla, fabric, cfx-artifacts)
  - key: max_players
    label: Max players
    type: number
    default: "20"

agreements:                    # checkbox in the wizard; required ones block creation
  - id: minecraft_eula
    label: I accept the Minecraft EULA
    url: https://aka.ms/MinecraftEULA
    required: true
    write: { file: eula.txt, content: "eula=true\n" }

keys:                          # stored globally (Settings → Keys), injected at install/start
  - id: cfx_license
    label: Cfx.re license key
    url: https://portal.cfx.re/servers/registration-keys
    required: true
    pattern: '^cfxk_[A-Za-z0-9_]+$'
    placeholder: cfxk_xxxxxxxxxxxx

ports:
  - { name: game, default: 25565, protocol: tcp }

install:                       # ordered steps; templates use Go text/template with . = vars
  - download: { url: "{{ .paper_url }}", to: server.jar }
  - steamcmd: { app: "730", validate: true }           # install/update a SteamCMD app into the server dir
  - extract: { file: fx.tar.xz, to: ., strip: 0 }
  - file: { path: server.properties, content: "server-port={{ .port_game }}\nmax-players={{ .max_players }}\n", overwrite: false }
  - set: { path: server.properties, format: properties, values: { server-port: "{{ .port_game }}" } }  # merge keys into an existing file
  - run: { linux: "chmod +x run.sh", windows: "" }

start:
  linux:   { exe: "{{ .java }}", args: ["-Xms{{ .mem_half }}M", "-Xmx{{ .mem }}M", "-jar", "server.jar", "nogui"] }
  windows: { exe: "{{ .java }}", args: ["-Xms{{ .mem_half }}M", "-Xmx{{ .mem }}M", "-jar", "server.jar", "nogui"] }
  env: { }
  readyPattern: 'Done \(.*\)! For help'
  playersPattern: 'There are (\d+) of a max of (\d+) players'   # optional, used with listCommand
  listCommand: list

stop:
  command: stop                # sent to stdin; empty = send Ctrl-C / SIGINT
  timeoutSec: 30               # then kill

update:
  steps: [ ... same as install ... ]
  preserve: [world, world_nether, world_the_end, plugins, server.properties, ops.json, whitelist.json]

backup:
  include: ["*"]
  exclude: [logs, cache, "*.log"]
```

## Built-in template values
`.port_<name>` assigned ports · `.mem` memory limit MB · `.mem_half` · `.java` path to provisioned java ·
`.server_dir` · `.os` · `.arch` · `.key_<id>` stored key values · every `variables[].key`.
Dynamic helpers resolved by the engine before install: `.paper_url`, `.vanilla_url`, `.fabric_url`, `.cfx_artifact_url`.

## Official set (v1)
minecraft-paper, minecraft-vanilla, minecraft-fabric, minecraft-forge, minecraft-bedrock, velocity,
fivem, redm, cs2, rust, palworld, valheim, ark-asa, project-zomboid, 7-days-to-die, terraria-tmodloader,
satisfactory, enshrouded, garrys-mod, steamcmd-generic.

## Engine details (v1)
- **Built-ins** (in addition to the list above): `.java_home`, `.java_bin`, `.java_version`, `.dotnet`, `.dotnet_root`,
  `.cache_dir`, `.steamcmd_dir`, `.exe_suffix` (`.exe` on Windows), `.path_list_sep`, `.mc_version` (resolved game version),
  plus `.paper_sha256`, `.paper_build`, `.velocity_url/_sha256/_version`, `.vanilla_sha1`, `.fabric_loader`,
  `.forge_installer_url`, `.forge_full_version`, `.bedrock_url`, `.bedrock_version`, `.cfx_artifact_build`.
  Helpers are resolved only when a blueprint references them. The version variable is `version`
  (Fabric also `loader_version`, Cfx `artifact` = recommended|latest|optional|critical).
- **Functions**: `javaFor <mcVersion>` (from upstream metadata, else a heuristic), `default`, `quote`, `shq` (shell quote),
  `add`, `lower`, `upper`, `trim`, `replace old new s`, `contains`, `hasPrefix`, `bool`, `env`.
  Unknown names are a load-time error.
- **Start args**: an arg that renders to `""` is dropped (conditional flags: `'{{ if .rcon_password }}+rcon.password{{ end }}'`);
  an arg starting with `...` is split shell-style into several args (`"...{{ .args }}"`). A relative `exe` is looked up in the
  server folder; bare names (`cmd.exe`, `bash`) use PATH. `start.dir` sets the working directory.
- **Extra fields**: `requirements.dotnetVersion` (channel, e.g. `"10.0"`), `download.sha1`, `extract.delete`,
  variable type `password`, set formats `toml` and `xml-property` (`<property name=".." value=".."/>`).
- **set formats**: `properties` key=value · `cfg` matches `key ...` or `set|sets|setr key ...`, appends `set key "v"`
  (prefix a key with `!` to append a bare command such as `endpoint_add_tcp`) · `ini` keys are `Section.Key`
  (last dot) · `json` dotted paths, JSON literals (numbers, true/false) are typed · `toml` like ini.
- **Runtimes** go to `CacheDir/runtimes` (Temurin JRE per Java version, .NET runtime per channel) and `CacheDir/steamcmd`;
  downloads are SHA-verified when the source publishes a hash.
- **State**: install/update writes `.hostdeck/blueprint.json` (resolved versions, Java version) in the server folder;
  `ResolveStart` reads it and never downloads. Updates with `version: latest` keep the installed game version and only
  take newer builds; set an explicit version to move up.
- **Update preserve** moves the listed paths (globs allowed) to `<server>.hd-preserve` during the update and back after;
  an interrupted update is recovered on the next run.
