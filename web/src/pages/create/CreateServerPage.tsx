import { useMutation, useQueryClient } from '@tanstack/react-query';
import { clsx } from 'clsx';
import { ArrowLeft, Check, CircleCheck, ExternalLink, Info, KeyRound, Search, ShieldCheck, TriangleExclamationPoint } from 'lucide-react';
import { useMemo, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router';
import { errorMessage } from '@/api/client';
import { serversApi } from '@/api/endpoints';
import { qk, useBlueprints, useKeys, useSystem } from '@/api/queries';
import type { Blueprint, BlueprintKey, Server, StoredKey } from '@/api/types';
import { GameBanner, GameIcon } from '@/components/GameIcon';
import { Button } from '@/components/ui/Button';
import { ErrorState, Skeleton } from '@/components/ui/Feedback';
import { Checkbox, Slider, Switch, TextField } from '@/components/ui/Field';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { formatMemory } from '@/lib/format';
import { InstallProgress } from './InstallProgress';
import { VariableSelect } from '@/components/VariableSelect';

const CATEGORIES = () => [
  { id: 'all', label: t('All games') },
  { id: 'minecraft', label: t('Minecraft') },
  { id: 'cfx', label: t('Cfx.re') },
  { id: 'steam', label: t('Steam') },
  { id: 'other', label: t('Other') },
];

const recommendedDiskMB = (bp: Blueprint) =>
  bp.category === 'minecraft' ? 20_480 : bp.category === 'cfx' ? 30_720 : bp.requirements.recommendedMemoryMB >= 12_288 ? 61_440 : 40_960;

const recommendedCpu = (bp: Blueprint) => (bp.requirements.recommendedMemoryMB >= 8192 ? 400 : 200);

function defaultName(bp: Blueprint, existing: string[]) {
  const base = t('My {game} server', { game: bp.name.replace(/\s*\(.*\)\s*/, '') });
  if (!existing.includes(base)) return base;
  let i = 2;
  while (existing.includes(`${base} ${i}`)) i++;
  return `${base} ${i}`;
}

function keyValid(k: BlueprintKey, v: string) {
  if (!v) return false;
  if (!k.pattern) return true;
  try {
    return new RegExp(k.pattern).test(v);
  } catch {
    return true;
  }
}

export default function CreateServerPage() {
  const user = useCurrentUser();
  const blueprints = useBlueprints();
  const system = useSystem().data;
  const [created, setCreated] = useState<Server | null>(null);

  if (!isAdmin(user)) {
    return (
      <div className="card p-10 text-center text-sm text-muted">
        {t('Only owners and admins can create servers.')}{' '}
        <Link to="/" className="text-accent-text">
          {t('Back to dashboard')}
        </Link>
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-[1180px] space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <Link to="/servers" className="inline-flex items-center gap-1.5 text-[13px] text-accent-text hover:text-white">
            <ArrowLeft className="size-3.5" aria-hidden />
            {t('Back to servers')}
          </Link>
          <h1 className="mt-2 text-[22px] font-bold tracking-[-0.4px] sm:text-[26px]">{created ? t('New server: {name}', { name: created.name }) : t('Create a server')}</h1>
        </div>
      </header>
      {created ? (
        <InstallProgress server={created} />
      ) : blueprints.isPending ? (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(160px,1fr))] gap-2.5">
          {Array.from({ length: 12 }, (_, i) => (
            <Skeleton key={i} className="h-[86px] rounded-card" />
          ))}
        </div>
      ) : blueprints.error ? (
        <div className="card">
          <ErrorState error={blueprints.error} onRetry={() => void blueprints.refetch()} title={t("Couldn't load games")} />
        </div>
      ) : (
        <Wizard blueprints={blueprints.data} hostOs={system?.os} totalMemoryMB={system?.memory.totalMB} cores={system?.cpu.cores} diskFreeMB={system ? system.disk.totalMB - system.disk.usedMB : undefined} onCreated={setCreated} />
      )}
    </div>
  );
}

