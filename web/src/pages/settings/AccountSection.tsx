import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Copy, Download, ShieldCheck, ShieldOff, Smartphone } from 'lucide-react';
import QRCode from 'qrcode';
import { useEffect, useState } from 'react';
import { errorMessage } from '@/api/client';
import { authApi } from '@/api/endpoints';
import { qk } from '@/api/queries';
import type { User } from '@/api/types';
import { Button } from '@/components/ui/Button';
import { Dialog } from '@/components/ui/Dialog';
import { Badge, Card, CardHeader, Spinner } from '@/components/ui/Feedback';
import { Checkbox, TextField } from '@/components/ui/Field';
import { useCurrentUser } from '@/features/auth';
import { t } from '@/i18n';
import { copyText, saveBlob } from '@/lib/download';
import { formatDate } from '@/lib/format';
import { toast } from '@/stores/toasts';
import { PasswordChecklist } from '@/components/PasswordChecklist';
import { passwordChecks } from '@/lib/password';
import { RoleBadge } from '../UsersPanel';

export function AccountSection() {
  const user = useCurrentUser();
  return (
    <div className="space-y-4">
      <Card>
        <div className="flex flex-wrap items-center gap-4 p-5">
          <span className="flex size-12 items-center justify-center rounded-full bg-gradient-to-br from-accent to-[#3d2fb0] text-lg font-bold text-white uppercase">
            {user.username.slice(0, 1)}
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-base font-semibold">{user.username}</span>
              <RoleBadge role={user.role} />
            </div>
            <div className="mt-0.5 text-[13px] text-muted">{t('Member since {date}', { date: formatDate(user.createdAt) })}</div>
          </div>
        </div>
      </Card>
      <PasswordCard />
      <TwoFactorCard user={user} />
    </div>
  );
}

function PasswordCard() {
  const qc = useQueryClient();
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [again, setAgain] = useState('');
  const [touched, setTouched] = useState(false);
  const pwOk = passwordChecks(next).filter((c) => !c.optional).every((c) => c.ok);
  const match = next === again;
  const change = useMutation({
    mutationFn: () => authApi.changePassword(current, next),
    onSuccess: () => {
      toast.success(t('Password changed'), t('Your other sessions were signed out.'));
      setCurrent('');
      setNext('');
      setAgain('');
      setTouched(false);
      void qc.invalidateQueries({ queryKey: qk.sessions });
    },
    onError: () => {},
  });
  return (
    <Card>
      <CardHeader title={t('Password')} description={t('Changing it signs out every other session.')} />
      <form
        className="grid gap-4 p-5 sm:grid-cols-2"
        onSubmit={(e) => {
          e.preventDefault();
          setTouched(true);
          if (current && pwOk && match) change.mutate();
        }}
        noValidate
      >
        <TextField
          wrapperClassName="sm:col-span-2 sm:max-w-[calc(50%-8px)]"
          label={t('Current password')}
          type="password"
          autoComplete="current-password"
          value={current}
          onChange={(e) => setCurrent(e.target.value)}
          error={touched && !current ? t('Required') : undefined}
        />
        <div>
          <TextField label={t('New password')} type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} error={touched && !pwOk ? t('Password is too weak.') : undefined} />
          <PasswordChecklist password={next} />
        </div>
        <TextField label={t('Confirm new password')} type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} error={touched && !match ? t("Passwords don't match.") : undefined} />
        {change.error && (
          <p role="alert" className="rounded-lg border border-[#5A1F24] bg-[#2A0F12] px-3 py-2.5 text-[13px] text-crashed sm:col-span-2">
            {errorMessage(change.error)}
          </p>
        )}
        <div className="sm:col-span-2">
          <Button type="submit" variant="primary" loading={change.isPending}>
            {t('Change password')}
          </Button>
        </div>
      </form>
    </Card>
  );
}

