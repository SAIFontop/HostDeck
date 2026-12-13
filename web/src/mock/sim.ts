import type { FeedWsIn, PowerAction, Server, ServerStatus, ServerWsIn, Stats, SystemInfo } from '@/api/types';
import { blueprints, db, save } from './db';

type Sub<T> = (msg: T) => void;
const feedSubs = new Set<Sub<FeedWsIn>>();
const serverSubs = new Map<string, Set<Sub<ServerWsIn>>>();

export function subscribeFeed(fn: Sub<FeedWsIn>) {
  feedSubs.add(fn);
  return () => feedSubs.delete(fn);
}
export function subscribeServer(id: string, fn: Sub<ServerWsIn>) {
  let set = serverSubs.get(id);
  if (!set) serverSubs.set(id, (set = new Set()));
  set.add(fn);
  return () => set!.delete(fn);
}
const emitFeed = (m: FeedWsIn) => feedSubs.forEach((fn) => fn(m));
const emitServer = (id: string, m: ServerWsIn) => serverSubs.get(id)?.forEach((fn) => fn(m));

// ---------- console ----------
// When building seeded history, lines are back-dated so timestamps look real.
let backdateMs = 0;
const ts = () => new Date(Date.now() - backdateMs).toTimeString().slice(0, 8);
const ESC = '\x1b[';
const c = {
  gray: (s: string) => `${ESC}90m${s}${ESC}0m`,
  green: (s: string) => `${ESC}32m${s}${ESC}0m`,
  yellow: (s: string) => `${ESC}33m${s}${ESC}0m`,
  red: (s: string) => `${ESC}31m${s}${ESC}0m`,
  cyan: (s: string) => `${ESC}36m${s}${ESC}0m`,
  magenta: (s: string) => `${ESC}35m${s}${ESC}0m`,
};

type Flavor = 'minecraft' | 'cfx' | 'steam' | 'other';
function flavor(s: Server): Flavor {
  const cat = blueprints.find((b) => b.id === s.blueprintId)?.category;
  return cat === 'minecraft' || cat === 'cfx' || cat === 'steam' ? cat : 'other';
}

function fmt(fl: Flavor, level: 'INFO' | 'WARN' | 'ERROR', msg: string): string {
  if (fl === 'minecraft') {
    const lv = level === 'WARN' ? c.yellow(level) : level === 'ERROR' ? c.red(level) : level;
    return `[${ts()} ${lv}]: ${msg}`;
  }
  if (fl === 'cfx') {
    const tag = level === 'INFO' ? c.cyan('[    script:qb-core] ') : level === 'WARN' ? c.yellow('[       citizen-server-impl] ') : c.red('[         resources:error] ');
    return tag + msg;
  }
  const lv = level === 'WARN' ? c.yellow('Warning') : level === 'ERROR' ? c.red('Error') : c.gray('Log');
  return `${c.gray(ts())} ${lv}: ${msg}`;
}

const NAMES = ['Ahmed_99', 'Sara_K', 'xNova', 'Blocky_Bob', 'Lina', 'Omar.dev', 'Kai', 'Mira', 'ZeroCool', 'Faisal', 'Noor', 'Tom_B'];
const pick = <T>(a: T[]) => a[Math.floor(Math.random() * a.length)];

