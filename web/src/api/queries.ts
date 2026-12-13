import { QueryCache, QueryClient, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError, errorMessage } from './client';
import {
  authApi,
  backupsApi,
  filesApi,
  schedulesApi,
  serversApi,
  systemApi,
  usersApi,
  type ServerPatch,
} from './endpoints';
import type { Server, ServerStatus, Stats } from './types';
import { toast } from '@/stores/toasts';

export const qk = {
  me: ['me'] as const,
  setup: ['setup'] as const,
  sessions: ['sessions'] as const,
  users: ['users'] as const,
  system: ['system'] as const,
  blueprints: ['blueprints'] as const,
  keys: ['keys'] as const,
  audit: (limit: number) => ['audit', limit] as const,
  servers: ['servers'] as const,
  server: (id: string) => ['servers', id] as const,
  files: (id: string, path: string) => ['servers', id, 'files', path] as const,
  file: (id: string, path: string) => ['servers', id, 'file', path] as const,
  backups: (id: string) => ['servers', id, 'backups'] as const,
  schedules: (id: string) => ['servers', id, 'schedules'] as const,
};

export const queryClient = new QueryClient({
  queryCache: new QueryCache(),
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      refetchOnWindowFocus: false,
      retry: (count, err) => {
        if (err instanceof ApiError && err.status >= 400 && err.status < 500) return false;
        return count < 2;
      },
    },
    mutations: {
      onError: (err) => {
        if (err instanceof ApiError && err.code === 'unauthorized') return;
        toast.error(errorMessage(err));
      },
    },
  },
});

/** Patch a server everywhere it is cached (list + detail). */
export function patchServerCache(id: string, patch: Partial<Server> | ((s: Server) => Partial<Server>)) {
  const apply = (s: Server): Server => ({ ...s, ...(typeof patch === 'function' ? patch(s) : patch) });
  queryClient.setQueryData<Server[]>(qk.servers, (list) => list?.map((s) => (s.id === id ? apply(s) : s)));
  queryClient.setQueryData<Server>(qk.server(id), (s) => (s ? apply(s) : s));
}

export function setServerStatus(id: string, status: ServerStatus) {
  patchServerCache(id, (s) => ({
    status,
    stats: status === 'running' || status === 'starting' ? s.stats : null,
  }));
}

export function setServerStats(id: string, stats: Stats) {
  patchServerCache(id, { stats });
}

// ---- queries ----
export const useServers = () => useQuery({ queryKey: qk.servers, queryFn: serversApi.list, staleTime: 30_000 });
export const useServer = (id: string) =>
  useQuery({
    queryKey: qk.server(id),
    queryFn: () => serversApi.get(id),
    initialData: () => queryClient.getQueryData<Server[]>(qk.servers)?.find((s) => s.id === id),
    initialDataUpdatedAt: () => queryClient.getQueryState(qk.servers)?.dataUpdatedAt,
  });
export const useBlueprints = () =>
  useQuery({ queryKey: qk.blueprints, queryFn: systemApi.blueprints, staleTime: 5 * 60_000 });
export const useSystem = () => useQuery({ queryKey: qk.system, queryFn: systemApi.info, staleTime: 15_000 });
export const useKeys = () => useQuery({ queryKey: qk.keys, queryFn: systemApi.keys });
export const useUsers = (enabled = true) => useQuery({ queryKey: qk.users, queryFn: usersApi.list, enabled });
export const useSessions = () =>
  useQuery({ queryKey: qk.sessions, queryFn: authApi.sessions, refetchInterval: 60_000 });
export const useAudit = (limit = 100) =>
  useQuery({ queryKey: qk.audit(limit), queryFn: () => systemApi.audit(limit) });

export const useFiles = (id: string, path: string) =>
  useQuery({ queryKey: qk.files(id, path), queryFn: () => filesApi.list(id, path), staleTime: 5_000 });
export const useBackups = (id: string) =>
  useQuery({
    queryKey: qk.backups(id),
    queryFn: () => backupsApi.list(id),
    refetchInterval: (q) => (q.state.data?.some((b) => b.status === 'creating') ? 2_000 : false),
  });
export const useSchedules = (id: string) =>
  useQuery({ queryKey: qk.schedules(id), queryFn: () => schedulesApi.list(id) });

// ---- mutations ----
export function useUpdateServer(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (patch: ServerPatch) => serversApi.update(id, patch),
    onSuccess: (server) => {
      qc.setQueryData(qk.server(id), server);
      qc.setQueryData<Server[]>(qk.servers, (list) => list?.map((s) => (s.id === id ? server : s)));
    },
  });
}
