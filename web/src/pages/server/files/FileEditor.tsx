import Editor, { type OnMount } from '@monaco-editor/react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Save, WrapText } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { errorMessage } from '@/api/client';
import { filesApi } from '@/api/endpoints';
import { qk } from '@/api/queries';
import { Button } from '@/components/ui/Button';
import { Dialog } from '@/components/ui/Dialog';
import { ErrorState, Kbd, Spinner } from '@/components/ui/Feedback';
import { t } from '@/i18n';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';
import { languageFor } from './monacoSetup';

/** Monaco editor in a full-size dialog. Default export so it can be lazy-loaded. */
export default function FileEditor({ serverId, path, onClose }: { serverId: string; path: string; onClose: () => void }) {
  const qc = useQueryClient();
  const file = useQuery({ queryKey: qk.file(serverId, path), queryFn: () => filesApi.read(serverId, path), staleTime: 0, gcTime: 0 });
  const [value, setValue] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [wrap, setWrap] = useState(false);
  const saveRef = useRef<() => void>(() => {});
  const name = path.split('/').pop() ?? path;
  const original = file.data ?? '';
  const current = value ?? original;
  const dirty = value !== null && value !== original;

  const save = async () => {
    if (!dirty || saving) return;
    setSaving(true);
    try {
      await filesApi.write(serverId, path, current);
      qc.setQueryData(qk.file(serverId, path), current);
      setValue(null);
      void qc.invalidateQueries({ queryKey: ['servers', serverId, 'files'] });
      toast.success(t('Saved {name}', { name }));
    } catch (e) {
      toast.error(t('Could not save {name}', { name }), errorMessage(e));
    } finally {
      setSaving(false);
    }
  };
  useEffect(() => {
    saveRef.current = () => void save();
  });

  const close = async () => {
    if (dirty && !(await confirm({ title: t('Discard changes?'), description: t('Your edits to {name} are not saved.', { name }), confirmLabel: t('Discard'), danger: true }))) return;
    onClose();
  };

  const onMount: OnMount = (editor, monaco) => {
    editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => saveRef.current());
    editor.focus();
  };

  useEffect(() => {
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      if (dirty) e.preventDefault();
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [dirty]);

  return (
    <Dialog
      open
      onClose={close}
      size="full"
      title={
        <span className="flex items-center gap-2">
          <span className="font-mono text-sm">{name}</span>
          {dirty && <span className="size-2 rounded-full bg-starting" title={t('Unsaved changes')} aria-label={t('Unsaved changes')} />}
        </span>
      }
      description={<span className="font-mono text-xs">{path}</span>}
      bodyClassName="p-0 flex flex-col"
      footer={
        <>
          <span className="mr-auto hidden items-center gap-1.5 text-xs text-faint sm:flex">
            <Kbd>Ctrl</Kbd>
            <Kbd>S</Kbd> {t('to save')} · {languageFor(name)}
          </span>
          <Button variant="ghost" size="sm" icon={<WrapText className="size-4" />} aria-pressed={wrap} onClick={() => setWrap((w) => !w)}>
            {wrap ? t('Wrap on') : t('Wrap off')}
          </Button>
          <Button variant="ghost" onClick={close}>
            {t('Close')}
          </Button>
          <Button variant="primary" icon={<Save className="size-4" />} disabled={!dirty} loading={saving} onClick={save}>
            {t('Save')}
          </Button>
        </>
      }
    >
      <div className="min-h-[60vh] flex-1 bg-console">
        {file.isPending ? (
          <div className="flex h-full min-h-[50vh] items-center justify-center">
            <Spinner label={t('Opening {name}…', { name })} />
          </div>
        ) : file.error ? (
          <ErrorState error={file.error} onRetry={() => void file.refetch()} title={t("Couldn't open this file")} />
        ) : (
          <Editor
            height="100%"
            theme="hostdeck"
            path={`hostdeck://${serverId}${path}`}
            defaultLanguage={languageFor(name)}
            value={current}
            onChange={(v) => setValue(v ?? '')}
            onMount={onMount}
            loading={<Spinner label={t('Loading editor…')} />}
            options={{
              fontFamily: "'JetBrains Mono Variable', 'JetBrains Mono', Consolas, monospace",
              fontSize: 13,
              lineHeight: 20,
              minimap: { enabled: false },
              scrollBeyondLastLine: false,
              wordWrap: wrap ? 'on' : 'off',
              renderWhitespace: 'selection',
              smoothScrolling: true,
              padding: { top: 12, bottom: 12 },
              automaticLayout: true,
              tabSize: 2,
            }}
          />
        )}
      </div>
    </Dialog>
  );
}