function TwoFactorCard({ user }: { user: User }) {
  const [setup, setSetup] = useState(false);
  const [disable, setDisable] = useState(false);

  useEffect(() => {
    if (location.hash === '#2fa') document.getElementById('twofa')?.scrollIntoView({ block: 'center' });
  }, []);

  return (
    <Card>
      <div id="twofa" className="scroll-mt-24" />
      <CardHeader
        title={
          <span className="flex items-center gap-2">
            {t('Two-factor authentication')}
            {user.totpEnabled ? <Badge tone="green">{t('On')}</Badge> : <Badge tone="amber">{t('Off')}</Badge>}
          </span>
        }
        description={t('Ask for a 6-digit code from an authenticator app (Google Authenticator, Aegis, 1Password, Bitwarden…) when signing in.')}
      />
      <div className="flex flex-wrap items-center justify-between gap-4 p-5">
        <div className="flex items-center gap-3 text-[13px] text-muted">
          <span className={`flex size-10 items-center justify-center rounded-xl ${user.totpEnabled ? 'bg-[#0F2A1A] text-running' : 'bg-raised text-faint'}`}>
            {user.totpEnabled ? <ShieldCheck className="size-5" aria-hidden /> : <ShieldOff className="size-5" aria-hidden />}
          </span>
          {user.totpEnabled ? t('Your account is protected with an authenticator app.') : t('Anyone with your password can sign in. Turn this on, it takes a minute.')}
        </div>
        {user.totpEnabled ? (
          <Button variant="subtle-danger" onClick={() => setDisable(true)}>
            {t('Turn off 2FA')}
          </Button>
        ) : (
          <Button variant="primary" icon={<Smartphone className="size-4" />} onClick={() => setSetup(true)}>
            {t('Set up 2FA')}
          </Button>
        )}
      </div>
      {setup && <TotpSetupDialog onClose={() => setSetup(false)} />}
      {disable && <TotpDisableDialog onClose={() => setDisable(false)} />}
    </Card>
  );
}