function Wizard({
  blueprints,
  hostOs,
  totalMemoryMB,
  cores,
  diskFreeMB,
  onCreated,
}: {
  blueprints: Blueprint[];
  hostOs?: string;
  totalMemoryMB?: number;
  cores?: number;
  diskFreeMB?: number;
  onCreated: (s: Server) => void;
}) {
  const [category, setCategory] = useState('all');
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState<Blueprint | null>(null);
  const configRef = useRef<HTMLDivElement>(null);
  const hostIsWindows = /windows/i.test(hostOs ?? '');

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return blueprints.filter(
      (b) => (category === 'all' || b.category === category) && (!q || b.name.toLowerCase().includes(q) || b.description.toLowerCase().includes(q) || b.id.includes(q)),
    );
  }, [blueprints, category, query]);

  const counts = useMemo(() => {
    const c: Record<string, number> = { all: blueprints.length };
    for (const b of blueprints) c[b.category] = (c[b.category] ?? 0) + 1;
    return c;
  }, [blueprints]);

  const supported = (b: Blueprint) => !hostOs || b.os.includes(hostIsWindows ? 'windows' : 'linux');

  const pick = (b: Blueprint) => {
    setSelected(b);
    requestAnimationFrame(() => configRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' }));
  };

  return (
    <>
      <Steps current={selected ? 2 : 1} />
      <section aria-labelledby="step-game" className="space-y-3.5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 id="step-game" className="font-semibold">
            1. {t('Choose a game')}
          </h2>
          <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
            <label className="flex h-10 min-w-0 flex-1 items-center gap-2 rounded-control border border-border bg-surface px-3 focus-within:border-accent focus-within:ring-2 focus-within:ring-accent/30 sm:w-64 sm:flex-none">
              <Search className="size-4 text-faint" aria-hidden />
              <span className="sr-only">{t('Search games')}</span>
              <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('Search games')} className="h-full min-w-0 flex-1 bg-transparent text-sm outline-none" />
            </label>
          </div>
        </div>
        <div role="tablist" aria-label={t('Game categories')} className="-mx-1 flex gap-1 overflow-x-auto px-1 pb-1 [scrollbar-width:none]">
          {CATEGORIES().map((c) => (
            <button
              key={c.id}
              role="tab"
              aria-selected={category === c.id}
              onClick={() => setCategory(c.id)}
              className={clsx(
                'flex h-9 shrink-0 items-center gap-1.5 rounded-full border px-3.5 text-[13px] font-medium transition-colors',
                category === c.id ? 'border-accent-line bg-accent-soft text-[#c9c2fb]' : 'border-line bg-surface text-muted hover:text-text',
              )}
            >
              {c.label}
              <span className="text-[11px] text-faint tabular-nums">{counts[c.id] ?? 0}</span>
            </button>
          ))}
        </div>
        {shown.length === 0 ? (
          <div className="card px-6 py-10 text-center text-sm text-muted">{t('No games match “{q}”.', { q: query })}</div>
        ) : (
          <div role="radiogroup" aria-label={t('Game')} className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,200px),1fr))] gap-2.5">
            {shown.map((b) => {
              const active = selected?.id === b.id;
              const ok = supported(b);
              return (
                <button
                  key={b.id}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  disabled={!ok}
                  onClick={() => pick(b)}
                  title={ok ? b.description : t('Not available on {os}', { os: hostOs ?? '' })}
                  className={clsx(
                    'relative flex flex-col overflow-hidden rounded-card border text-left transition-[border-color,background-color] disabled:cursor-not-allowed disabled:opacity-45',
                    active ? 'border-accent bg-accent-soft shadow-[0_0_0_1px_var(--color-accent)]' : 'border-line bg-surface hover:border-[#323846] hover:bg-[#151922]',
                  )}
                >
                  <GameBanner icon={b.icon} name={b.name} image={b.image} imageFit={b.imageFit} className="border-b border-line" />
                  <span className="min-w-0 p-3">
                    <span className="block text-[13.5px] leading-snug font-semibold">{b.name}</span>
                    <span className="mt-0.5 line-clamp-2 block text-xs text-muted">{ok ? b.description : t('Windows hosts only')}</span>
                  </span>
                  {active && (
                    <span className="absolute top-2 right-2 flex size-6 items-center justify-center rounded-full bg-accent text-white shadow-[0_0_0_3px_rgba(0,0,0,.35)]">
                      <Check className="size-3" strokeWidth={3} aria-hidden />
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        )}
      </section>
      <div ref={configRef} className="scroll-mt-24">
        {selected && (
          <Configure
            key={selected.id}
            bp={selected}
            totalMemoryMB={totalMemoryMB}
            cores={cores}
            diskFreeMB={diskFreeMB}
            onCreated={onCreated}
          />
        )}
      </div>
    </>
  );
}

function Steps({ current, done }: { current: number; done?: boolean }) {
  const steps = [t('Game'), t('Settings & keys'), t('Resources')];
  return (
    <ol className="flex flex-wrap gap-2" aria-label={t('Progress')}>
      {steps.map((s, i) => {
        const n = i + 1;
        const state = done || n < current ? 'done' : n === current || (current === 2 && n === 3) ? 'active' : 'todo';
        return (
          <li
            key={s}
            aria-current={n === current ? 'step' : undefined}
            className={clsx(
              'flex items-center gap-2 rounded-full border px-3.5 py-1.5 text-[13px]',
              state === 'todo' ? 'border-line bg-surface text-muted' : 'border-accent-line bg-accent-soft text-[#c9c2fb]',
            )}
          >
            <span className={clsx('flex size-5 items-center justify-center rounded-full text-[11px] font-bold', state === 'done' ? 'bg-accent text-white' : 'bg-white/5')}>
              {state === 'done' ? <Check className="size-3" strokeWidth={3} aria-hidden /> : n}
            </span>
            {s}
          </li>
        );
      })}
    </ol>
  );
}

function KeyInput({
  k,
  stored,
  value,
  onChange,
  override,
  setOverride,
  showErrors,
}: {
  k: BlueprintKey;
  stored?: StoredKey;
  value: string;
  onChange: (v: string) => void;
  override: boolean;
  setOverride: (v: boolean) => void;
  showErrors: boolean;
}) {
  const usingStored = !!stored?.set && !override;
  const valid = keyValid(k, value.trim());
  let status: { tone: 'ok' | 'bad' | 'muted'; text: string } = { tone: 'muted', text: k.required ? t('Paste your key to continue.') : t('Optional. You can add it later in Settings → Keys.') };
  if (value && valid) status = { tone: 'ok', text: t('Key format looks right') };
  else if (value) status = { tone: 'bad', text: k.placeholder ? t('Doesn’t match the expected format ({p})', { p: k.placeholder }) : t('Doesn’t match the expected format') };
  else if (showErrors && k.required) status = { tone: 'bad', text: t('This key is required.') };

  return (
    <div className="rounded-xl border border-border bg-[#0f1117] p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2 font-semibold">
            <KeyRound className="size-4 text-accent-text" aria-hidden />
            {k.label}
            <span className={clsx('text-xs font-medium', k.required ? 'text-crashed' : 'text-muted')}>{k.required ? t('Required') : t('Optional')}</span>
          </div>
          {k.description && <p className="mt-1 text-[13px] text-muted">{k.description}</p>}
        </div>
        <a href={k.url} target="_blank" rel="noopener noreferrer" className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-control border border-border px-3 text-[13px] text-accent-text hover:border-accent-line hover:bg-accent-soft hover:text-white">
          {t('Get it here')}
          <ExternalLink className="size-3.5" aria-hidden />
          <span className="sr-only">{t('(opens in a new tab)')}</span>
        </a>
      </div>
      {usingStored ? (
        <div className="mt-3 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[#1F5A36] bg-[#0c1f14] px-3.5 py-2.5">
          <span className="flex items-center gap-2 text-[13px] text-running">
            <CircleCheck className="size-4" aria-hidden />
            {t('Using your saved key')} <span className="font-mono text-[12px] text-[#9be7b6]">{stored!.masked}</span>
          </span>
          <button type="button" onClick={() => setOverride(true)} className="text-[13px] font-medium text-accent-text hover:text-white">
            {t('Use a different key')}
          </button>
        </div>
      ) : (
        <div className="mt-3">
          <TextField
            aria-label={k.label}
            value={value}
            onChange={(e) => onChange(e.target.value.trim())}
            placeholder={k.placeholder}
            mono
            spellCheck={false}
            autoComplete="off"
            autoFocus={override}
            error={status.tone === 'bad' ? status.text : undefined}
            hint={status.tone !== 'bad' ? <span className={status.tone === 'ok' ? 'text-running' : undefined}>{status.tone === 'ok' && '✓ '}{status.text}</span> : undefined}
          />
          {stored?.set && (
            <button type="button" onClick={() => { setOverride(false); onChange(''); }} className="mt-2 text-[13px] font-medium text-accent-text hover:text-white">
              {t('Use saved key {m} instead', { m: stored.masked })}
            </button>
          )}
          <p className="mt-2 text-xs text-faint">{t('Saved encrypted on this machine and reused for future servers.')}</p>
        </div>
      )}
    </div>
  );
}

function Configure({
  bp,
  totalMemoryMB,
  cores,
  diskFreeMB,
  onCreated,
}: {
  bp: Blueprint;
  totalMemoryMB?: number;
  cores?: number;
  diskFreeMB?: number;
  onCreated: (s: Server) => void;
}) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const keysQ = useKeys();
  const existingNames = (qc.getQueryData<Server[]>(qk.servers) ?? []).map((s) => s.name);
  const maxMem = Math.max(2048, Math.floor((totalMemoryMB ?? 32_768) / 512) * 512);
  const maxCpu = Math.max(100, (cores ?? 8) * 100);
  const maxDisk = Math.max(10_240, Math.min(diskFreeMB ?? 512_000, 1_024_000));

  const [name, setName] = useState(() => defaultName(bp, existingNames));
  const [vars, setVars] = useState<Record<string, string>>(() => Object.fromEntries(bp.variables.map((v) => [v.key, v.default])));
  const [agreements, setAgreements] = useState<Record<string, boolean>>({});
  const [keys, setKeys] = useState<Record<string, string>>({});
  const [overrides, setOverrides] = useState<Record<string, boolean>>({});
  const [memory, setMemory] = useState(() => Math.min(bp.requirements.recommendedMemoryMB, maxMem));
  const [cpu, setCpu] = useState(() => Math.min(recommendedCpu(bp), maxCpu));
  const [disk, setDisk] = useState(() => Math.min(recommendedDiskMB(bp), maxDisk));
  const [showErrors, setShowErrors] = useState(false);

  const storedMap = useMemo(() => new Map((keysQ.data ?? []).map((k) => [k.id, k])), [keysQ.data]);

  // Requirement checklist drives the Create button.
  const missing: string[] = [];
  if (!name.trim()) missing.push(t('Server name'));
  for (const v of bp.variables) if (v.required && !vars[v.key]?.trim()) missing.push(v.label);
  for (const a of bp.agreements) if (a.required && !agreements[a.id]) missing.push(a.label.replace(/^I accept /i, ''));
  for (const k of bp.keys) {
    const stored = storedMap.get(k.id);
    const val = keys[k.id]?.trim() ?? '';
    const useStored = stored?.set && !overrides[k.id];
    if (useStored) continue;
    if (val && !keyValid(k, val)) missing.push(t('{label} (wrong format)', { label: k.label }));
    else if (k.required && !val) missing.push(k.label);
  }
  const ready = missing.length === 0;

  const create = useMutation({
    mutationFn: () =>
      serversApi.create({
        name: name.trim(),
        blueprintId: bp.id,
        variables: vars,
        agreements: Object.fromEntries(bp.agreements.map((a) => [a.id, !!agreements[a.id]])),
        keys: Object.fromEntries(
          bp.keys.filter((k) => keys[k.id]?.trim() && (overrides[k.id] || !storedMap.get(k.id)?.set)).map((k) => [k.id, keys[k.id].trim()]),
        ),
        limits: { memoryMB: memory, cpuPercent: cpu, diskMB: disk },
      }),
    onSuccess: (server) => {
      qc.setQueryData<Server[]>(qk.servers, (list) => (list ? [...list, server] : [server]));
      void qc.invalidateQueries({ queryKey: qk.keys });
      onCreated(server);
      window.scrollTo({ top: 0, behavior: 'smooth' });
    },
    onError: () => {},
  });

  const cpuLabel = (v: number) => (v === 0 ? t('Unlimited') : v % 100 === 0 ? t.plural(v / 100, '{n} core', '{n} cores') : t('{n} cores', { n: (v / 100).toFixed(1) }));
  const belowMin = memory < bp.requirements.minMemoryMB;

  return (
    <form
      className="grid animate-slide-up items-start gap-4 xl:grid-cols-[minmax(0,1fr)_360px]"
      onSubmit={(e) => {
        e.preventDefault();
        setShowErrors(true);
        if (ready) create.mutate();
      }}
      noValidate
    >
      <section aria-labelledby="step-settings" className="card space-y-6 p-5 sm:p-6">
        <div className="flex items-start gap-3.5">
          <GameIcon icon={bp.icon} image={bp.image} imageFit={bp.imageFit} name={bp.name} size={44} />
          <div className="min-w-0">
            <h2 id="step-settings" className="text-base font-semibold">
              2. {t('Settings, keys & agreements')}
            </h2>
            <p className="mt-0.5 text-[13px] text-muted">{t('HostDeck writes these into the right files for you. No manual editing.')}</p>
          </div>
        </div>

        {bp.variables.length > 0 && (
          <fieldset className="space-y-4">
            <legend className="mb-3 text-xs font-semibold tracking-wide text-faint uppercase">{t('Game settings')}</legend>
            <div className="grid gap-4 sm:grid-cols-2">
              {bp.variables.map((v) => {
                const err = showErrors && v.required && !vars[v.key]?.trim() ? t('Required') : undefined;
                const set = (val: string) => setVars((p) => ({ ...p, [v.key]: val }));
                if (v.type === 'boolean')
                  return (
                    <div key={v.key} className="rounded-lg border border-line bg-[#0f1117] px-3.5 py-3 sm:col-span-2">
                      <Switch checked={vars[v.key] === 'true'} onChange={(c) => set(String(c))} label={v.label} description={v.description} />
                    </div>
                  );
                if (v.type === 'select')
                  return (
                    <VariableSelect key={v.key} blueprintId={bp.id} variable={v} value={vars[v.key]} onChange={set} />
                  );
                return (
                  <TextField
                    key={v.key}
                    label={v.label}
                    hint={v.description}
                    error={err}
                    value={vars[v.key] ?? ''}
                    onChange={(e) => set(v.type === 'number' ? e.target.value.replace(/[^\d]/g, '') : e.target.value)}
                    inputMode={v.type === 'number' ? 'numeric' : undefined}
                    required={v.required}
                  />
                );
              })}
            </div>
          </fieldset>
        )}

        {bp.agreements.length > 0 && (
          <fieldset className="space-y-3">
            <legend className="mb-3 text-xs font-semibold tracking-wide text-faint uppercase">{t('Agreements')}</legend>
            {bp.agreements.map((a) => (
              <div
                key={a.id}
                className={clsx(
                  'flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-[#0f1117] px-4 py-3',
                  showErrors && a.required && !agreements[a.id] ? 'border-crashed/60' : 'border-border',
                )}
              >
                <Checkbox
                  checked={!!agreements[a.id]}
                  onChange={(c) => setAgreements((p) => ({ ...p, [a.id]: c }))}
                  label={
                    <>
                      {a.label} {a.required && <span className="ml-1 text-xs text-crashed">{t('Required')}</span>}
                    </>
                  }
                />
                <a href={a.url} target="_blank" rel="noopener noreferrer" className="inline-flex h-9 items-center gap-1.5 rounded-control border border-border px-3 text-[13px] text-accent-text hover:border-accent-line hover:bg-accent-soft hover:text-white">
                  {t('Read')}
                  <ExternalLink className="size-3.5" aria-hidden />
                  <span className="sr-only">{t('{label} (opens in a new tab)', { label: a.label })}</span>
                </a>
              </div>
            ))}
          </fieldset>
        )}

        {bp.keys.length > 0 && (
          <fieldset className="space-y-3">
            <legend className="mb-3 text-xs font-semibold tracking-wide text-faint uppercase">{t('Keys & accounts')}</legend>
            {keysQ.isPending ? (
              <Skeleton className="h-28 w-full rounded-xl" />
            ) : (
              bp.keys.map((k) => (
                <KeyInput
                  key={k.id}
                  k={k}
                  stored={storedMap.get(k.id)}
                  value={keys[k.id] ?? ''}
                  onChange={(v) => setKeys((p) => ({ ...p, [k.id]: v }))}
                  override={!!overrides[k.id]}
                  setOverride={(v) => setOverrides((p) => ({ ...p, [k.id]: v }))}
                  showErrors={showErrors}
                />
              ))
            )}
          </fieldset>
        )}

        {bp.variables.length === 0 && bp.agreements.length === 0 && bp.keys.length === 0 && (
          <p className="flex items-center gap-2 rounded-lg border border-line bg-[#0f1117] px-4 py-3 text-[13px] text-muted">
            <ShieldCheck className="size-4 text-running" aria-hidden />
            {t('Nothing to fill in for this game. Pick resources and create it.')}
          </p>
        )}
      </section>

      <aside aria-labelledby="step-resources" className="card space-y-5 p-5 sm:p-6 xl:sticky xl:top-24">
        <h2 id="step-resources" className="text-base font-semibold">
          3. {t('Resources')}
        </h2>
        <TextField label={t('Server name')} value={name} onChange={(e) => setName(e.target.value)} maxLength={64} required error={showErrors && !name.trim() ? t('Required') : undefined} />
        <Slider
          label={t('Memory')}
          value={memory}
          min={512}
          max={maxMem}
          step={256}
          onChange={setMemory}
          format={formatMemory}
          recommended={bp.requirements.recommendedMemoryMB}
          minimum={bp.requirements.minMemoryMB}
          hint={
            belowMin ? (
              <span className="text-starting">{t('Below the {min} minimum. The server may not start.', { min: formatMemory(bp.requirements.minMemoryMB) })}</span>
            ) : (
              t('Recommended {rec} · minimum {min}', { rec: formatMemory(bp.requirements.recommendedMemoryMB), min: formatMemory(bp.requirements.minMemoryMB) })
            )
          }
        />
        <Slider label={t('CPU')} value={cpu} min={0} max={maxCpu} step={50} onChange={setCpu} format={cpuLabel} recommended={recommendedCpu(bp)} hint={t('0 = no limit. 100% equals one core.')} />
        <Slider label={t('Disk')} value={disk} min={5_120} max={maxDisk} step={1_024} onChange={setDisk} format={formatMemory} recommended={recommendedDiskMB(bp)} />

        <div className="rounded-lg border border-accent-line bg-accent-soft px-3.5 py-3 text-[13px] text-[#c9c2fb]">
          <div className="flex items-start gap-2">
            <Info className="mt-0.5 size-4 shrink-0" aria-hidden />
            <div>
              {t('Ports')}:{' '}
              {bp.ports.map((p, i) => (
                <span key={p.name}>
                  {i > 0 && ', '}
                  <span className="font-mono text-[12px] text-white">
                    {p.default}/{p.protocol}
                  </span>{' '}
                  <span className="text-[#a99ff7]">({p.name})</span>
                </span>
              ))}
              <div className="mt-1 text-xs text-[#a99ff7]">{t('The next free port is used if one is taken.')}</div>
            </div>
          </div>
        </div>

        {!ready && (
          <div className="rounded-lg border border-[#4A3B10] bg-[#1A1608] px-3.5 py-3 text-[13px]" aria-live="polite">
            <div className="flex items-center gap-2 font-medium text-starting">
              <TriangleExclamationPoint className="size-4" aria-hidden />
              {t('Still needed')}
            </div>
            <ul className="mt-1.5 space-y-0.5 pl-6 text-[#d9c78f]">
              {missing.slice(0, 5).map((m) => (
                <li key={m} className="list-disc">
                  {m}
                </li>
              ))}
              {missing.length > 5 && <li className="list-none text-xs">{t('and {n} more', { n: missing.length - 5 })}</li>}
            </ul>
          </div>
        )}
        {create.error && (
          <p role="alert" className="rounded-lg border border-[#5A1F24] bg-[#2A0F12] px-3 py-2.5 text-[13px] text-crashed">
            {errorMessage(create.error)}
          </p>
        )}
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!ready} loading={create.isPending}>
          {ready ? t('Create server') : t('Complete the required items')}
        </Button>
        <Button variant="ghost" className="w-full" onClick={() => navigate('/servers')}>
          {t('Cancel')}
        </Button>
      </aside>
    </form>
  );
}