function bootLines(s: Server): string[] {
  const fl = flavor(s);
  const port = s.ports[0]?.port ?? 0;
  if (fl === 'minecraft')
    return [
      fmt(fl, 'INFO', `Starting minecraft server version ${s.variables.version === 'latest' ? '1.21.4' : s.variables.version ?? '1.21.4'}`),
      fmt(fl, 'INFO', 'Loading properties'),
      fmt(fl, 'INFO', `Default game type: SURVIVAL`),
      fmt(fl, 'INFO', `Starting Minecraft server on *:${port}`),
      fmt(fl, 'INFO', 'Using epoll channel type'),
      fmt(fl, 'INFO', 'Preparing level "world"'),
      fmt(fl, 'INFO', 'Preparing start region for dimension minecraft:overworld'),
      fmt(fl, 'INFO', 'Loaded 3 plugins (EssentialsX, LuckPerms, WorldEdit)'),
      fmt(fl, 'INFO', `Done (${(4 + Math.random() * 4).toFixed(3)}s)! For help, type "help"`),
    ];
  if (fl === 'cfx')
    return [
      c.gray('[    c-scripting-core] ') + 'Creating script environments for sessionmanager',
      c.gray('[           resources] ') + 'Scanning resources.',
      c.gray('[           resources] ') + 'Found 214 resources.',
      c.gray('[         svadhesive] ') + 'Authenticating server license key...',
      c.gray('[         svadhesive] ') + c.green('Server license key authentication succeeded. Welcome!'),
      c.gray('[    c-scripting-core] ') + 'Started resource qb-core',
      c.gray('[    c-scripting-core] ') + 'Started resource oxmysql',
      c.gray('[  citizen-server-impl] ') + `Server started on port ${port}`,
    ];
  return [
    fmt(fl, 'INFO', 'Initializing engine'),
    fmt(fl, 'INFO', 'Loading configuration'),
    fmt(fl, 'INFO', 'Mounting content'),
    fmt(fl, 'INFO', 'Loading world save'),
    fmt(fl, 'INFO', `Server listening on 0.0.0.0:${port}`),
    fmt(fl, 'INFO', c.green('Server is ready for connections')),
  ];
}

function chatterLine(s: Server): string {
  const fl = flavor(s);
  const n = pick(NAMES);
  const r = Math.random();
  if (fl === 'minecraft') {
    if (r < 0.25) return fmt(fl, 'INFO', `${n} joined the game`);
    if (r < 0.4) return fmt(fl, 'INFO', `${n} left the game`);
    if (r < 0.75) return fmt(fl, 'INFO', `<${n}> ${pick(['anyone up for the nether?', 'gg', 'where is spawn', 'selling diamonds at /warp shop', 'lag?', 'brb', 'nice build!'])}`);
    if (r < 0.88) return fmt(fl, 'INFO', `${n} has made the advancement ${c.green(`[${pick(['Diamonds!', 'Hot Stuff', 'Monster Hunter', 'Into Fire'])}]`)}`);
    return fmt(fl, 'WARN', `Can't keep up! Is the server overloaded? Running ${1000 + Math.floor(Math.random() * 1500)}ms or ${20 + Math.floor(Math.random() * 30)} ticks behind`);
  }
  if (fl === 'cfx') {
    if (r < 0.35) return c.gray('[  citizen-server-impl] ') + `Player ${n} connected (license:${Math.random().toString(16).slice(2, 10)}…)`;
    if (r < 0.55) return c.gray('[  citizen-server-impl] ') + `${n} dropped (Exiting)`;
    if (r < 0.9) return fmt(fl, 'INFO', `${n} paid $${(Math.random() * 5000).toFixed(0)} at ${pick(['Legion Square', 'Pillbox', 'Mission Row PD', 'Vinewood'])}`);
    return fmt(fl, 'WARN', 'server thread hitch warning: timer interval of 212 milliseconds');
  }
  if (r < 0.4) return fmt(fl, 'INFO', `Player "${n}" connected`);
  if (r < 0.6) return fmt(fl, 'INFO', `Player "${n}" disconnected`);
  if (r < 0.9) return fmt(fl, 'INFO', `Autosave complete (${(Math.random() * 2).toFixed(2)}s)`);
  return fmt(fl, 'WARN', 'Tick took longer than expected');
}

function pushLine(id: string, line: string) {
  // Seed history first, so live chatter never replaces the backlog.
  if (!db.consoles[id]) consoleHistory(id);
  const buf = (db.consoles[id] ??= []);
  buf.push(line);
  if (buf.length > 1000) buf.splice(0, buf.length - 1000);
  emitServer(id, { type: 'console', line });
}