function TotpSetupDialog({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient();
  const [qr, setQr] = useState<string | null>(null);
  const [code, setCode] = useState('');
  const [codes, setCodes] = useState<string[] | null>(null);
  const [saved, setSaved] = useState(false);

  const start = useMutation({ mutationFn: authApi.totpSetup, onError: () => {} });
  const startMutate = start.mutate;
  useEffect(() => {
    startMutate();
  }, [startMutate]);
  useEffect(() => {
    if (!start.data) return;
    QRCode.toDataURL(start.data.otpauthUrl, { margin: 1, width: 220, color: { dark: '#0B0D12', light: '#FFFFFF' }, errorCorrectionLevel: 'M' })
      .then(setQr)
      .catch(() => setQr(null));
  }, [start.data]);

  const enable = useMutation({
    mutationFn: () => authApi.totpEnable(code),
    onSuccess: (r) => {
      setCodes(r.recoveryCodes);
      qc.setQueryData<{ user: User }>(qk.me, (m) => (m ? { user: { ...m.user, totpEnabled: true } } : m));
      void qc.invalidateQueries({ queryKey: qk.users });
    },
    onError: () => setCode(''),
  });

  const finish = () => {
    if (codes) toast.success(t('Two-factor authentication is on'));
    onClose();
  };

  const secretGroups = start.data?.secret.match(/.{1,4}/g)?.join(' ') ?? '';

  if (codes) {
    return (
      <Dialog
        open
        onClose={finish}
        dismissable={saved}
        title={t('Save your recovery codes')}
        description={t('Each code works once if you lose your phone. Store them somewhere safe, like a password manager. They won’t be shown again.')}
        footer={
          <Button variant="primary" disabled={!saved} onClick={finish}>
            {t('Done')}
          </Button>
        }
      >
        <div className="grid grid-cols-2 gap-2 rounded-xl border border-border bg-console p-4 font-mono text-[13px]" aria-label={t('Recovery codes')}>
          {codes.map((c) => (
            <span key={c} className="rounded px-2 py-1 text-center tracking-wider text-text">
              {c}
            </span>
          ))}
        </div>
        <div className="mt-3 flex flex-wrap gap-2">
          <Button size="sm" icon={<Copy className="size-3.5" />} onClick={async () => (await copyText(codes.join('\n'))) && toast.success(t('Codes copied'))}>
            {t('Copy')}
          </Button>
          <Button size="sm" icon={<Download className="size-3.5" />} onClick={() => saveBlob(new Blob([`HostDeck recovery codes\n\n${codes.join('\n')}\n`], { type: 'text/plain' }), 'hostdeck-recovery-codes.txt')}>
            {t('Download .txt')}
          </Button>
        </div>
        <Checkbox className="mt-5" checked={saved} onChange={setSaved} label={t('I saved my recovery codes')} />
      </Dialog>
    );
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title={t('Set up two-factor authentication')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('Cancel')}
          </Button>
          <Button variant="primary" type="submit" form="totp-enable" loading={enable.isPending} disabled={!/^\d{6}$/.test(code) || !start.data}>
            {t('Verify and turn on')}
          </Button>
        </>
      }
    >
      {start.isPending ? (
        <div className="flex justify-center py-12">
          <Spinner label={t('Generating secret…')} />
        </div>
      ) : start.error ? (
        <p role="alert" className="text-sm text-crashed">
          {errorMessage(start.error)}
        </p>
      ) : (
        <form
          id="totp-enable"
          className="space-y-5"
          onSubmit={(e) => {
            e.preventDefault();
            if (/^\d{6}$/.test(code)) enable.mutate();
          }}
        >
          <ol className="space-y-5 text-sm">
            <li>
              <p className="font-medium">1. {t('Scan this QR code with your authenticator app')}</p>
              <div className="mt-3 flex flex-wrap items-center gap-5">
                <div className="flex size-[196px] items-center justify-center rounded-xl bg-white p-2.5">
                  {qr ? <img src={qr} alt={t('QR code for your authenticator app')} className="size-full" /> : <Spinner />}
                </div>
                <div className="min-w-0 flex-1 text-[13px] text-muted">
                  <p>{t('Can’t scan? Enter this key manually:')}</p>
                  <div className="mt-2 flex items-center gap-2">
                    <code className="rounded-lg border border-border bg-console px-2.5 py-1.5 font-mono text-[12.5px] break-all text-text">{secretGroups}</code>
                    <Button size="sm" variant="ghost" aria-label={t('Copy key')} onClick={async () => (await copyText(start.data!.secret)) && toast.success(t('Key copied'))}>
                      <Copy className="size-3.5" />
                    </Button>
                  </div>
                  <p className="mt-2 text-xs text-faint">{t('Time-based, 6 digits, 30 seconds.')}</p>
                </div>
              </div>
            </li>
            <li>
              <p className="font-medium">2. {t('Enter the 6-digit code it shows')}</p>
              <TextField
                wrapperClassName="mt-3 max-w-[220px]"
                aria-label={t('Authentication code')}
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={6}
                placeholder="123456"
                value={code}
                onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
                mono
                className="text-center text-lg tracking-[0.4em]"
                data-autofocus
                error={enable.error ? errorMessage(enable.error) : undefined}
              />
            </li>
          </ol>
        </form>
      )}
    </Dialog>
  );
}

function TotpDisableDialog({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient();
  const [code, setCode] = useState('');
  const disable = useMutation({
    mutationFn: () => authApi.totpDisable(code),
    onSuccess: () => {
      qc.setQueryData<{ user: User }>(qk.me, (m) => (m ? { user: { ...m.user, totpEnabled: false } } : m));
      void qc.invalidateQueries({ queryKey: qk.users });
      toast.success(t('Two-factor authentication is off'));
      onClose();
    },
    onError: () => setCode(''),
  });
  return (
    <Dialog
      open
      onClose={onClose}
      size="sm"
      title={t('Turn off two-factor authentication?')}
      description={t('Your account will be protected by your password only. Confirm with a code from your app.')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('Cancel')}
          </Button>
          <Button variant="danger" type="submit" form="totp-disable" loading={disable.isPending} disabled={!/^\d{6}$/.test(code)}>
            {t('Turn off')}
          </Button>
        </>
      }
    >
      <form
        id="totp-disable"
        onSubmit={(e) => {
          e.preventDefault();
          disable.mutate();
        }}
      >
        <TextField
          label={t('Authentication code')}
          inputMode="numeric"
          autoComplete="one-time-code"
          maxLength={6}
          placeholder="123456"
          value={code}
          onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
          mono
          className="text-center text-lg tracking-[0.4em]"
          data-autofocus
          error={disable.error ? errorMessage(disable.error) : undefined}
        />
      </form>
    </Dialog>
  );
}
