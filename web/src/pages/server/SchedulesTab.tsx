import { useMutation, useQueryClient } from '@tanstack/react-query';
import { clsx } from 'clsx';
import { ArrowDown, ArrowUp, CalendarClock, Clock, EllipsisVertical, Pencil, Plus, Trash, X } from 'lucide-react';
import { useState } from 'react';
import { errorMessage } from '@/api/client';
import { schedulesApi, type ScheduleBody } from '@/api/endpoints';
import { qk, useSchedules } from '@/api/queries';
import type { Schedule, ScheduleAction, ScheduleActionType, Server } from '@/api/types';
import { Button, IconButton } from '@/components/ui/Button';
import { Dialog } from '@/components/ui/Dialog';
import { Badge, CardHeader, EmptyState, ErrorState, Skeleton } from '@/components/ui/Feedback';
import { SelectField, Switch, TextField } from '@/components/ui/Field';
import { Menu } from '@/components/ui/Menu';
import { t } from '@/i18n';
import { cronPresets, describeCron, validateCron } from '@/lib/cron';
import { formatDateTime, timeAgo } from '@/lib/format';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';

const actionLabel = (a: ScheduleAction) => {
  switch (a.type) {
    case 'command':
      return t('Run “{cmd}”', { cmd: a.payload ?? '' });
    case 'restart':
      return t('Restart');
    case 'backup':
      return t('Back up');
    case 'start':
      return t('Start');
    case 'stop':
      return t('Stop');
  }
};

const ACTION_TYPES = (): { value: ScheduleActionType; label: string }[] => [
  { value: 'command', label: t('Run command') },
  { value: 'backup', label: t('Create backup') },
  { value: 'restart', label: t('Restart server') },
  { value: 'start', label: t('Start server') },
  { value: 'stop', label: t('Stop server') },
];