export function consoleHistory(id: string): string[] {
  const s = db.servers.find((x) => x.id === id);
  if (!s) return [];
  if (!db.consoles[id]) {
    const lines: string[] = [];
    if (s.status === 'running' || s.status === 'starting') {
      const chatter = s.status === 'running' ? 18 : 0;
      backdateMs = (chatter * 47 + 9) * 1000;
      for (const l of bootLines(s).slice(0, s.status === 'starting' ? 4 : undefined)) {
        lines.push(l);
        backdateMs = Math.max(0, backdateMs - 1000);
      }
      for (let i = 0; i < chatter; i++) {
        backdateMs = Math.max(0, (chatter - i) * 47_000 - Math.floor(Math.random() * 30_000));
        lines.push(chatterLine(s));
      }
      backdateMs = 0;
    } else if (s.status === 'crashed') {
      lines.push(...bootLines(s));
      lines.push(fmt(flavor(s), 'ERROR', 'Unhandled exception in plugin "ValheimPlus" (NullReferenceException)'));
      lines.push(fmt(flavor(s), 'ERROR', '  at ValheimPlus.GameConfiguration.Load()'));
      lines.push(c.red('[HostDeck] Process exited with code 139 (crashed).'));
      lines.push(c.yellow('[HostDeck] Crash-loop guard: 3 crashes in 5 minutes, auto-restart paused.'));
    } else if (s.status === 'sleeping') {
      lines.push(c.magenta('[HostDeck] No players for 10 minutes. Server is sleeping; it wakes when someone connects.'));
    } else if (s.status === 'stopped') {
      lines.push(c.gray('[HostDeck] Server is stopped.'));
    }
    db.consoles[id] = lines;
  }
  return db.consoles[id].slice(-200);
}

// ---------- status & power ----------
const timers = new Map<string, ReturnType<typeof setTimeout>[]>();
function clearTimers(id: string) {
  timers.get(id)?.forEach(clearTimeout);
  timers.delete(id);
}
function later(id: string, ms: number, fn: () => void) {
  const arr = timers.get(id) ?? [];
  arr.push(setTimeout(fn, ms));
  timers.set(id, arr);
}

function maxPlayers(s: Server) {
  return Number(s.variables.max_players) || 20;
}

export function setStatus(id: string, status: ServerStatus) {
  const s = db.servers.find((x) => x.id === id);
  if (!s) return;
  s.status = status;
  if (status === 'running' || status === 'starting') {
    s.stats ??= { cpu: 5, memoryMB: Math.round(s.limits.memoryMB * 0.25), players: 0, maxPlayers: maxPlayers(s), uptimeSec: 0 };
  } else {
    s.stats = null;
  }
  save();
  emitServer(id, { type: 'status', status });
  emitFeed({ type: 'server.status', id, status });
}

function start(s: Server) {
  clearTimers(s.id);
  if (s.status === 'sleeping') pushLine(s.id, c.magenta('[HostDeck] Waking up…'));
  pushLine(s.id, c.gray(`[HostDeck] Starting ${s.name} (memory limit ${s.limits.memoryMB} MB)…`));
  setStatus(s.id, 'starting');
  s.stats = { cpu: 40, memoryMB: Math.round(s.limits.memoryMB * 0.2), players: 0, maxPlayers: maxPlayers(s), uptimeSec: 0 };
  const lines = bootLines(s);
  lines.forEach((l, i) => later(s.id, 450 * (i + 1), () => pushLine(s.id, l)));
  later(s.id, 450 * (lines.length + 1), () => setStatus(s.id, 'running'));
}

function stop(s: Server, then?: () => void) {
  clearTimers(s.id);
  setStatus(s.id, 'stopping');
  const fl = flavor(s);
  const seq = fl === 'minecraft'
    ? ['Stopping the server', 'Stopping server', 'Saving players', 'Saving worlds', 'Saving chunks for level \'ServerLevel[world]\'/minecraft:overworld', 'ThreadedAnvilChunkStorage: All dimensions are saved']
    : ['Received shutdown signal', 'Saving world', 'Disconnecting players', 'Shutdown complete'];
  seq.forEach((m, i) => later(s.id, 350 * (i + 1), () => pushLine(s.id, fmt(fl, 'INFO', m))));
  later(s.id, 350 * (seq.length + 1), () => {
    pushLine(s.id, c.gray('[HostDeck] Process exited with code 0.'));
    setStatus(s.id, 'stopped');
    then?.();
  });
}

