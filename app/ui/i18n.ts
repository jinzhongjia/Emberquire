import { type MessageKey, messages } from "./messages";

export type Locale = keyof typeof messages;

let current: Locale = "zh-Hans";

export function setLocale(locale: Locale): void {
  current = locale;
}

export function locale(): Locale {
  return current;
}

/** Looks a message up, falling back to English, then to the key. Handles `{name}` and the
 * `{count, plural, one {…} other {…}}` shape the Go catalog uses (`#` is the count). */
export function t(key: MessageKey, args: Record<string, string | number> = {}): string {
  const raw: string = (messages[current] as Record<string, string>)[key] ?? messages.en[key] ?? key;
  return format(raw, args);
}

function format(raw: string, args: Record<string, string | number>): string {
  const plural = /\{(\w+), plural,((?:\s*\w+ \{[^}]*\})+)\s*\}/g;
  let out = raw.replace(plural, (_m, name: string, cases: string) => {
    const n = Number(args[name] ?? 0);
    const table: Record<string, string> = {};
    for (const c of cases.matchAll(/(\w+) \{([^}]*)\}/g)) table[c[1]] = c[2];
    const pick = n === 1 && table.one !== undefined ? table.one : (table.other ?? "");
    return pick.replace(/#/g, String(n));
  });
  out = out.replace(/\{(\w+)\}/g, (m, name: string) => (name in args ? String(args[name]) : m));
  return out;
}
