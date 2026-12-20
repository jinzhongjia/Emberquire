// Shared i18n runtime for Emberquire Web Cloud Shelf.
// Automatically loads every ../../locales/*.json catalog at build time, so
// adding a new language file requires zero code changes here.
type Catalog = Record<string, unknown>;

const rawModules = import.meta.glob<Catalog>("../../locales/*.json", {
  eager: true,
  import: "default",
});

const catalogs: Record<string, Record<string, string>> = {};
for (const [path, data] of Object.entries(rawModules)) {
  const match = path.match(/\/([^/]+)\.json$/);
  if (!match) continue;
  const tag = match[1];
  const entries: Record<string, string> = {};
  for (const [key, val] of Object.entries(data)) {
    if (key.startsWith("@") || typeof val !== "string") continue;
    entries[key] = val;
  }
  catalogs[tag] = entries;
}

const SOURCE_LOCALE = "en";
const STORAGE_KEY = "eq.lang";

const autonyms: Record<string, string> = {
  en: "English",
  "zh-Hans": "简体中文",
  "zh-Hant": "繁體中文",
  ja: "日本語",
  ko: "한국어",
  fr: "Français",
  de: "Deutsch",
  es: "Español",
};

export function supportedLanguages(): string[] {
  const tags = Object.keys(catalogs).sort();
  return tags;
}

export function languageLabel(tag: string): string {
  if (tag === "") return t("settingsLangAuto");
  return autonyms[tag] ?? tag;
}

export function getLanguagePref(): string {
  try {
    return localStorage.getItem(STORAGE_KEY) ?? "";
  } catch {
    return "";
  }
}

export function setLanguagePref(tag: string): void {
  try {
    if (tag && catalogs[tag]) {
      localStorage.setItem(STORAGE_KEY, tag);
    } else {
      localStorage.removeItem(STORAGE_KEY);
    }
  } catch {
    // ignore storage errors
  }
}

function matchLocale(preferred: readonly string[]): string {
  const langs = supportedLanguages();
  for (const raw of preferred) {
    const norm = raw.trim();
    if (!norm) continue;
    if (catalogs[norm]) return norm;
    const lower = norm.toLowerCase();
    if (lower.startsWith("zh")) {
      if (lower.includes("hant") || lower.includes("tw") || lower.includes("hk") || lower.includes("mo")) {
        if (catalogs["zh-Hant"]) return "zh-Hant";
      }
      if (catalogs["zh-Hans"]) return "zh-Hans";
    }
    const base = lower.split("-")[0];
    const hit = langs.find((l) => l.toLowerCase() === lower || l.toLowerCase().split("-")[0] === base);
    if (hit) return hit;
  }
  return catalogs[SOURCE_LOCALE] ? SOURCE_LOCALE : langs[0] ?? SOURCE_LOCALE;
}

export function currentLocale(): string {
  const pref = getLanguagePref();
  if (pref && catalogs[pref]) return pref;
  const nav = typeof navigator !== "undefined" ? (navigator.languages ?? [navigator.language]) : [];
  return matchLocale(nav);
}

function formatPlural(pattern: string, count: number): string {
  const rules = new Intl.PluralRules(currentLocale());
  const category = rules.select(count);
  const forms: Record<string, string> = {};
  const re = /(zero|one|two|few|many|other)\s*\{([^{}]*)\}/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(pattern)) !== null) {
    forms[m[1]] = m[2];
  }
  const chosen = forms[category] ?? forms.other ?? "";
  return chosen.replace(/#/g, String(count));
}

export function t(key: string, params?: Record<string, string | number>): string {
  const loc = currentLocale();
  let template = catalogs[loc]?.[key] ?? catalogs[SOURCE_LOCALE]?.[key] ?? key;
  if (!params) return template;

  // Handle simple ICU plural blocks: {count, plural, one {...} other {...}}
  template = template.replace(
    /\{(\w+),\s*plural,\s*((?:(?:zero|one|two|few|many|other)\s*\{[^{}]*\}\s*)+)\}/g,
    (_, name: string, body: string) => {
      const value = Number(params[name] ?? 0);
      return formatPlural(body, Number.isFinite(value) ? value : 0);
    },
  );

  // Simple {name} interpolation.
  return template.replace(/\{(\w+)\}/g, (match, name: string) => {
    return Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match;
  });
}

const THEME_STORAGE_KEY = "eq.theme";

export function getThemePref(): string {
  try {
    const val = localStorage.getItem(THEME_STORAGE_KEY) ?? "";
    return val === "light" || val === "dark" ? val : "";
  } catch {
    return "";
  }
}

export function setThemePref(mode: string): void {
  try {
    if (mode === "light" || mode === "dark") {
      localStorage.setItem(THEME_STORAGE_KEY, mode);
    } else {
      localStorage.removeItem(THEME_STORAGE_KEY);
    }
  } catch {
    // ignore storage errors
  }
  applyTheme();
}

export function applyTheme(): void {
  const pref = getThemePref();
  if (pref === "light" || pref === "dark") {
    document.documentElement.dataset.theme = pref;
  } else {
    delete document.documentElement.dataset.theme;
  }
}

export function applyTranslations(): void {
  applyTheme();
  document.documentElement.lang = currentLocale();
  document.title = t("webPageTitle");
  for (const el of Array.from(document.querySelectorAll<HTMLElement>("[data-i18n]"))) {
    const key = el.dataset.i18n;
    if (key) el.textContent = t(key);
  }
  for (const el of Array.from(document.querySelectorAll<HTMLInputElement>("[data-i18n-placeholder]"))) {
    const key = el.dataset.i18nPlaceholder;
    if (key) el.placeholder = t(key);
  }
  const themeSelect = document.getElementById("theme-select") as HTMLSelectElement | null;
  if (themeSelect) {
    const pref = getThemePref();
    themeSelect.setAttribute("aria-label", t("settingsAppearance"));
    themeSelect.replaceChildren();
    for (const [value, key] of [
      ["", "settingsLangAuto"],
      ["light", "readerThemeLight"],
      ["dark", "readerThemeDark"],
    ] as const) {
      const opt = document.createElement("option");
      opt.value = value;
      opt.textContent = t(key);
      opt.selected = value === pref;
      themeSelect.append(opt);
    }
  }
  const select = document.getElementById("lang-select") as HTMLSelectElement | null;
  if (select) {
    const pref = getLanguagePref();
    select.setAttribute("aria-label", t("settingsLanguage"));
    select.replaceChildren();
    for (const tag of ["", ...supportedLanguages()]) {
      const opt = document.createElement("option");
      opt.value = tag;
      opt.textContent = languageLabel(tag);
      opt.selected = tag === pref;
      select.append(opt);
    }
  }
}