export function power(id: string, action: PowerAction) {
  const s = db.servers.find((x) => x.id === id);
  if (!s) return;
  switch (action) {
    case 'start':
      if (s.status === 'stopped' || s.status === 'crashed' || s.status === 'sleeping') start(s);
      break;
    case 'stop':
      if (s.status === 'running' || s.status === 'starting') stop(s);
      else if (s.status === 'sleeping') setStatus(id, 'stopped');
      break;
    case 'restart':
      pushLine(id, c.gray('[HostDeck] Restart requested.'));
      if (s.status === 'running' || s.status === 'starting') stop(s, () => start(s));
      else start(s);
      break;
    case 'kill':
      clearTimers(id);
      pushLine(id, c.red('[HostDeck] Process killed (SIGKILL).'));
      setStatus(id, 'stopped');
      break;
  }
}

export function command(id: string, cmd: string) {
  const s = db.servers.find((x) => x.id === id);
  if (!s) return;
  pushLine(id, c.cyan('> ') + cmd);
  if (s.status !== 'running') {
    later(id, 100, () => pushLine(id, c.yellow('[HostDeck] Server is not running; command not delivered.')));
    return;
  }
  const fl = flavor(s);
  const [head, ...rest] = cmd.trim().split(/\s+/);
  const arg = rest.join(' ');
  let reply: string;
  switch (head.toLowerCase().replace(/^\//, '')) {
    case 'list':
      reply = `There are ${s.stats?.players ?? 0} of a max of ${maxPlayers(s)} players online: ${NAMES.slice(0, Math.min(6, s.stats?.players ?? 0)).join(', ')}`;
      break;
    case 'say':
      reply = `[Server] ${arg}`;
      break;
    case 'help':
      reply = 'Available: list, say <msg>, save-all, tps, op <player>, kick <player>, stop';
      break;
    case 'tps':
      reply = `TPS from last 1m, 5m, 15m: ${c.green('20.0')}, ${c.green('19.98')}, ${c.green('19.97')}`;
      break;
    case 'save-all':
      reply = 'Saved the game';
      break;
    case 'op':
      reply = arg ? `Made ${arg} a server operator` : 'Usage: /op <player>';
      break;
    case 'kick':
      reply = arg ? `Kicked ${arg}: Kicked by an operator` : 'Usage: /kick <player>';
      break;
    case 'stop':
      power(id, 'stop');
      return;
    default:
      reply = fl === 'minecraft' ? c.red(`Unknown or incomplete command, see below for error`) + `\n${cmd}<--[HERE]` : `Unknown command: ${head}`;
  }
  later(id, 120, () => reply.split('\n').forEach((l) => pushLine(id, fmt(fl, 'INFO', l))));
}

// ---------- install ----------
export function install(id: string) {
  const s = db.servers.find((x) => x.id === id);
  if (!s) return;
  clearTimers(id);
  db.consoles[id] = [];
  setStatus(id, 'installing');
  const bp = blueprints.find((b) => b.id === s.blueprintId);
  const steps: [string, number][] = [
    [`Preparing ${bp?.name ?? 'server'} blueprint`, 0.03],
    ['Creating server directory and service user', 0.06],
    ...(bp?.category === 'minecraft'
      ? ([['Provisioning Java 21 (Temurin) into cache', 0.15], ['Java 21.0.5 ready', 0.22], ['Resolving latest Paper build', 0.28], ['Downloading server.jar (48.2 MB)', 0.35]] as [string, number][])
      : bp?.category === 'steam'
        ? ([['Updating SteamCMD', 0.12], ['Logging in to Steam anonymously', 0.18], ['Downloading app content (update state 0x61)', 0.3]] as [string, number][])
        : ([['Resolving recommended Cfx.re server build', 0.15], ['Downloading fx.tar.xz (92.4 MB)', 0.3]] as [string, number][])),
  ];
  for (let p = 0.4; p <= 0.8; p += 0.1) steps.push([`  ${Math.round(p * 100)}% downloaded`, p]);
  steps.push(['Verifying checksum', 0.84], ['Extracting files', 0.88]);
  for (const a of bp?.agreements ?? []) steps.push([`Writing agreement: ${a.id}`, 0.91]);
  for (const k of bp?.keys ?? []) steps.push([`Injecting key: ${k.id}`, 0.93]);
  steps.push(['Writing configuration files', 0.95], [`Opening firewall ports: ${s.ports.map((p) => `${p.port}/${p.protocol}`).join(', ')}`, 0.98], ['Install complete', 1]);

  steps.forEach(([line, progress], i) =>
    later(id, 700 * (i + 1), () => {
      const msg = progress === 1 ? c.green(`[HostDeck] ${line}`) : `[HostDeck] ${line}`;
      (db.consoles[id] ??= []).push(msg);
      emitServer(id, { type: 'install', line: msg, progress });
    }),
  );
  later(id, 700 * (steps.length + 1), () => setStatus(id, 'stopped'));
}

// ---------- ticker ----------
const walk = (v: number, lo: number, hi: number, step: number) => Math.min(hi, Math.max(lo, v + (Math.random() - 0.5) * 2 * step));

let tick = 0;
let started = false;
let sysCpu = 31;

export function systemInfo(): SystemInfo {
  const used = db.servers.reduce((a, s) => a + (s.stats?.memoryMB ?? 0), 0) + 3_900;
  return {
    version: '0.1.0-dev (mock)',
    os: 'Ubuntu 24.04.1 LTS',
    arch: 'amd64',
    hostname: 'eu-node-01',
    cpu: { model: 'AMD Ryzen 9 7950X 16-Core Processor', cores: 32, usage: sysCpu },
    memory: { totalMB: 65_536, usedMB: Math.min(65_536, used) },
    disk: { totalMB: 1_907_729, usedMB: 612_480 + db.servers.length * 4_000 },
    uptimeSec: Math.floor(performance.now() / 1000) + 12 * 86400 + 5 * 3600,
  };
}

export function startSim() {
  if (started) return;
  started = true;
  // Anything persisted mid-transition finishes it.
  for (const s of db.servers) {
    if (s.status === 'starting') later(s.id, 12_000, () => setStatus(s.id, 'running'));
    if (s.status === 'stopping') later(s.id, 2_000, () => setStatus(s.id, 'stopped'));
    if (s.status === 'installing') install(s.id);
  }
  setInterval(() => {
    tick++;
    for (const s of db.servers) {
      if (!s.stats || (s.status !== 'running' && s.status !== 'starting')) continue;
      const st: Stats = s.stats;
      st.uptimeSec += 1;
      if (tick % 2 !== 0) continue;
      const limitCpu = s.limits.cpuPercent || 800;
      st.cpu = Math.round(walk(st.cpu, 2, Math.min(95, limitCpu), s.status === 'starting' ? 15 : 6) * 10) / 10;
      st.memoryMB = Math.round(walk(st.memoryMB, s.limits.memoryMB * 0.15, s.limits.memoryMB * 0.92, s.limits.memoryMB * 0.01));
      st.maxPlayers = maxPlayers(s);
      if (s.status === 'running' && Math.random() < 0.35) st.players = Math.max(0, Math.min(st.maxPlayers, st.players + (Math.random() < 0.55 ? 1 : -1)));
      emitServer(s.id, { type: 'stats', stats: { ...st } });
      emitFeed({ type: 'server.stats', id: s.id, stats: { ...st } });
      if (s.status === 'running' && Math.random() < 0.3) pushLine(s.id, chatterLine(s));
    }
    if (tick % 5 === 0) {
      sysCpu = Math.round(walk(sysCpu, 8, 88, 7));
      emitFeed({ type: 'system', system: systemInfo() });
    }
    if (tick % 10 === 0) save();
  }, 1000);
}
