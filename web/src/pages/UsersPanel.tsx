import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Crown, EllipsisVertical, KeyRound, Plus, ShieldCheck, Trash, UserCog, Users } from 'lucide-react';
import { useState } from 'react';
import { errorMessage } from '@/api/client';
import { usersApi } from '@/api/endpoints';
import { qk, useUsers } from '@/api/queries';
import type { Role, User } from '@/api/types';
import { Button, IconButton } from '@/components/ui/Button';
import { Dialog } from '@/components/ui/Dialog';
import { Badge, CardHeader, EmptyState, ErrorState, Skeleton } from '@/components/ui/Feedback';
import { SelectField, TextField } from '@/components/ui/Field';
import { Menu } from '@/components/ui/Menu';
import { isAdmin, useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { formatDate } from '@/lib/format';
import { PasswordChecklist } from '@/components/PasswordChecklist';
import { passwordChecks } from '@/lib/password';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';

export function RoleBadge({ role }: { role: Role }) {
  if (role === 'owner')
    return (
      <Badge tone="amber">
        <Crown className="size-3" aria-hidden />
        {t('Owner')}
      </Badge>
    );
  if (role === 'admin') return <Badge tone="accent">{t('Admin')}</Badge>;
  return <Badge>{t('User')}</Badge>;
}

const roleHelp = () => ({
  admin: t('Admins manage servers, users (not other admins) and keys.'),
  user: t('Users can open servers, use the console, files, backups and schedules, but cannot create or delete servers.'),
});

export function UsersPanel() {
  const me = useCurrentUser();
  const users = useUsers(isAdmin(me));
  const qc = useQueryClient();
  const [adding, setAdding] = useState(false);
  const [resetting, setResetting] = useState<User | null>(null);

  const canManage = (u: User) => u.id !== me.id && u.role !== 'owner' && (me.role === 'owner' || u.role === 'user');

  const changeRole = async (u: User, role: Role) => {
    try {
      const updated = await usersApi.update(u.id, { role });
      qc.setQueryData<User[]>(qk.users, (l) => l?.map((x) => (x.id === u.id ? updated : x)));
      toast.success(t('{name} is now {role}', { name: u.username, role: role === 'admin' ? t('an admin') : t('a user') }));
    } catch (e) {
      toast.error(t('Could not change role'), errorMessage(e));
    }
  };
  const remove = async (u: User) => {
    const ok = await confirm({
      title: t('Delete {name}?', { name: u.username }),
      description: t('Their sessions end immediately. Servers are not affected. This can’t be undone.'),
      confirmLabel: t('Delete user'),
      danger: true,
    });
    if (!ok) return;
    try {
      await usersApi.remove(u.id);
      qc.setQueryData<User[]>(qk.users, (l) => l?.filter((x) => x.id !== u.id));
      toast.success(t('{name} deleted', { name: u.username }));
    } catch (e) {
      toast.error(t('Could not delete user'), errorMessage(e));
    }
  };

  if (!isAdmin(me)) {
    return (
      <div className="card">
        <EmptyState compact icon={<Users />} title={t('Only owners and admins can manage users')} />
      </div>
    );
  }

  return (
    <section className="card overflow-hidden" aria-label={t('Users')}>
      <CardHeader
        title={t('Users & roles')}
        description={t('Owner has full control. Admins manage servers and users. Users operate servers.')}
        action={
          <Button variant="primary" size="sm" icon={<Plus className="size-3.5" />} onClick={() => setAdding(true)}>
            {t('Add user')}
          </Button>
        }
      />
      {users.isPending ? (
        <div className="space-y-3 p-4">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-12 w-full" />
          ))}
        </div>
      ) : users.error ? (
        <ErrorState error={users.error} onRetry={() => void users.refetch()} />
      ) : (
        <ul className="divide-y divide-line">
          {users.data.map((u) => (
            <li key={u.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3.5 sm:px-5">
              <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-gradient-to-br from-[#2b2f3b] to-[#1a1e27] text-sm font-bold text-text uppercase ring-1 ring-border">
                {u.username.slice(0, 1)}
              </span>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold">{u.username}</span>
                  <RoleBadge role={u.role} />
                  {u.id === me.id && <Badge tone="blue">{t('You')}</Badge>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-x-3 text-xs text-muted">
                  <span>{t('Added {date}', { date: formatDate(u.createdAt) })}</span>
                  <span className={u.totpEnabled ? 'inline-flex items-center gap-1 text-running' : 'text-faint'}>
                    {u.totpEnabled && <ShieldCheck className="size-3" aria-hidden />}
                    {u.totpEnabled ? t('2FA on') : t('2FA off')}
                  </span>
                </div>
              </div>
              {canManage(u) && (
                <Menu
                  label={t('Actions for {name}', { name: u.username })}
                  trigger={(p) => (
                    <IconButton {...p} size="sm" label={t('Actions for {name}', { name: u.username })}>
                      <EllipsisVertical className="size-4" />
                    </IconButton>
                  )}
                  items={[
                    ...(me.role === 'owner'
                      ? [
                          u.role === 'user'
                            ? { label: t('Make admin'), icon: <UserCog />, onSelect: () => void changeRole(u, 'admin') }
                            : { label: t('Make regular user'), icon: <UserCog />, onSelect: () => void changeRole(u, 'user') },
                        ]
                      : []),
                    { label: t('Set new password'), icon: <KeyRound />, onSelect: () => setResetting(u) },
                    'separator' as const,
                    { label: t('Delete user'), icon: <Trash />, danger: true, onSelect: () => void remove(u) },
                  ]}
                />
              )}
            </li>
          ))}
        </ul>
      )}
      {adding && <AddUserDialog onClose={() => setAdding(false)} ownerView={me.role === 'owner'} />}
      {resetting && <ResetPasswordDialog user={resetting} onClose={() => setResetting(null)} />}
    </section>
  );
}

function AddUserDialog({ onClose, ownerView }: { onClose: () => void; ownerView: boolean }) {
  const qc = useQueryClient();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<Role>('user');
  const [touched, setTouched] = useState(false);
  const userOk = /^[a-zA-Z0-9_.-]{3,32}$/.test(username);
  const pwOk = passwordChecks(password).filter((c) => !c.optional).every((c) => c.ok);
  const create = useMutation({
    mutationFn: () => usersApi.create(username, password, role),
    onSuccess: (u) => {
      qc.setQueryData<User[]>(qk.users, (l) => [...(l ?? []), u]);
      toast.success(t('{name} can now sign in', { name: u.username }));
      onClose();
    },
    onError: () => {},
  });
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('Add user')}
      description={t('Share the username and password with them privately. They can enable 2FA from their account.')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('Cancel')}
          </Button>
          <Button variant="primary" type="submit" form="add-user" loading={create.isPending}>
            {t('Add user')}
          </Button>
        </>
      }
    >
      <form
        id="add-user"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          setTouched(true);
          if (userOk && pwOk) create.mutate();
        }}
        noValidate
      >
        <TextField label={t('Username')} value={username} onChange={(e) => setUsername(e.target.value.trim())} autoComplete="off" data-autofocus error={touched && !userOk ? t('3–32 letters, numbers, dots, dashes or underscores.') : undefined} />
        <div>
          <TextField label={t('Password')} type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} error={touched && !pwOk ? t('Password is too weak.') : undefined} />
          <PasswordChecklist password={password} />
        </div>
        <SelectField
          label={t('Role')}
          value={role}
          onChange={(e) => setRole(e.target.value as Role)}
          options={[{ value: 'user', label: t('User') }, ...(ownerView ? [{ value: 'admin', label: t('Admin') }] : [])]}
          hint={roleHelp()[role as 'admin' | 'user']}
        />
        {create.error && (
          <p role="alert" className="rounded-lg border border-[#5A1F24] bg-[#2A0F12] px-3 py-2.5 text-[13px] text-crashed">
            {errorMessage(create.error)}
          </p>
        )}
      </form>
    </Dialog>
  );
}

function ResetPasswordDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const [password, setPassword] = useState('');
  const [touched, setTouched] = useState(false);
  const pwOk = passwordChecks(password).filter((c) => !c.optional).every((c) => c.ok);
  const save = useMutation({
    mutationFn: () => usersApi.update(user.id, { password }),
    onSuccess: () => {
      toast.success(t('Password for {name} changed', { name: user.username }));
      onClose();
    },
  });
  return (
    <Dialog
      open
      onClose={onClose}
      size="sm"
      title={t('New password for {name}', { name: user.username })}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('Cancel')}
          </Button>
          <Button variant="primary" type="submit" form="reset-pw" loading={save.isPending}>
            {t('Set password')}
          </Button>
        </>
      }
    >
      <form
        id="reset-pw"
        onSubmit={(e) => {
          e.preventDefault();
          setTouched(true);
          if (pwOk) save.mutate();
        }}
      >
        <TextField label={t('New password')} type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} data-autofocus error={touched && !pwOk ? t('Password is too weak.') : undefined} />
        <PasswordChecklist password={password} />
      </form>
    </Dialog>
  );
}
