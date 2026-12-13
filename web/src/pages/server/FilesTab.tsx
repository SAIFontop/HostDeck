import { useQueryClient } from '@tanstack/react-query';
import { clsx } from 'clsx';
import {
  ChevronRight,
  Download,
  EllipsisVertical,
  File,
  FileArchive,
  FileCode,
  FileText,
  Folder,
  FolderPlus,
  FilePlus,
  FolderOpen,
  House,
  Pencil,
  RefreshCw,
  SquarePen,
  Trash,
  Upload,
} from 'lucide-react';
import { lazy, Suspense, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router';
import { errorMessage } from '@/api/client';
import { filesApi } from '@/api/endpoints';
import { useFiles } from '@/api/queries';
import type { FileEntry, Server } from '@/api/types';
import { Button, IconButton } from '@/components/ui/Button';
import { EmptyState, ErrorState, Skeleton, Spinner } from '@/components/ui/Feedback';
import { Menu } from '@/components/ui/Menu';
import { PromptDialog } from '@/components/ui/PromptDialog';
import { t } from '@/i18n';
import { downloadUrl } from '@/lib/download';
import { formatBytes, formatDateTime, timeAgo } from '@/lib/format';
import { toast } from '@/stores/toasts';
import { confirm } from '@/stores/ui';

const FileEditor = lazy(() => import('./files/FileEditor'));

const TEXT_EXT = /\.(txt|cfg|conf|ini|json|jsonc|ya?ml|properties|toml|lua|js|mjs|ts|sh|bat|cmd|ps1|md|log|xml|html|css|csv|env|sql|py|java|cs|gitignore|lang|mcmeta|secret|motd)$/i;
const ARCHIVE_EXT = /\.(zip|tar|gz|tgz|xz|zst|7z|rar|jar|pak|vpk)$/i;
const CODE_EXT = /\.(lua|js|mjs|ts|json|ya?ml|toml|sh|ps1|py|java|cs|xml|html|css)$/i;
const MAX_EDIT = 5 * 1024 * 1024;

const isEditable = (f: FileEntry) => !f.isDir && f.size <= MAX_EDIT && (TEXT_EXT.test(f.name) || !/\.[^.]+$/.test(f.name));

function FileIcon({ f }: { f: FileEntry }) {
  if (f.isDir) return <Folder className="size-[18px] text-starting" fill="currentColor" fillOpacity={0.18} aria-hidden />;
  if (ARCHIVE_EXT.test(f.name)) return <FileArchive className="size-[18px] text-[#c4a7ff]" aria-hidden />;
  if (CODE_EXT.test(f.name)) return <FileCode className="size-[18px] text-sleeping" aria-hidden />;
  if (TEXT_EXT.test(f.name)) return <FileText className="size-[18px] text-muted" aria-hidden />;
  return <File className="size-[18px] text-faint" aria-hidden />;
}

const join = (dir: string, name: string) => (dir === '/' ? '' : dir) + '/' + name;
const validName = (v: string) => {
  const s = v.trim();
  if (!s) return t('Enter a name.');
  if (/[/\\]/.test(s)) return t('Names can’t contain slashes.');
  if (s === '.' || s === '..') return t('That name is reserved.');
  return null;
};

type Prompt = { kind: 'mkdir' } | { kind: 'newfile' } | { kind: 'rename'; entry: FileEntry };

export function FilesTab({ server }: { server: Server }) {
  const [params, setParams] = useSearchParams();
  const path = params.get('path') || '/';
  const files = useFiles(server.id, path);
  const qc = useQueryClient();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [editing, setEditing] = useState<string | null>(null);
  const [prompt, setPrompt] = useState<Prompt | null>(null);
  const [dragging, setDragging] = useState(false);
  const [uploading, setUploading] = useState<{ count: number; size: number } | null>(null);
  const dragDepth = useRef(0);
  const fileInput = useRef<HTMLInputElement>(null);

  const entries = useMemo(() => files.data ?? [], [files.data]);
  const crumbs = path.split('/').filter(Boolean);
  const visibleSelected = entries.filter((e) => selected.has(e.name));

  const go = (p: string) => {
    setSelected(new Set());
    const next = new URLSearchParams(params);
    if (p === '/') next.delete('path');
    else next.set('path', p);
    setParams(next);
  };
  const refresh = () => qc.invalidateQueries({ queryKey: ['servers', server.id, 'files'] });

  const upload = async (list: File[]) => {
    if (!list.length) return;
    const size = list.reduce((a, f) => a + f.size, 0);
    setUploading({ count: list.length, size });
    try {
      await filesApi.upload(server.id, path, list);
      toast.success(t.plural(list.length, 'Uploaded {n} file', 'Uploaded {n} files'), formatBytes(size));
      await refresh();
    } catch (e) {
      toast.error(t('Upload failed'), errorMessage(e));
    } finally {
      setUploading(null);
    }
  };

  const remove = async (names: string[]) => {
    const ok = await confirm({
      title: names.length === 1 ? t('Delete {name}?', { name: names[0] }) : t('Delete {n} items?', { n: names.length }),
      description: t('This permanently deletes them from the server folder. Folders are deleted with everything inside. This can’t be undone; restore a backup if you need them back.'),
      confirmLabel: t('Delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      await filesApi.remove(server.id, names.map((n) => join(path, n)));
      toast.success(names.length === 1 ? t('Deleted {name}', { name: names[0] }) : t('Deleted {n} items', { n: names.length }));
      setSelected(new Set());
      await refresh();
    } catch (e) {
      toast.error(t('Delete failed'), errorMessage(e));
    }
  };

  const open = (f: FileEntry) => {
    if (f.isDir) go(join(path, f.name));
    else if (isEditable(f)) setEditing(join(path, f.name));
    else void download(f);
  };

  const download = async (f: FileEntry) => {
    try {
      await downloadUrl(filesApi.downloadUrl(server.id, join(path, f.name)), f.name);
    } catch (e) {
      toast.error(t('Download failed'), errorMessage(e));
    }
  };

  const toggle = (name: string) =>
    setSelected((prev) => {
      const n = new Set(prev);
      if (n.has(name)) n.delete(name);
      else n.add(name);
      return n;
    });
  const allSelected = entries.length > 0 && visibleSelected.length === entries.length;

  return (
    <section
      aria-label={t('Files')}
      className="card relative overflow-hidden"
      onDragEnter={(e) => {
        if (!e.dataTransfer.types.includes('Files')) return;
        e.preventDefault();
        dragDepth.current++;
        setDragging(true);
      }}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes('Files')) e.preventDefault();
      }}
      onDragLeave={() => {
        dragDepth.current = Math.max(0, dragDepth.current - 1);
        if (dragDepth.current === 0) setDragging(false);
      }}
      onDrop={(e) => {
        e.preventDefault();
        dragDepth.current = 0;
        setDragging(false);
        void upload(Array.from(e.dataTransfer.files));
      }}
    >
      {/* toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-3 py-2.5 sm:px-4">
        <nav aria-label={t('Folder path')} className="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto text-[13px]">
          <button
            type="button"
            onClick={() => go('/')}
            className={clsx('flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2 hover:bg-raised', crumbs.length === 0 ? 'font-semibold text-text' : 'text-muted')}
            aria-current={crumbs.length === 0 ? 'page' : undefined}
          >
            <House className="size-3.5" aria-hidden />
            <span>{t('Server root')}</span>
          </button>
          {crumbs.map((c, i) => {
            const p = '/' + crumbs.slice(0, i + 1).join('/');
            const last = i === crumbs.length - 1;
            return (
              <span key={p} className="flex shrink-0 items-center">
                <ChevronRight className="size-3.5 text-faint" aria-hidden />
                <button
                  type="button"
                  onClick={() => go(p)}
                  aria-current={last ? 'page' : undefined}
                  className={clsx('h-8 rounded-md px-2 font-mono text-[12.5px] hover:bg-raised', last ? 'font-semibold text-text' : 'text-muted')}
                >
                  {c}
                </button>
              </span>
            );
          })}
        </nav>
        <div className="flex flex-wrap items-center gap-1.5">
          {visibleSelected.length > 0 ? (
            <>
              <span className="mr-1 text-[13px] text-muted">{t('{n} selected', { n: visibleSelected.length })}</span>
              <Button size="sm" variant="ghost" onClick={() => setSelected(new Set())}>
                {t('Clear')}
              </Button>
              <Button size="sm" variant="subtle-danger" icon={<Trash className="size-3.5" />} onClick={() => remove(visibleSelected.map((x) => x.name))}>
                {t('Delete')}
              </Button>
            </>
          ) : (
            <>
              <IconButton size="sm" label={t('Refresh')} onClick={() => void refresh()}>
                <RefreshCw className={clsx('size-3.5', files.isFetching && 'animate-spin')} />
              </IconButton>
              <Button size="sm" icon={<FolderPlus className="size-3.5" />} onClick={() => setPrompt({ kind: 'mkdir' })}>
                <span className="max-sm:sr-only">{t('New folder')}</span>
              </Button>
              <Button size="sm" icon={<FilePlus className="size-3.5" />} onClick={() => setPrompt({ kind: 'newfile' })}>
                <span className="max-sm:sr-only">{t('New file')}</span>
              </Button>
              <Button size="sm" variant="primary" icon={<Upload className="size-3.5" />} onClick={() => fileInput.current?.click()} loading={!!uploading}>
                {t('Upload')}
              </Button>
              <input
                ref={fileInput}
                type="file"
                multiple
                className="hidden"
                onChange={(e) => {
                  void upload(Array.from(e.target.files ?? []));
                  e.target.value = '';
                }}
                aria-label={t('Choose files to upload')}
              />
            </>
          )}
        </div>
      </div>

      {uploading && (
        <div className="flex items-center gap-3 border-b border-accent-line bg-accent-soft px-4 py-2 text-[13px] text-[#c9c2fb]" role="status">
          <Spinner />
          {t.plural(uploading.count, 'Uploading {n} file ({size})…', 'Uploading {n} files ({size})…', { size: formatBytes(uploading.size) })}
        </div>
      )}

      {/* list */}
      {files.isPending ? (
        <div className="space-y-px p-2">
          {Array.from({ length: 7 }, (_, i) => (
            <div key={i} className="flex items-center gap-3 px-2 py-2.5">
              <Skeleton className="size-4" />
              <Skeleton className="h-3.5" style={{ width: `${30 + ((i * 17) % 40)}%` }} />
            </div>
          ))}
        </div>
      ) : files.error ? (
        <ErrorState error={files.error} onRetry={() => void files.refetch()} title={t("Couldn't open this folder")} />
      ) : entries.length === 0 ? (
        <EmptyState
          compact
          icon={<FolderOpen />}
          title={t('This folder is empty')}
          description={t('Drop files here or use Upload.')}
          action={
            path !== '/' && (
              <Button size="sm" onClick={() => go(path.slice(0, path.lastIndexOf('/')) || '/')}>
                {t('Go up')}
              </Button>
            )
          }
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[560px] text-[13px]">
            <thead>
              <tr className="border-b border-line text-left text-xs text-muted">
                <th className="w-10 py-2 pl-4">
                  <input
                    type="checkbox"
                    checked={allSelected}
                    ref={(el) => {
                      if (el) el.indeterminate = visibleSelected.length > 0 && !allSelected;
                    }}
                    onChange={() => setSelected(allSelected ? new Set() : new Set(entries.map((e) => e.name)))}
                    aria-label={t('Select all')}
                    className="size-4 accent-[#6655E0]"
                  />
                </th>
                <th className="py-2 font-medium">{t('Name')}</th>
                <th className="w-28 py-2 text-right font-medium">{t('Size')}</th>
                <th className="w-44 py-2 pl-6 font-medium max-sm:hidden">{t('Modified')}</th>
                <th className="w-12 py-2 pr-2">
                  <span className="sr-only">{t('Actions')}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {path !== '/' && (
                <tr className="border-b border-line hover:bg-raised/40">
                  <td />
                  <td colSpan={4} className="py-1">
                    <button type="button" onClick={() => go(path.slice(0, path.lastIndexOf('/')) || '/')} className="flex h-8 items-center gap-3 rounded px-1 font-mono text-muted hover:text-text">
                      <Folder className="size-[18px] text-faint" aria-hidden />
                      ..
                    </button>
                  </td>
                </tr>
              )}
              {entries.map((f) => {
                const sel = selected.has(f.name);
                return (
                  <tr key={f.name} className={clsx('group border-b border-line last:border-0', sel ? 'bg-accent-soft/60' : 'hover:bg-raised/40')}>
                    <td className="py-1 pl-4">
                      <input type="checkbox" checked={sel} onChange={() => toggle(f.name)} aria-label={t('Select {name}', { name: f.name })} className="size-4 accent-[#6655E0]" />
                    </td>
                    <td className="max-w-0 py-1">
                      <button
                        type="button"
                        onClick={() => open(f)}
                        className="flex h-9 w-full min-w-0 items-center gap-3 rounded px-1 text-left hover:text-accent-text"
                        title={f.isDir ? t('Open folder') : isEditable(f) ? t('Edit file') : t('Download file')}
                      >
                        <FileIcon f={f} />
                        <span className={clsx('truncate', f.isDir && 'font-medium')}>{f.name}</span>
                      </button>
                    </td>
                    <td className="py-1 text-right text-muted tabular-nums">{f.isDir ? '—' : formatBytes(f.size)}</td>
                    <td className="py-1 pl-6 text-muted max-sm:hidden" title={formatDateTime(f.modTime)}>
                      {timeAgo(f.modTime)}
                    </td>
                    <td className="py-1 pr-2 text-right">
                      <Menu
                        label={t('Actions for {name}', { name: f.name })}
                        trigger={(p) => (
                          <IconButton {...p} size="sm" label={t('Actions for {name}', { name: f.name })} className="opacity-70 group-hover:opacity-100">
                            <EllipsisVertical className="size-4" />
                          </IconButton>
                        )}
                        items={[
                          ...(f.isDir
                            ? [{ label: t('Open'), icon: <FolderOpen />, onSelect: () => open(f) }]
                            : [
                                ...(isEditable(f) ? [{ label: t('Edit'), icon: <SquarePen />, onSelect: () => setEditing(join(path, f.name)) }] : []),
                                { label: t('Download'), icon: <Download />, onSelect: () => void download(f) },
                              ]),
                          { label: t('Rename'), icon: <Pencil />, onSelect: () => setPrompt({ kind: 'rename', entry: f }) },
                          'separator',
                          { label: t('Delete'), icon: <Trash />, danger: true, onSelect: () => void remove([f.name]) },
                        ]}
                      />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {dragging && (
        <div className="pointer-events-none absolute inset-0 z-20 flex animate-fade-in items-center justify-center rounded-card border-2 border-dashed border-accent bg-accent-soft/90">
          <div className="text-center">
            <Upload className="mx-auto size-8 text-accent-text" aria-hidden />
            <p className="mt-3 font-semibold">{t('Drop to upload')}</p>
            <p className="mt-1 font-mono text-xs text-[#c9c2fb]">{path}</p>
          </div>
        </div>
      )}

      {prompt?.kind === 'mkdir' && (
        <PromptDialog
          title={t('New folder')}
          label={t('Folder name')}
          confirmLabel={t('Create folder')}
          validate={(v) => validName(v) ?? (entries.some((e) => e.name === v.trim()) ? t('Something with that name already exists.') : null)}
          onSubmit={async (v) => {
            try {
              await filesApi.mkdir(server.id, join(path, v.trim()));
              await refresh();
            } catch (e) {
              toast.error(t('Could not create folder'), errorMessage(e));
              throw e;
            }
          }}
          onClose={() => setPrompt(null)}
          mono
        />
      )}
      {prompt?.kind === 'newfile' && (
        <PromptDialog
          title={t('New file')}
          label={t('File name')}
          initial="new-file.txt"
          selectBaseName
          confirmLabel={t('Create and edit')}
          validate={(v) => validName(v) ?? (entries.some((e) => e.name === v.trim()) ? t('Something with that name already exists.') : null)}
          onSubmit={async (v) => {
            const p = join(path, v.trim());
            try {
              await filesApi.write(server.id, p, '');
              await refresh();
              setEditing(p);
            } catch (e) {
              toast.error(t('Could not create file'), errorMessage(e));
              throw e;
            }
          }}
          onClose={() => setPrompt(null)}
          mono
        />
      )}
      {prompt?.kind === 'rename' && (
        <PromptDialog
          title={t('Rename {name}', { name: prompt.entry.name })}
          label={t('New name')}
          initial={prompt.entry.name}
          selectBaseName={!prompt.entry.isDir}
          confirmLabel={t('Rename')}
          validate={(v) =>
            validName(v) ?? (v.trim() !== prompt.entry.name && entries.some((e) => e.name === v.trim()) ? t('Something with that name already exists.') : null)
          }
          onSubmit={async (v) => {
            if (v.trim() === prompt.entry.name) return;
            try {
              await filesApi.rename(server.id, join(path, prompt.entry.name), join(path, v.trim()));
              toast.success(t('Renamed to {name}', { name: v.trim() }));
              await refresh();
            } catch (e) {
              toast.error(t('Rename failed'), errorMessage(e));
              throw e;
            }
          }}
          onClose={() => setPrompt(null)}
          mono
        />
      )}
      {editing && (
        <Suspense
          fallback={
            <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60">
              <Spinner label={t('Loading editor…')} />
            </div>
          }
        >
          <FileEditor serverId={server.id} path={editing} onClose={() => setEditing(null)} />
        </Suspense>
      )}
    </section>
  );
}