export function SchedulesTab({ server }: { server: Server }) {
  const schedules = useSchedules(server.id);
  const qc = useQueryClient();
  const [editing, setEditing] = useState<Schedule | 'new' | null>(null);
  const list = schedules.data ?? [];

  const toggle = useMutation({
    mutationFn: (s: Schedule) => schedulesApi.update(server.id, s.id, { enabled: !s.enabled }),
    onMutate: (s) => qc.setQueryData<Schedule[]>(qk.schedules(server.id), (l) => l?.map((x) => (x.id === s.id ? { ...x, enabled: !s.enabled } : x))),
    onSuccess: (updated) => qc.setQueryData<Schedule[]>(qk.schedules(server.id), (l) => l?.map((x) => (x.id === updated.id ? updated : x))),
    onError: (e) => {
      toast.error(t('Could not update schedule'), errorMessage(e));
      void qc.invalidateQueries({ queryKey: qk.schedules(server.id) });
    },
  });

  const remove = async (s: Schedule) => {
    if (!(await confirm({ title: t('Delete “{name}”?', { name: s.name }), description: t('The schedule stops running. Past backups it created are kept.'), confirmLabel: t('Delete schedule'), danger: true }))) return;
    try {
      await schedulesApi.remove(server.id, s.id);
      qc.setQueryData<Schedule[]>(qk.schedules(server.id), (l) => l?.filter((x) => x.id !== s.id));
      toast.success(t('Schedule deleted'));
    } catch (e) {
      toast.error(t('Could not delete schedule'), errorMessage(e));
    }
  };

  return (
    <section className="card overflow-hidden" aria-label={t('Schedules')}>
      <CardHeader
        title={t('Schedules')}
        description={t('Run commands, restarts and backups automatically. Times use the host’s clock.')}
        action={
          <Button variant="primary" size="sm" icon={<Plus className="size-3.5" />} onClick={() => setEditing('new')}>
            {t('New schedule')}
          </Button>
        }
      />
      {schedules.isPending ? (
        <div className="space-y-3 p-4">
          {[0, 1].map((i) => (
            <Skeleton key={i} className="h-16 w-full" />
          ))}
        </div>
      ) : schedules.error ? (
        <ErrorState error={schedules.error} onRetry={() => void schedules.refetch()} />
      ) : list.length === 0 ? (
        <EmptyState
          compact
          icon={<CalendarClock />}
          title={t('No schedules yet')}
          description={t('A nightly restart with a warning message and a backup is a good start.')}
          action={
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEditing('new')}>
              {t('Create a schedule')}
            </Button>
          }
        />
      ) : (
        <ul className="divide-y divide-line">
          {list.map((s) => (
            <li key={s.id} className={clsx('flex flex-wrap items-start gap-4 px-4 py-4 sm:px-5', !s.enabled && 'opacity-70')}>
              <div className="pt-0.5">
                <Switch checked={s.enabled} onChange={() => toggle.mutate(s)} label={<span className="sr-only">{t('Enable {name}', { name: s.name })}</span>} />
              </div>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold">{s.name}</span>
                  {!s.enabled && <Badge>{t('Paused')}</Badge>}
                </div>
                <div className="mt-1 flex flex-wrap items-center gap-x-2 text-[13px] text-muted">
                  <Clock className="size-3.5" aria-hidden />
                  <span>{describeCron(s.cron)}</span>
                  <code className="rounded bg-raised px-1.5 py-px font-mono text-[11.5px] text-faint">{s.cron}</code>
                </div>
                <ol className="mt-2 flex flex-wrap items-center gap-1.5 text-xs">
                  {s.actions.map((a, i) => (
                    <li key={i} className="flex items-center gap-1.5">
                      {i > 0 && <span className="text-faint" aria-hidden>→</span>}
                      <span className="rounded-md border border-border bg-raised px-2 py-0.5 text-[#c8ccd8]">{actionLabel(a)}</span>
                    </li>
                  ))}
                </ol>
              </div>
              <div className="text-right text-xs text-muted">
                <div>
                  {t('Next')}: <span className="text-text">{s.enabled && s.nextRunAt ? timeAgo(s.nextRunAt) : '—'}</span>
                </div>
                <div className="mt-0.5" title={formatDateTime(s.lastRunAt)}>
                  {t('Last')}: {s.lastRunAt ? timeAgo(s.lastRunAt) : t('never')}
                </div>
              </div>
              <Menu
                label={t('Schedule actions')}
                trigger={(p) => (
                  <IconButton {...p} size="sm" label={t('Actions for {name}', { name: s.name })}>
                    <EllipsisVertical className="size-4" />
                  </IconButton>
                )}
                items={[
                  { label: t('Edit'), icon: <Pencil />, onSelect: () => setEditing(s) },
                  { label: t('Delete'), icon: <Trash />, danger: true, onSelect: () => void remove(s) },
                ]}
              />
            </li>
          ))}
        </ul>
      )}
      {editing && <ScheduleEditor server={server} schedule={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </section>
  );
}

function ScheduleEditor({ server, schedule, onClose }: { server: Server; schedule: Schedule | null; onClose: () => void }) {
  const qc = useQueryClient();
  const presets = cronPresets();
  const [name, setName] = useState(schedule?.name ?? '');
  const [cron, setCron] = useState(schedule?.cron ?? '0 4 * * *');
  const [mode, setMode] = useState<'preset' | 'custom'>(() => (schedule && !presets.some((p) => p.cron === schedule.cron) ? 'custom' : 'preset'));
  const [actions, setActions] = useState<ScheduleAction[]>(schedule?.actions ?? [{ type: 'command', payload: 'say Server restarts in 1 minute' }, { type: 'restart' }]);
  const [enabled, setEnabled] = useState(schedule?.enabled ?? true);
  const [touched, setTouched] = useState(false);

  const cronOk = validateCron(cron);
  const actionsOk = actions.length > 0 && actions.every((a) => a.type !== 'command' || a.payload?.trim());
  const valid = name.trim() && cronOk && actionsOk;

  const save = useMutation({
    mutationFn: () => {
      const body: ScheduleBody = { name: name.trim(), cron: cron.trim(), actions: actions.map((a) => (a.type === 'command' ? { type: a.type, payload: a.payload?.trim() } : { type: a.type })), enabled };
      return schedule ? schedulesApi.update(server.id, schedule.id, body) : schedulesApi.create(server.id, body);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: qk.schedules(server.id) });
      toast.success(schedule ? t('Schedule saved') : t('Schedule created'));
      onClose();
    },
    onError: () => {},
  });

  const setAction = (i: number, a: ScheduleAction) => setActions((l) => l.map((x, j) => (j === i ? a : x)));
  const move = (i: number, d: -1 | 1) =>
    setActions((l) => {
      const n = l.slice();
      const [it] = n.splice(i, 1);
      n.splice(i + d, 0, it);
      return n;
    });

  // Custom cron fields
  const fields = cron.trim().split(/\s+/);
  const fieldNames = [t('Minute'), t('Hour'), t('Day'), t('Month'), t('Weekday')];
  const setField = (i: number, v: string) => {
    const f = [...fields];
    while (f.length < 5) f.push('*');
    f[i] = v.replace(/\s+/g, '') || '*';
    setCron(f.slice(0, 5).join(' '));
  };

  return (
    <Dialog
      open
      onClose={onClose}
      size="lg"
      title={schedule ? t('Edit schedule') : t('New schedule')}
      description={server.name}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('Cancel')}
          </Button>
          <Button variant="primary" type="submit" form="schedule-form" loading={save.isPending}>
            {schedule ? t('Save schedule') : t('Create schedule')}
          </Button>
        </>
      }
    >
      <form
        id="schedule-form"
        className="space-y-6"
        onSubmit={(e) => {
          e.preventDefault();
          setTouched(true);
          if (valid) save.mutate();
        }}
        noValidate
      >
        <TextField label={t('Name')} value={name} onChange={(e) => setName(e.target.value)} placeholder={t('e.g. Nightly restart')} error={touched && !name.trim() ? t('Give it a name.') : undefined} data-autofocus required />

        <fieldset>
          <div className="mb-2 flex items-center justify-between gap-3">
            <legend className="text-[13px] font-medium">{t('When')}</legend>
            <div role="tablist" className="flex gap-1 rounded-lg border border-line bg-[#0f1117] p-0.5 text-xs">
              {(['preset', 'custom'] as const).map((m) => (
                <button
                  key={m}
                  type="button"
                  role="tab"
                  aria-selected={mode === m}
                  onClick={() => setMode(m)}
                  className={clsx('h-7 rounded-md px-2.5 font-medium', mode === m ? 'bg-raised text-text' : 'text-muted hover:text-text')}
                >
                  {m === 'preset' ? t('Presets') : t('Custom (cron)')}
                </button>
              ))}
            </div>
          </div>
          {mode === 'preset' ? (
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-3" role="radiogroup" aria-label={t('Schedule presets')}>
              {presets.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  role="radio"
                  aria-checked={cron === p.cron}
                  onClick={() => setCron(p.cron)}
                  className={clsx(
                    'rounded-lg border px-3 py-2.5 text-left text-[13px] transition-colors',
                    cron === p.cron ? 'border-accent bg-accent-soft text-text' : 'border-line bg-[#0f1117] text-[#c8ccd8] hover:border-[#323846]',
                  )}
                >
                  {p.label}
                  <span className="mt-0.5 block font-mono text-[11px] text-faint">{p.cron}</span>
                </button>
              ))}
            </div>
          ) : (
            <div className="space-y-3">
              <div className="grid grid-cols-5 gap-2">
                {fieldNames.map((fname, i) => (
                  <label key={fname} className="min-w-0">
                    <span className="mb-1 block truncate text-[11px] text-muted">{fname}</span>
                    <input value={fields[i] ?? '*'} onChange={(e) => setField(i, e.target.value)} className="field px-2 text-center font-mono text-[13px]" spellCheck={false} />
                  </label>
                ))}
              </div>
              <TextField label={t('Cron expression')} value={cron} onChange={(e) => setCron(e.target.value)} mono spellCheck={false} hint={t('Five fields: minute hour day month weekday. Supports *, lists (1,15), ranges (1-5) and steps (*/10).')} />
            </div>
          )}
          <div className={clsx('mt-3 flex items-center gap-2 rounded-lg px-3 py-2 text-[13px]', cronOk ? 'bg-accent-soft text-[#c9c2fb]' : 'bg-[#2A0F12] text-crashed')} aria-live="polite">
            <Clock className="size-4 shrink-0" aria-hidden />
            {cronOk ? describeCron(cron) : t('That cron expression isn’t valid.')}
          </div>
        </fieldset>

        <fieldset>
          <legend className="mb-2 text-[13px] font-medium">{t('Actions (run in order)')}</legend>
          <ol className="space-y-2">
            {actions.map((a, i) => (
              <li key={i} className="flex flex-wrap items-start gap-2 rounded-lg border border-line bg-[#0f1117] p-2.5">
                <span className="mt-2 flex size-6 shrink-0 items-center justify-center rounded-full bg-raised text-xs font-semibold text-muted">{i + 1}</span>
                <SelectField
                  aria-label={t('Action {n} type', { n: i + 1 })}
                  wrapperClassName="w-full sm:w-48"
                  value={a.type}
                  onChange={(e) => setAction(i, { type: e.target.value as ScheduleActionType, payload: e.target.value === 'command' ? a.payload ?? '' : undefined })}
                  options={ACTION_TYPES()}
                />
                {a.type === 'command' ? (
                  <TextField
                    aria-label={t('Command for action {n}', { n: i + 1 })}
                    wrapperClassName="min-w-0 flex-1 basis-40"
                    value={a.payload ?? ''}
                    onChange={(e) => setAction(i, { ...a, payload: e.target.value })}
                    placeholder="say Restarting in 5 minutes"
                    mono
                    error={touched && !a.payload?.trim() ? t('Enter a command.') : undefined}
                  />
                ) : (
                  <span className="min-w-0 flex-1" />
                )}
                <div className="flex shrink-0 gap-0.5">
                  <IconButton size="sm" label={t('Move up')} disabled={i === 0} onClick={() => move(i, -1)}>
                    <ArrowUp className="size-3.5" />
                  </IconButton>
                  <IconButton size="sm" label={t('Move down')} disabled={i === actions.length - 1} onClick={() => move(i, 1)}>
                    <ArrowDown className="size-3.5" />
                  </IconButton>
                  <IconButton size="sm" label={t('Remove action')} onClick={() => setActions((l) => l.filter((_, j) => j !== i))}>
                    <X className="size-3.5" />
                  </IconButton>
                </div>
              </li>
            ))}
          </ol>
          {touched && actions.length === 0 && <p className="mt-2 text-xs text-crashed">{t('Add at least one action.')}</p>}
          <Button size="sm" className="mt-2" icon={<Plus className="size-3.5" />} onClick={() => setActions((l) => [...l, { type: 'backup' }])}>
            {t('Add action')}
          </Button>
        </fieldset>

        <div className="rounded-lg border border-line bg-[#0f1117] px-3.5 py-3">
          <Switch checked={enabled} onChange={setEnabled} label={t('Enabled')} description={t('Paused schedules keep their settings but don’t run.')} />
        </div>
        {save.error && (
          <p role="alert" className="rounded-lg border border-[#5A1F24] bg-[#2A0F12] px-3 py-2.5 text-[13px] text-crashed">
            {errorMessage(save.error)}
          </p>
        )}
      </form>
    </Dialog>
  );
}
