import { useMutation, useQueryClient } from '@tanstack/react-query';
import { CircleCheck, ExternalLink, KeyRound, Lock } from 'lucide-react';
import { useMemo, useState } from 'react';
import { errorMessage } from '@/api/client';
import { systemApi } from '@/api/endpoints';
import { qk, useBlueprints, useKeys } from '@/api/queries';
import type { BlueprintKey, StoredKey } from '@/api/types';
import { Button } from '@/components/ui/Button';
import { Dialog } from '@/components/ui/Dialog';
import { Badge, CardHeader, EmptyState, ErrorState, Skeleton } from '@/components/ui/Feedback';
import { TextField } from '@/components/ui/Field';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';

export function KeysSection() {
  const keys = useKeys();
  const blueprints = useBlueprints().data;
  const user = useCurrentUser();
  const qc = useQueryClient();
  const [editing, setEditing] = useState<StoredKey | null>(null);

  // Key metadata (pattern, description, which games use it) comes from blueprints.
  const meta = useMemo(() => {
    const m = new Map<string, { def?: BlueprintKey; games: string[] }>();
    for (const b of blueprints ?? [])
      for (const k of b.keys) {
        const e = m.get(k.id) ?? { def: k, games: [] };
        e.games.push(b.name);
        m.set(k.id, e);
      }
    return m;
  }, [blueprints]);

  const remove = async (k: StoredKey) => {
    const ok = await confirm({
      title: t('Remove {label}?', { label: k.label }),
      description: t('Servers that need it can’t be created or may fail to start until you add a key again.'),
      confirmLabel: t('Remove key'),
      danger: true,
    });
    if (!ok) return;
    try {
      await systemApi.removeKey(k.id);
      qc.setQueryData<StoredKey[]>(qk.keys, (l) => l?.map((x) => (x.id === k.id ? { ...x, set: false, masked: '' } : x)));
      toast.success(t('{label} removed', { label: k.label }));
    } catch (e) {
      toast.error(t('Could not remove key'), errorMessage(e));
    }
  };

  const admin = isAdmin(user);

  return (
    <section className="card overflow-hidden" aria-label={t('Keys & accounts')}>
      <CardHeader
        title={t('Keys & accounts')}
        description={
          <span className="inline-flex items-center gap-1.5">
            <Lock className="size-3.5" aria-hidden />
            {t('Encrypted at rest on this machine. Values are never shown again after saving.')}
          </span>
        }
      />
      {keys.isPending ? (
        <div className="space-y-3 p-4">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-16 w-full" />
          ))}
        </div>
      ) : keys.error ? (
        <ErrorState error={keys.error} onRetry={() => void keys.refetch()} />
      ) : keys.data.length === 0 ? (
        <EmptyState compact icon={<KeyRound />} title={t('No keys needed yet')} />
      ) : (
        <ul className="divide-y divide-line">
          {keys.data.map((k) => {
            const m = meta.get(k.id);
            return (
              <li key={k.id} className="flex flex-wrap items-center gap-x-4 gap-y-3 px-4 py-4 sm:px-5">
                <span className={`flex size-10 shrink-0 items-center justify-center rounded-xl border ${k.set ? 'border-[#1F5A36] bg-[#0F2A1A] text-running' : 'border-border bg-raised text-faint'}`}>
                  {k.set ? <CircleCheck className="size-4.5" aria-hidden /> : <KeyRound className="size-4.5" aria-hidden />}
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-semibold">{k.label}</span>
                    {k.set ? <Badge tone="green">{t('Set')}</Badge> : <Badge>{t('Not set')}</Badge>}
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
                    {k.set ? <code className="font-mono text-[12px] text-[#c8ccd8]">{k.masked}</code> : <span>{t('No value saved')}</span>}
                    {m?.games.length ? <span>{t('Used by {games}', { games: m.games.join(', ') })}</span> : null}
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <a href={k.url} target="_blank" rel="noopener noreferrer" className="inline-flex h-8 items-center gap-1.5 rounded-control px-3 text-[13px] text-accent-text hover:bg-accent-soft hover:text-white">
                    {t('Get it here')}
                    <ExternalLink className="size-3.5" aria-hidden />
                    <span className="sr-only">{t('(opens in a new tab)')}</span>
                  </a>
                  {admin && (
                    <>
                      <Button size="sm" variant={k.set ? 'secondary' : 'primary'} onClick={() => setEditing(k)}>
                        {k.set ? t('Change') : t('Add key')}
                      </Button>
                      {k.set && (
                        <Button size="sm" variant="ghost" className="text-crashed hover:text-crashed" onClick={() => remove(k)}>
                          {t('Remove')}
                        </Button>
                      )}
                    </>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}
      {editing && <KeyDialog k={editing} def={meta.get(editing.id)?.def} onClose={() => setEditing(null)} />}
    </section>
  );
}

function KeyDialog({ k, def, onClose }: { k: StoredKey; def?: BlueprintKey; onClose: () => void }) {
  const qc = useQueryClient();
  const [value, setValue] = useState('');
  const re = useMemo(() => {
    try {
      return def?.pattern ? new RegExp(def.pattern) : null;
    } catch {
      return null;
    }
  }, [def]);
  const valid = !!value && (!re || re.test(value));
  const save = useMutation({
    mutationFn: () => systemApi.setKey(k.id, value),
    onSuccess: (updated) => {
      qc.setQueryData<StoredKey[]>(qk.keys, (l) => l?.map((x) => (x.id === k.id ? updated : x)));
      toast.success(t('{label} saved', { label: k.label }));
      onClose();
    },
    onError: () => {},
  });
  return (
    <Dialog
      open
      onClose={onClose}
      title={k.set ? t('Change {label}', { label: k.label }) : t('Add {label}', { label: k.label })}
      description={def?.description}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('Cancel')}
          </Button>
          <Button variant="primary" type="submit" form="key-form" disabled={!valid} loading={save.isPending}>
            {t('Save key')}
          </Button>
        </>
      }
    >
      <form
        id="key-form"
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (valid) save.mutate();
        }}
      >
        <TextField
          label={t('Key')}
          labelAside={
            <a href={k.url} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 text-xs text-accent-text hover:text-white">
              {t('Get it here')} <ExternalLink className="size-3" aria-hidden />
            </a>
          }
          value={value}
          onChange={(e) => setValue(e.target.value.trim())}
          placeholder={def?.placeholder ?? (k.set ? k.masked : '')}
          mono
          autoComplete="off"
          spellCheck={false}
          data-autofocus
          error={value && !valid ? t('Doesn’t match the expected format{p}', { p: def?.placeholder ? ` (${def.placeholder})` : '' }) : save.error ? errorMessage(save.error) : undefined}
          hint={value && valid ? <span className="text-running">✓ {t('Format looks right')}</span> : k.set ? t('Replaces the saved key {m}.', { m: k.masked }) : undefined}
        />
      </form>
    </Dialog>
  );
}
