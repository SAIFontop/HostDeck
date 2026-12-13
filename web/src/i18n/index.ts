/**
 * Minimal gettext-style i18n.
 *
 * Every UI string goes through `t()` with its English text as the message id, so the English
 * catalog is the source code itself. A translation is a catalog mapping English ids to the
 * target language (see `catalogs`), loaded with `setLocale()`. Variables use `{name}`.
 * Plural forms: `t.plural(n, '{n} server', '{n} servers')`.
 */

type Vars = Record<string, string | number>;
type Catalog = Record<string, string>;

const catalogs: Partial<Record<string, () => Promise<Catalog>>> = {
  // ar: () => import('./ar.json').then((m) => m.default),
};

let current: Catalog = {};
let locale = 'en';

function interpolate(s: string, vars?: Vars): string {
  if (!vars) return s;
  return s.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k]) : m));
}

export function t(id: string, vars?: Vars): string {
  return interpolate(current[id] ?? id, vars);
}

t.plural = (n: number, one: string, other: string, vars?: Vars): string => {
  const rule = new Intl.PluralRules(locale).select(n);
  const id = rule === 'one' ? one : other;
  return t(id, { n: n.toLocaleString(locale), ...vars });
};

export async function setLocale(next: string): Promise<void> {
  const load = catalogs[next];
  current = load ? await load() : {};
  locale = load ? next : 'en';
  document.documentElement.lang = locale;
  document.documentElement.dir = ['ar', 'he', 'fa', 'ur'].includes(locale) ? 'rtl' : 'ltr';
}

export const getLocale = () => locale;
