import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, ArrowRight, KeyRound, Smartphone } from 'lucide-react';
import { useRef, useState } from 'react';
import { Navigate, useNavigate, useSearchParams } from 'react-router';
import { errorMessage, isApiError } from '@/api/client';
import { authApi } from '@/api/endpoints';
import { qk } from '@/api/queries';
import { Button } from '@/components/ui/Button';
import { TextField } from '@/components/ui/Field';
import { useMeQuery, useSetupStatus } from '@/features/auth';
import { t } from '@/i18n';
import { AuthLayout } from './AuthLayout';
import { FullScreenSpinner } from './SetupPage';

export function LoginPage() {
  const setup = useSetupStatus();
  const me = useMeQuery(setup.data?.needsSetup === false);
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const next = params.get('next');
  const safeNext = next && next.startsWith('/') && !next.startsWith('//') ? next : '/';

  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [step, setStep] = useState<'password' | 'totp'>('password');
  const [code, setCode] = useState('');
  const [useRecovery, setUseRecovery] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const codeRef = useRef<HTMLInputElement>(null);

  const login = useMutation({
    mutationFn: () => authApi.login(username.trim(), password, step === 'totp' ? code.trim() : undefined),
    onSuccess: (res) => {
      qc.setQueryData(qk.me, res);
      navigate(safeNext, { replace: true });
    },
    onError: (e) => {
      if (isApiError(e, 'totp_required')) {
        setError(null);
        setStep('totp');
        requestAnimationFrame(() => codeRef.current?.focus());
        return;
      }
      if (isApiError(e, 'setup_required')) {
        qc.setQueryData(qk.setup, { needsSetup: true });
        navigate('/setup', { replace: true });
        return;
      }
      setError(errorMessage(e));
      if (step === 'totp') setCode('');
    },
  });

  if (setup.isPending) return <FullScreenSpinner />;
  if (setup.data?.needsSetup) return <Navigate to="/setup" replace />;
  if (me.data?.user) return <Navigate to={safeNext} replace />;

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    if (step === 'password' && (!username.trim() || !password)) {
      setError(t('Enter your username and password.'));
      return;
    }
    if (step === 'totp' && !useRecovery && !/^\d{6}$/.test(code.trim())) {
      setError(t('Enter the 6-digit code.'));
      return;
    }
    login.mutate();
  };

  return (
    <AuthLayout
      title={step === 'password' ? t('Sign in to HostDeck') : t('Two-factor authentication')}
      subtitle={
        step === 'password'
          ? t('Manage your game servers.')
          : useRecovery
            ? t('Enter one of your recovery codes.')
            : t('Open your authenticator app and enter the 6-digit code for HostDeck.')
      }
      footer={step === 'password' ? <>{t('Forgot your password? Run')} <code className="rounded bg-raised px-1.5 py-0.5 font-mono text-xs text-text">hostdeck reset-password</code> {t('on the host.')}</> : undefined}
    >
      <form className="space-y-4" onSubmit={submit} noValidate>
        {step === 'password' ? (
          <>
            <TextField
              label={t('Username')}
              autoComplete="username"
              autoFocus
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              required
            />
            <TextField
              label={t('Password')}
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
          </>
        ) : (
          <>
            <div className="flex items-center gap-3 rounded-lg border border-border bg-raised px-3.5 py-3">
              <span className="flex size-9 items-center justify-center rounded-lg bg-accent-soft text-accent-text">
                {useRecovery ? <KeyRound className="size-4.5" aria-hidden /> : <Smartphone className="size-4.5" aria-hidden />}
              </span>
              <div className="min-w-0 text-[13px]">
                <div className="font-medium text-text">{username}</div>
                <div className="text-muted">{t('Password accepted')}</div>
              </div>
            </div>
            <TextField
              ref={codeRef}
              label={useRecovery ? t('Recovery code') : t('Authentication code')}
              inputMode={useRecovery ? 'text' : 'numeric'}
              autoComplete="one-time-code"
              pattern={useRecovery ? undefined : '[0-9]*'}
              maxLength={useRecovery ? 9 : 6}
              placeholder={useRecovery ? 'xxxx-xxxx' : '123456'}
              value={code}
              onChange={(e) => {
                const v = useRecovery ? e.target.value : e.target.value.replace(/\D/g, '');
                setCode(v);
                if (!useRecovery && v.length === 6) setTimeout(() => (e.target.form as HTMLFormElement | null)?.requestSubmit(), 0);
              }}
              mono
              className="text-center text-lg tracking-[0.4em]"
            />
            <button
              type="button"
              className="text-[13px] font-medium text-accent-text hover:text-white"
              onClick={() => {
                setUseRecovery((r) => !r);
                setCode('');
                setError(null);
                requestAnimationFrame(() => codeRef.current?.focus());
              }}
            >
              {useRecovery ? t('Use authenticator code instead') : t('Lost your phone? Use a recovery code')}
            </button>
          </>
        )}
        {error && (
          <p role="alert" className="rounded-lg border border-[#5A1F24] bg-[#2A0F12] px-3 py-2.5 text-[13px] text-crashed">
            {error}
          </p>
        )}
        <Button type="submit" variant="primary" size="lg" className="w-full" loading={login.isPending} iconRight={<ArrowRight className="size-4" />}>
          {step === 'password' ? t('Sign in') : t('Verify')}
        </Button>
        {step === 'totp' && (
          <Button
            variant="ghost"
            className="w-full"
            icon={<ArrowLeft className="size-4" />}
            onClick={() => {
              setStep('password');
              setCode('');
              setError(null);
            }}
          >
            {t('Back')}
          </Button>
        )}
      </form>
    </AuthLayout>
  );
}
