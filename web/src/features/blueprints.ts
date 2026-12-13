import { useMemo } from 'react';
import { useBlueprints } from '@/api/queries';
import type { Blueprint } from '@/api/types';

export function useBlueprintMap(): Map<string, Blueprint> {
  const { data } = useBlueprints();
  return useMemo(() => new Map((data ?? []).map((b) => [b.id, b])), [data]);
}
