import { useQueryClient } from '@tanstack/react-query';
import { RotateCcw, Save, Trash } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router';
import { errorMessage } from '@/api/client';
import { serversApi } from '@/api/endpoints';
import { qk, useSystem, useUpdateServer } from '@/api/queries';
import type { BlueprintVariable, Server } from '@/api/types';
import { useBlueprintMap } from '@/features/blueprints';
import { Button } from '@/components/ui/Button';
import { Card, CardHeader } from '@/components/ui/Feedback';
import { Slider, Switch, TextField } from '@/components/ui/Field';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { formatMemory } from '@/lib/format';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';
import { VariableSelect } from '@/components/VariableSelect';

type Form = {
  name: string;
  variables: Record<string, string>;
  memoryMB: number;
  cpuPercent: number;
  diskMB: number;
  autoStart: boolean;
  autoRestart: boolean;
  sleepWhenEmptyMin: number;
};

const fromServer = (s: Server): Form => ({
  name: s.name,
  variables: { ...s.variables },
  memoryMB: s.limits.memoryMB,
  cpuPercent: s.limits.cpuPercent,
  diskMB: s.limits.diskMB,
  autoStart: s.autoStart,
  autoRestart: s.autoRestart,
  sleepWhenEmptyMin: s.sleepWhenEmptyMin,
});

