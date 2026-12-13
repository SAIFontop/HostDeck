import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ArrowRight, ShieldCheck } from 'lucide-react';
import { PasswordChecklist } from '@/components/PasswordChecklist';
import { passwordChecks } from '@/lib/password';
import { useState } from 'react';
import { Navigate, useNavigate } from 'react-router';
import { errorMessage } from '@/api/client';
import { setupApi } from '@/api/endpoints';
import { qk } from '@/api/queries';
import { Button } from '@/components/ui/Button';
import { TextField } from '@/components/ui/Field';
import { Spinner } from '@/components/ui/Feedback';
import { useSetupStatus } from '@/features/auth';
import { t } from '@/i18n';
import { AuthLayout } from './AuthLayout';

export function SetupPage() {
  const status = useSetupStatus();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPw, setConfirmPw] = useState('');
  const [touched, setTouched] = useState(false);

  const create = useMutation({
    mutationFn: () => setupApi.create(username.trim(), password),
    onSuccess: (res) => {
      qc.setQueryData(qk.setup, { needsSetup: false });
      qc.setQueryData(qk.me, res);
      navigate('/', { replace: true });
    },
    onError: () => {},
  });

  if (status.isPending) return <FullScreenSpinner />;
  if (status.data && !status.data.needsSetup) return <Navigate to="/login" replace />;

  const userErr = touched && username.trim().length < 3 ? t('Use at least 3 characters.') : undefined;
  const pwOk = passwordChecks(password).filter((c) => !c.optional).every((c) => c.ok);
  const matchErr = touched && confirmPw !== password ? t("Passwords don't match.") : undefined;
  const valid = username.trim().length >= 3 && pwOk && confirmPw === password;

  return (
    <AuthLayout title={t('Welcome to HostDeck')} subtitle={t('Create the owner account. It has full control of this machine’s game servers.')}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          setTouched(true);
          if (valid) create.mutate();
        }}
        noValidate
      >
        <div className="flex items-start gap-3 rounded-lg border border-accent-line bg-accent-soft px-3.5 py-3 text-[13px] text-[#c9c2fb]">
          <ShieldCheck className="mt-0.5 size-4 shrink-0" aria-hidden />
          <p>{t('Only you can see this screen. It disappears once the owner exists.')}</p>
        </div>
        <TextField
          label={t('Username')}
          autoComplete="username"
          autoFocus
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          error={userErr}
          required
        />
        <div>
          <TextField
            label={t('Password')}
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            error={touched && !pwOk ? t('Password is too weak.') : undefined}
            required
          />
          <PasswordChecklist password={password} />
        </div>
        <TextField
          label={t('Confirm password')}
          type="password"
          autoComplete="new-password"
          value={confirmPw}
          onChange={(e) => setConfirmPw(e.target.value)}
          error={matchErr}
          required
        />
        {create.error && (
          <p role="alert" className="rounded-lg border border-[#5A1F24] bg-[#2A0F12] px-3 py-2.5 text-[13px] text-crashed">
            {errorMessage(create.error)}
          </p>
        )}
        <Button type="submit" variant="primary" size="lg" className="w-full" loading={create.isPending} iconRight={<ArrowRight className="size-4" />}>
          {t('Create owner account')}
        </Button>
      </form>
    </AuthLayout>
  );
}

export function FullScreenSpinner({ label }: { label?: string }) {
  return (
    <div className="flex min-h-dvh items-center justify-center">
      <Spinner label={label ?? t('Loading HostDeck…')} />
    </div>
  );
}
