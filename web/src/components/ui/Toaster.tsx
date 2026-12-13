import { clsx } from 'clsx';
import { CircleCheck, CircleExclamationPoint, Info, LoaderCircle, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { t } from '@/i18n';
import { useToasts, type Toast } from '@/stores/toasts';

function ToastItem({ toast }: { toast: Toast }) {
  const dismiss = useToasts((s) => s.dismiss);
  const [paused, setPaused] = useState(false);
  const remaining = useRef(toast.duration);
  const started = useRef(0);

  useEffect(() => {
    remaining.current = toast.duration;
  }, [toast.duration, toast.kind]);

  useEffect(() => {
    if (!toast.duration || paused) return;
    started.current = Date.now();
    const timer = setTimeout(() => dismiss(toast.id), remaining.current);
    return () => {
      clearTimeout(timer);
      remaining.current -= Date.now() - started.current;
    };
  }, [toast.duration, toast.id, toast.kind, paused, dismiss]);

  const icon = {
    success: <CircleCheck className="size-4.5 text-running" aria-hidden />,
    error: <CircleExclamationPoint className="size-4.5 text-crashed" aria-hidden />,
    info: <Info className="size-4.5 text-sleeping" aria-hidden />,
    loading: <LoaderCircle className="size-4.5 animate-spin text-accent-text" aria-hidden />,
  }[toast.kind];

  return (
    <div
      role={toast.kind === 'error' ? 'alert' : 'status'}
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      className={clsx(
        'pointer-events-auto flex w-full animate-pop-in items-start gap-3 rounded-xl border bg-[#151922]/95 px-4 py-3 shadow-[0_12px_40px_-8px_rgba(0,0,0,.6)] backdrop-blur',
        toast.kind === 'error' ? 'border-[#5A1F24]' : 'border-border',
      )}
    >
      <span className="mt-0.5 shrink-0">{icon}</span>
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium text-text">{toast.title}</p>
        {toast.description && <p className="mt-0.5 text-[13px] break-words text-muted">{toast.description}</p>}
      </div>
      <button
        type="button"
        onClick={() => dismiss(toast.id)}
        className="-mt-0.5 -mr-1.5 flex size-7 shrink-0 items-center justify-center rounded-md text-muted hover:bg-raised hover:text-text"
        aria-label={t('Dismiss notification')}
      >
        <X className="size-3.5" />
      </button>
    </div>
  );
}

export function Toaster() {
  const toasts = useToasts((s) => s.toasts);
  return createPortal(
    <div
      aria-live="polite"
      className="pointer-events-none fixed right-0 bottom-0 z-[70] flex w-full max-w-[400px] flex-col gap-2 p-4 pb-[max(1rem,env(safe-area-inset-bottom))]"
    >
      {toasts.map((x) => (
        <ToastItem key={x.id} toast={x} />
      ))}
    </div>,
    document.body,
  );
}
