import { useState, type ReactNode } from 'react';
import { t } from '@/i18n';
import { Button } from './Button';
import { Dialog } from './Dialog';
import { TextField } from './Field';

/** Single-input dialog (rename, new folder…). `validate` returns an error message or null. */
export function PromptDialog({
  title,
  description,
  label,
  initial = '',
  confirmLabel,
  validate,
  onSubmit,
  onClose,
  selectBaseName,
  mono,
}: {
  title: string;
  description?: ReactNode;
  label: string;
  initial?: string;
  confirmLabel: string;
  validate?: (v: string) => string | null;
  onSubmit: (v: string) => Promise<void> | void;
  onClose: () => void;
  selectBaseName?: boolean;
  mono?: boolean;
}) {
  const [value, setValue] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [touched, setTouched] = useState(false);
  const error = touched ? validate?.(value) ?? null : null;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setTouched(true);
    if (validate?.(value)) return;
    setBusy(true);
    try {
      await onSubmit(value);
      onClose();
    } catch {
      /* caller toasts */
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      size="sm"
      title={title}
      description={description}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('Cancel')}
          </Button>
          <Button variant="primary" type="submit" form="prompt-form" loading={busy}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <form id="prompt-form" onSubmit={submit}>
        <TextField
          label={label}
          value={value}
          mono={mono}
          onChange={(e) => {
            setValue(e.target.value);
            setTouched(true);
          }}
          error={error}
          autoComplete="off"
          spellCheck={false}
          data-autofocus
          onFocus={(e) => {
            if (selectBaseName) {
              const dot = e.target.value.lastIndexOf('.');
              e.target.setSelectionRange(0, dot > 0 ? dot : e.target.value.length);
            } else e.target.select();
          }}
        />
      </form>
    </Dialog>
  );
}
