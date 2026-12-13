import { clsx } from 'clsx';
import { Check, ChevronDown, Eye, EyeOff } from 'lucide-react';
import {
  forwardRef,
  useId,
  useState,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from 'react';
import { t } from '@/i18n';

type FieldShellProps = {
  id: string;
  label?: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  required?: boolean;
  className?: string;
  children: ReactNode;
  labelAside?: ReactNode;
};

export function FieldShell({ id, label, hint, error, required, className, children, labelAside }: FieldShellProps) {
  return (
    <div className={className}>
      {label && (
        <div className="mb-1.5 flex items-baseline justify-between gap-3">
          <label htmlFor={id} className="text-[13px] font-medium text-text">
            {label}
            {required && (
              <span className="ml-1 text-crashed" aria-hidden>
                *
              </span>
            )}
          </label>
          {labelAside}
        </div>
      )}
      {children}
      {error ? (
        <p id={`${id}-error`} className="mt-1.5 text-xs text-crashed" role="alert">
          {error}
        </p>
      ) : hint ? (
        <p id={`${id}-hint`} className="hint">
          {hint}
        </p>
      ) : null}
    </div>
  );
}

export type TextFieldProps = InputHTMLAttributes<HTMLInputElement> & {
  label?: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  mono?: boolean;
  leading?: ReactNode;
  trailing?: ReactNode;
  wrapperClassName?: string;
  labelAside?: ReactNode;
};

export const TextField = forwardRef<HTMLInputElement, TextFieldProps>(function TextField(
  { label, hint, error, mono, leading, trailing, className, wrapperClassName, id, required, labelAside, type, ...rest },
  ref,
) {
  const auto = useId();
  const fid = id ?? auto;
  const [reveal, setReveal] = useState(false);
  const isPassword = type === 'password';
  const input = (
    <input
      ref={ref}
      id={fid}
      type={isPassword && reveal ? 'text' : type}
      required={required}
      aria-invalid={error ? true : undefined}
      aria-describedby={error ? `${fid}-error` : hint ? `${fid}-hint` : undefined}
      className={clsx('field', mono && 'font-mono text-[13px]', (leading || trailing || isPassword) && 'pl-0 pr-0 border-0 bg-transparent min-h-0 h-full focus:ring-0 hover:border-0', className)}
      {...rest}
    />
  );
  return (
    <FieldShell id={fid} label={label} hint={hint} error={error} required={required} className={wrapperClassName} labelAside={labelAside}>
      {leading || trailing || isPassword ? (
        <div
          className={clsx(
            'flex h-10 items-center gap-2 rounded-control border bg-[#0f1117] px-3 transition-colors focus-within:ring-2',
            error
              ? 'border-crashed/70 focus-within:ring-crashed/25'
              : 'border-border hover:border-[#323845] focus-within:border-accent focus-within:ring-accent/30',
          )}
        >
          {leading && <span className="flex shrink-0 text-muted">{leading}</span>}
          <div className="h-full min-w-0 flex-1">{input}</div>
          {trailing}
          {isPassword && (
            <button
              type="button"
              onClick={() => setReveal((r) => !r)}
              className="-mr-1 flex size-7 shrink-0 items-center justify-center rounded-md text-muted hover:bg-raised hover:text-text"
              aria-label={reveal ? t('Hide password') : t('Show password')}
              aria-pressed={reveal}
            >
              {reveal ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
            </button>
          )}
        </div>
      ) : (
        input
      )}
    </FieldShell>
  );
});

export type SelectFieldProps = SelectHTMLAttributes<HTMLSelectElement> & {
  label?: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  options: { value: string; label: string }[];
  wrapperClassName?: string;
};

export function SelectField({ label, hint, error, options, className, wrapperClassName, id, required, ...rest }: SelectFieldProps) {
  const auto = useId();
  const fid = id ?? auto;
  return (
    <FieldShell id={fid} label={label} hint={hint} error={error} required={required} className={wrapperClassName}>
      <div className="relative">
        <select
          id={fid}
          required={required}
          aria-invalid={error ? true : undefined}
          className={clsx('field appearance-none pr-9', className)}
          {...rest}
        >
          {options.map((o) => (
            <option key={o.value} value={o.value} className="bg-surface">
              {o.label}
            </option>
          ))}
        </select>
        <ChevronDown className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-muted" aria-hidden />
      </div>
    </FieldShell>
  );
}

export type TextAreaProps = TextareaHTMLAttributes<HTMLTextAreaElement> & { label?: ReactNode; hint?: ReactNode; error?: ReactNode };
export function TextArea({ label, hint, error, className, id, ...rest }: TextAreaProps) {
  const auto = useId();
  const fid = id ?? auto;
  return (
    <FieldShell id={fid} label={label} hint={hint} error={error}>
      <textarea id={fid} className={clsx('field min-h-24 py-2', className)} {...rest} />
    </FieldShell>
  );
}

export function Switch({
  checked,
  onChange,
  label,
  description,
  disabled,
  id,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  label: ReactNode;
  description?: ReactNode;
  disabled?: boolean;
  id?: string;
}) {
  const auto = useId();
  const fid = id ?? auto;
  return (
    <div className="flex items-start justify-between gap-4">
      <div className="min-w-0">
        <label htmlFor={fid} className="text-sm font-medium text-text">
          {label}
        </label>
        {description && (
          <p id={`${fid}-d`} className="mt-0.5 text-[13px] text-muted">
            {description}
          </p>
        )}
      </div>
      <button
        id={fid}
        type="button"
        role="switch"
        aria-checked={checked}
        aria-describedby={description ? `${fid}-d` : undefined}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={clsx(
          'relative mt-0.5 inline-flex h-6 w-11 shrink-0 items-center rounded-full border transition-colors disabled:opacity-50',
          checked ? 'border-accent bg-accent' : 'border-border bg-raised',
        )}
      >
        <span
          className={clsx(
            'inline-block size-4.5 rounded-full bg-white shadow transition-transform',
            checked ? 'translate-x-[22px]' : 'translate-x-[3px]',
          )}
        />
      </button>
    </div>
  );
}

export function Checkbox({
  checked,
  onChange,
  label,
  description,
  id,
  disabled,
  className,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  label: ReactNode;
  description?: ReactNode;
  id?: string;
  disabled?: boolean;
  className?: string;
}) {
  const auto = useId();
  const fid = id ?? auto;
  return (
    <label htmlFor={fid} className={clsx('group flex cursor-pointer items-start gap-3', disabled && 'cursor-not-allowed opacity-60', className)}>
      <span className="relative mt-0.5 flex size-5 shrink-0 items-center justify-center">
        <input
          id={fid}
          type="checkbox"
          checked={checked}
          disabled={disabled}
          onChange={(e) => onChange(e.target.checked)}
          className="peer absolute inset-0 cursor-pointer appearance-none rounded-[6px] border border-[#3a4150] bg-[#0f1117] transition-colors checked:border-accent checked:bg-accent hover:border-accent-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-text"
        />
        <Check className="pointer-events-none relative size-3.5 text-white opacity-0 peer-checked:opacity-100" strokeWidth={3} aria-hidden />
      </span>
      <span className="min-w-0">
        <span className="text-sm text-text">{label}</span>
        {description && <span className="mt-0.5 block text-[13px] text-muted">{description}</span>}
      </span>
    </label>
  );
}

export function Slider({
  label,
  value,
  min,
  max,
  step,
  onChange,
  format,
  recommended,
  hint,
  minimum,
}: {
  label: string;
  value: number;
  min: number;
  max: number;
  step: number;
  onChange: (v: number) => void;
  format: (v: number) => string;
  recommended?: number;
  minimum?: number;
  hint?: ReactNode;
}) {
  const id = useId();
  const p = (v: number) => ((v - min) / (max - min)) * 100;
  const fill = p(value);
  return (
    <div>
      <div className="mb-2 flex items-baseline justify-between gap-3">
        <label htmlFor={id} className="text-[13px] font-medium text-text">
          {label}
        </label>
        <output htmlFor={id} className="font-mono text-[13px] font-semibold text-text tabular-nums">
          {format(value)}
        </output>
      </div>
      <div className="relative h-5">
        <div className="absolute top-1/2 h-1.5 w-full -translate-y-1/2 rounded-full bg-line" />
        {minimum !== undefined && minimum > min && (
          <div
            className="absolute top-1/2 h-1.5 -translate-y-1/2 rounded-l-full bg-crashed/25"
            style={{ width: `${p(minimum)}%` }}
            aria-hidden
          />
        )}
        <div className="absolute top-1/2 h-1.5 -translate-y-1/2 rounded-full bg-accent" style={{ width: `${fill}%` }} />
        {recommended !== undefined && recommended >= min && recommended <= max && (
          <button
            type="button"
            tabIndex={-1}
            onClick={() => onChange(recommended)}
            className="absolute top-1/2 z-10 h-3.5 w-0.5 -translate-x-1/2 -translate-y-1/2 rounded bg-accent-text/80"
            style={{ left: `${p(recommended)}%` }}
            title={t('Recommended: {v}', { v: format(recommended) })}
            aria-hidden
          />
        )}
        <input
          id={id}
          type="range"
          min={min}
          max={max}
          step={step}
          value={value}
          onChange={(e) => onChange(Number(e.target.value))}
          aria-valuetext={format(value)}
          className="range-input absolute inset-0 z-20 w-full cursor-pointer appearance-none bg-transparent"
        />
      </div>
      {hint && <div className="mt-1.5 text-xs text-muted">{hint}</div>}
    </div>
  );
}
