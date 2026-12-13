import { useQuery } from '@tanstack/react-query';
import { api } from '@/api/client';
import type { BlueprintVariable } from '@/api/types';
import { SelectField } from '@/components/ui/Field';
import { t } from '@/i18n';

type Props = {
  blueprintId: string;
  variable: BlueprintVariable;
  value: string | undefined;
  onChange: (value: string) => void;
};

/**
 * Select for a blueprint variable. Static `options` are used when present; otherwise the
 * list is fetched from GET /api/blueprints/{id}/variables/{key}/options (dynamic sources such
 * as Minecraft or Cfx artifact versions). The current value and the default always stay selectable.
 */
export function VariableSelect({ blueprintId, variable: v, value, onChange }: Props) {
  const isStatic = (v.options?.length ?? 0) > 0;
  const q = useQuery({
    queryKey: ['blueprint-options', blueprintId, v.key],
    queryFn: () => api<string[]>(`/blueprints/${encodeURIComponent(blueprintId)}/variables/${encodeURIComponent(v.key)}/options`),
    enabled: !isStatic,
    staleTime: 10 * 60_000,
    retry: 1,
  });
  const list = isStatic ? v.options! : (q.data ?? []);
  const merged = Array.from(new Set([v.default, value, ...list].filter((o): o is string => !!o)));
  const hint = q.isLoading ? t('Loading versions…') : q.isError ? t('Could not load the version list, the default is used.') : v.description;
  return (
    <SelectField
      label={v.label}
      hint={hint}
      value={value ?? v.default}
      onChange={(e) => onChange(e.target.value)}
      options={merged.map((o) => ({ value: o, label: o }))}
      required={v.required}
    />
  );
}