export function SettingsTab({ server }: { server: Server }) {
  const user = useCurrentUser();
  const bp = useBlueprintMap().get(server.blueprintId);
  const system = useSystem().data;
  const update = useUpdateServer(server.id);
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [base, setBase] = useState(() => fromServer(server));
  const [form, setForm] = useState(base);

  const dirty = JSON.stringify(form) !== JSON.stringify(base);
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setForm((f) => ({ ...f, [k]: v }));
  const maxMem = Math.max(form.memoryMB, Math.floor((system?.memory.totalMB ?? 32_768) / 512) * 512);
  const maxCpu = Math.max(form.cpuPercent, (system?.cpu.cores ?? 8) * 100);
  const maxDisk = Math.max(form.diskMB, 512_000);
  const running = server.status === 'running' || server.status === 'starting';

  const varDefs = useMemo<BlueprintVariable[]>(() => {
    if (bp) return bp.variables;
    return Object.keys(server.variables).map((k) => ({ key: k, label: k, type: 'text' as const, default: '' }));
  }, [bp, server.variables]);

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!form.name.trim()) return;
    try {
      const updated = await update.mutateAsync({
        name: form.name.trim(),
        variables: form.variables,
        limits: { memoryMB: form.memoryMB, cpuPercent: form.cpuPercent, diskMB: form.diskMB },
        autoStart: form.autoStart,
        autoRestart: form.autoRestart,
        sleepWhenEmptyMin: form.sleepWhenEmptyMin,
      });
      const next = fromServer(updated);
      setBase(next);
      setForm(next);
      const restartNeeded = running && (JSON.stringify(form.variables) !== JSON.stringify(base.variables) || form.memoryMB !== base.memoryMB || form.cpuPercent !== base.cpuPercent);
      toast.success(t('Settings saved'), restartNeeded ? t('Restart the server to apply variable and limit changes.') : undefined);
    } catch {
      /* toast from mutation defaults */
    }
  };

  const reinstall = async () => {
    const ok = await confirm({
      title: t('Reinstall {name}?', { name: server.name }),
      description: t('Runs the blueprint install again. Game files are re-downloaded; worlds and configs listed by the blueprint are preserved. Make a backup first to be safe.'),
      confirmLabel: t('Reinstall'),
      danger: true,
    });
    if (!ok) return;
    try {
      await serversApi.reinstall(server.id);
      toast.success(t('Reinstall started'));
      navigate(`/servers/${server.id}/console`);
    } catch (err) {
      toast.error(t('Could not reinstall'), errorMessage(err));
    }
  };

  const remove = async () => {
    const ok = await confirm({
      title: t('Delete {name}?', { name: server.name }),
      description: t('The server is stopped and its folder, backups and schedules are deleted from this machine. This can’t be undone.'),
      confirmLabel: t('Delete server'),
      danger: true,
      typeToConfirm: server.name,
    });
    if (!ok) return;
    try {
      await serversApi.remove(server.id);
      qc.setQueryData<Server[]>(qk.servers, (l) => l?.filter((s) => s.id !== server.id));
      qc.removeQueries({ queryKey: qk.server(server.id) });
      toast.success(t('{name} deleted', { name: server.name }));
      navigate('/servers', { replace: true });
    } catch (err) {
      toast.error(t('Could not delete server'), errorMessage(err));
    }
  };

  const cpuLabel = (v: number) => (v === 0 ? t('Unlimited') : t('{n} cores', { n: (v / 100).toFixed(v % 100 ? 1 : 0) }));

  return (
    <form onSubmit={save} className="space-y-4">
      <Card>
        <CardHeader title={t('General')} />
        <div className="grid gap-4 p-5 sm:grid-cols-2">
          <TextField label={t('Server name')} value={form.name} onChange={(e) => set('name', e.target.value)} required maxLength={64} error={!form.name.trim() ? t('Required') : undefined} />
          <TextField label={t('Game')} value={server.game} readOnly disabled hint={t('Blueprint: {id}', { id: server.blueprintId })} />
        </div>
      </Card>

      {varDefs.length > 0 && (
        <Card>
          <CardHeader title={t('Game settings')} description={t('Changes are written to the game’s config files on the next start.')} />
          <div className="grid gap-4 p-5 sm:grid-cols-2">
            {varDefs.map((v) => {
              const val = form.variables[v.key] ?? v.default;
              const setV = (x: string) => set('variables', { ...form.variables, [v.key]: x });
              if (v.type === 'boolean')
                return (
                  <div key={v.key} className="rounded-lg border border-line bg-[#0f1117] px-3.5 py-3 sm:col-span-2">
                    <Switch checked={val === 'true'} onChange={(c) => setV(String(c))} label={v.label} description={v.description} />
                  </div>
                );
              if (v.type === 'select')
                return <VariableSelect key={v.key} blueprintId={server.blueprintId} variable={v} value={val} onChange={setV} />;
              return (
                <TextField
                  key={v.key}
                  label={v.label}
                  hint={v.description}
                  value={val}
                  inputMode={v.type === 'number' ? 'numeric' : undefined}
                  onChange={(e) => setV(v.type === 'number' ? e.target.value.replace(/[^\d]/g, '') : e.target.value)}
                />
              );
            })}
          </div>
        </Card>
      )}

      <Card>
        <CardHeader title={t('Resource limits')} description={t('Enforced with cgroups (Linux) or Job Objects (Windows).')} />
        <div className="grid gap-6 p-5 md:grid-cols-3">
          <Slider label={t('Memory')} value={form.memoryMB} min={512} max={maxMem} step={256} onChange={(v) => set('memoryMB', v)} format={formatMemory} recommended={bp?.requirements.recommendedMemoryMB} minimum={bp?.requirements.minMemoryMB} />
          <Slider label={t('CPU')} value={form.cpuPercent} min={0} max={maxCpu} step={50} onChange={(v) => set('cpuPercent', v)} format={cpuLabel} hint={t('0 = no limit')} />
          <Slider label={t('Disk')} value={form.diskMB} min={1_024} max={maxDisk} step={1_024} onChange={(v) => set('diskMB', v)} format={formatMemory} />
        </div>
      </Card>

      <Card>
        <CardHeader title={t('Automation')} />
        <div className="divide-y divide-line">
          <div className="p-5">
            <Switch checked={form.autoStart} onChange={(v) => set('autoStart', v)} label={t('Start on boot')} description={t('Start this server when HostDeck starts (e.g. after a reboot).')} />
          </div>
          <div className="p-5">
            <Switch checked={form.autoRestart} onChange={(v) => set('autoRestart', v)} label={t('Restart after a crash')} description={t('A crash-loop guard pauses this after repeated crashes in a short time.')} />
          </div>
          <div className="p-5">
            <Switch
              checked={form.sleepWhenEmptyMin > 0}
              onChange={(v) => set('sleepWhenEmptyMin', v ? 15 : 0)}
              label={t('Sleep when empty')}
              description={t('Stop the game process when nobody is online, and wake it when a player connects. Saves CPU and RAM.')}
            />
            {form.sleepWhenEmptyMin > 0 && (
              <div className="mt-4 max-w-md">
                <Slider label={t('Sleep after')} value={form.sleepWhenEmptyMin} min={5} max={120} step={5} onChange={(v) => set('sleepWhenEmptyMin', v)} format={(v) => t('{n} min', { n: v })} hint={t('How long the server waits with nobody online before it sleeps.')} />
              </div>
            )}
          </div>
        </div>
      </Card>

      {isAdmin(user) && (
        <Card className="border-[#3a1a1e]">
          <CardHeader title={<span className="text-crashed">{t('Danger zone')}</span>} />
          <div className="divide-y divide-line">
            <div className="flex flex-wrap items-center justify-between gap-3 p-5">
              <div>
                <div className="font-medium">{t('Reinstall server')}</div>
                <p className="mt-0.5 text-[13px] text-muted">{t('Re-run the install steps. The server must be stopped.')}</p>
              </div>
              <Button variant="warning" icon={<RotateCcw className="size-4" />} onClick={reinstall} disabled={running}>
                {t('Reinstall')}
              </Button>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-3 p-5">
              <div>
                <div className="font-medium">{t('Delete server')}</div>
                <p className="mt-0.5 text-[13px] text-muted">{t('Permanently remove the server, its files, backups and schedules.')}</p>
              </div>
              <Button variant="danger" icon={<Trash className="size-4" />} onClick={remove}>
                {t('Delete server')}
              </Button>
            </div>
          </div>
        </Card>
      )}

      {dirty && (
        <div className="sticky bottom-3 z-30 animate-slide-up rounded-xl border border-accent-line bg-[#15172a]/95 px-4 py-3 shadow-[0_16px_40px_-12px_rgba(0,0,0,.8)] backdrop-blur">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <span className="text-sm text-muted">{t('You have unsaved changes.')}</span>
            <div className="flex gap-2">
              <Button variant="ghost" onClick={() => setForm(base)}>
                {t('Discard')}
              </Button>
              <Button type="submit" variant="primary" icon={<Save className="size-4" />} loading={update.isPending}>
                {t('Save changes')}
              </Button>
            </div>
          </div>
        </div>
      )}
    </form>
  );
}
