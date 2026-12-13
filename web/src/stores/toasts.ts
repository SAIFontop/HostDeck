import { create } from 'zustand';

export type ToastKind = 'success' | 'error' | 'info' | 'loading';
export type Toast = { id: number; kind: ToastKind; title: string; description?: string; duration: number };

type ToastState = {
  toasts: Toast[];
  push: (t: Omit<Toast, 'id' | 'duration'> & { duration?: number }) => number;
  update: (id: number, t: Partial<Omit<Toast, 'id'>>) => void;
  dismiss: (id: number) => void;
};

let seq = 1;

export const useToasts = create<ToastState>((set) => ({
  toasts: [],
  push: (t) => {
    const id = seq++;
    const duration = t.duration ?? (t.kind === 'error' ? 6000 : t.kind === 'loading' ? 0 : 3500);
    set((s) => ({ toasts: [...s.toasts.slice(-4), { ...t, id, duration }] }));
    return id;
  },
  update: (id, t) =>
    set((s) => ({
      toasts: s.toasts.map((x) =>
        x.id === id ? { ...x, ...t, duration: t.duration ?? (t.kind && t.kind !== 'loading' ? 3500 : x.duration) } : x,
      ),
    })),
  dismiss: (id) => set((s) => ({ toasts: s.toasts.filter((x) => x.id !== id) })),
}));

const push = (kind: ToastKind) => (title: string, description?: string) =>
  useToasts.getState().push({ kind, title, description });

export const toast = {
  success: push('success'),
  error: push('error'),
  info: push('info'),
  loading: push('loading'),
  update: (id: number, t: Partial<Omit<Toast, 'id'>>) => useToasts.getState().update(id, t),
  dismiss: (id: number) => useToasts.getState().dismiss(id),
  /** Show a loading toast while `p` runs, then success or error. */
  async promise<T>(p: Promise<T>, msgs: { loading: string; success: string; error?: string }): Promise<T> {
    const id = useToasts.getState().push({ kind: 'loading', title: msgs.loading });
    try {
      const r = await p;
      useToasts.getState().update(id, { kind: 'success', title: msgs.success });
      return r;
    } catch (e) {
      useToasts.getState().update(id, {
        kind: 'error',
        title: msgs.error ?? 'Failed',
        description: e instanceof Error ? e.message : undefined,
        duration: 6000,
      });
      throw e;
    }
  },
};
