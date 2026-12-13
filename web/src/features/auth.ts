import { useQuery } from '@tanstack/react-query';
import { authApi, setupApi } from '@/api/endpoints';
import { qk } from '@/api/queries';
import type { User } from '@/api/types';

export const useSetupStatus = () =>
  useQuery({ queryKey: qk.setup, queryFn: setupApi.status, staleTime: Infinity, retry: 1 });

export const useMeQuery = (enabled = true) =>
  useQuery({ queryKey: qk.me, queryFn: authApi.me, enabled, staleTime: 5 * 60_000, retry: false });

/** The signed-in user. Only use inside the authenticated shell. */
export function useCurrentUser(): User {
  const { data } = useMeQuery();
  if (!data) throw new Error('useCurrentUser outside the authenticated shell');
  return data.user;
}

export const isAdmin = (u: User | undefined | null) => u?.role === 'owner' || u?.role === 'admin';
