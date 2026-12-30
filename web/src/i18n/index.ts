// UI text layer.
//
// The UI ships in English only. The English source text is still the lookup
// key, so t("System logs") returns the string unchanged, and placeholders keep
// working: t("{count} lines", { count: 3 }) interpolates. Keeping t() as the
// single call shape leaves every component readable and lets a future locale be
// reintroduced here without touching the call sites.

export type Direction = "ltr" | "rtl";

/** Writing direction; Radix primitives read it through DirectionProvider. */
export const direction: Direction = "ltr";

/** BCP 47 tag for Intl / toLocaleString calls, e.g. date.toLocaleString(intlLocale). */
export const intlLocale = "en-US";

if (typeof document !== "undefined") {
  document.documentElement.lang = "en";
  document.documentElement.dir = direction;
}

export type TVars = Record<string, string | number>;

export function t(key: string, vars?: TVars): string {
  if (!vars) return key;
  return key.replace(/\{(\w+)\}/g, (m, name: string) => (Object.hasOwn(vars, name) ? String(vars[name]) : m));
}
