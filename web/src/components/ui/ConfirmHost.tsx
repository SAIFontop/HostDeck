import { TriangleExclamationPoint } from 'lucide-react';
import { useState } from 'react';
import { t } from '@/i18n';
import { useConfirmStore } from '@/stores/ui';
import { Button } from './Button';
import { Dialog } from './Dialog';
import { TextField } from './Field';

export function ConfirmHost() {
  const current = useConfirmStore((s) => s.current);
  const close = useConfirmStore((s) => s.close);
  return current ? <ConfirmDialog key={current.title + String(current.typeToConfirm)} {...current} close={close} /> : null;
}

function ConfirmDialog({
  title,
  description,
  confirmLabel,
  cancelLabel,
  danger,
  typeToConfirm,
  close,
}: NonNullable<ReturnType<typeof useConfirmStore.getState>['current']> & { close: (ok: boolean) => void }) {
  const [typed, setTyped] = useState('');
  const blocked = !!typeToConfirm && typed.trim() !== typeToConfirm;
  return (
    <Dialog
      open
      onClose={() => close(false)}
      size="sm"
      title={
        <span className="flex items-center gap-2.5">
          {danger && (
            <span className="flex size-7 items-center justify-center rounded-lg bg-[#2A0F12] text-crashed">
              <TriangleExclamationPoint className="size-4" aria-hidden />
            </span>
          )}
          {title}
        </span>
      }
      footer={
        <>
          <Button variant="ghost" onClick={() => close(false)} data-autofocus={!typeToConfirm || undefined}>
            {cancelLabel ?? t('Cancel')}
          </Button>
          <Button variant={danger ? 'danger' : 'primary'} disabled={blocked} onClick={() => close(true)}>
            {confirmLabel ?? t('Confirm')}
          </Button>
        </>
      }
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (!blocked) close(true);
        }}
        className="space-y-4"
      >
        {description && <div className="text-sm leading-relaxed text-muted">{description}</div>}
        {typeToConfirm && (
          <TextField
            data-autofocus
            label={
              <>
                {t('Type')} <span className="font-mono text-text">{typeToConfirm}</span> {t('to confirm')}
              </>
            }
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
            autoComplete="off"
            spellCheck={false}
          />
        )}
      </form>
    </Dialog>
  );
}
