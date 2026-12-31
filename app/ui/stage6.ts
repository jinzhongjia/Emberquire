// Stage 6 (notes / bookmarks / highlights / AI assistant / account / theme /
// fonts / i18n) domain models, pure helpers, theme tokens and the mock backend.
//
// The screens in this folder are pure TSX over a `Stage6Backend`. Until the
// stage 2 (store) and stage 5 (sync / E2EE / AI) bindings expose these rows,
// `mockStage6Backend()` serves deterministic in-memory fixtures and the tests
// drive it. `adaptRustBinding(store, services)` is the seam for the real
// binding: `RustStoreBinding` names the JSON-in/JSON-out methods the stage 2
// `Library` class is expected to expose (same convention as `shelfDataJson`,
// `bookInfoJson` in ui/books.ts), and `Stage6Services` is the stage 5 side
// (AI, sync, account). JSON keys are the serde models' (camelCase, RFC 3339
// timestamps), matching `app/core/src/model.rs`.
import { languageName, resolveLocale, type Stage6Locale, stage6T } from "./stage6-l10n";

export type { Stage6Locale };

// ---------------------------------------------------------------- models

export interface Locator {
  kind: string;
  cfi?: string;
  href?: string;
  spineIndex?: number;
  page?: number;
  x?: number;
  y?: number;
  percent?: number;
}

export interface Bookmark {
  id: string;
  bookId: string;
  locator: Locator;
  label: string;
  createdAt: string;
}

export type NoteColor = "yellow" | "green" | "blue" | "pink";

export interface Annotation {
  id: string;
  bookId: string;
  locator: Locator;
  color: string;
  /** Quoted book text (a highlight). Empty when the note anchors a whole section. */
  text?: string;
  note: string;
  /** "ai" for generated summaries/notes. */
  source?: string;
  createdAt: string;
  updatedAt: string;
}

export interface Citation {
  /** Navigation index of the cited section (Go `core.Citation.ChunkID`). */
  chunkId: string;
  title?: string;
  cfi?: string;
}

export interface Message {
  id: string;
  conversationId: string;
  role: string;
  content: string;
  citations?: Citation[];
  createdAt: string;
}

export interface Conversation {
  id: string;
  bookId?: string;
  title: string;
  createdAt: string;
}

export interface Device {
  id: string;
  name: string;
  platform: string;
  /** Unix milliseconds. */
  lastSeenAt: number;
  current: boolean;
}

export type SyncState = "idle" | "syncing" | "error";
export type E2EEState = "off" | "locked" | "unlocked";

export interface SyncStatus {
  signedIn: boolean;
  account: string;
  server: string;
  /** Display stamp of the last successful sync, "" when never. */
  lastSync: string;
  state: SyncState;
  e2ee: E2EEState;
  uploadBooks: boolean;
}

export interface AIConfig {
  baseURL: string;
  model: string;
  summaryModel: string;
  embedModel: string;
  /** Only ever kept on this device (Go `settingsAIFootnote`); masked in the UI. */
  apiKey: string;
}

export type AppTheme = "" | "light" | "dark";
export type AccentId = "" | "blue" | "ember" | "purple" | "pink" | "green" | "graphite";
export type LanguagePref = "" | "zh-Hans" | "en";
export type ReaderTheme = "" | "light" | "dark" | "sepia" | "eink";
export type ReaderFont = "serif" | "sans" | "kai" | "mono";
export type ReaderLeading = "tight" | "normal" | "relaxed";

export interface AppearancePrefs {
  theme: AppTheme;
  accent: AccentId;
  language: LanguagePref;
  /** E-Ink mode: animations off, high-contrast black-and-white tokens. */
  eink: boolean;
}

export interface ReaderStyle {
  fontSize: number;
  theme: ReaderTheme;
  font: ReaderFont;
  leading: ReaderLeading;
  publisherStyles: boolean;
  publisherFonts: boolean;
  /** Reader animations; off whenever E-Ink mode is on. */
  animations: boolean;
}

export interface Stage6Preferences {
  appearance: AppearancePrefs;
  reader: ReaderStyle;
}

export interface Section {
  index: number;
  title: string;
  paragraphs: string[];
}

export interface BookContext {
  id: string;
  title: string;
  author: string;
  sections: Section[];
}

export interface AskResult {
  conversation: Conversation;
  newConversation: boolean;
  messages: Message[];
}

export interface JumpTarget {
  spineIndex: number;
  cfi: string;
  label: string;
}

// ------------------------------------------------------- store binding seam

/** JSON contract the stage 2 `Library` binding needs for this screen (not merged yet). */
export interface RustStoreBinding {
  bookmarksJson(bookId: string): string;
  addBookmarkJson(bookId: string, locatorJson: string, label: string): string;
  renameBookmarkJson(id: string, label: string): void;
  deleteBookmark(id: string): void;
  annotationsJson(bookId: string): string;
  upsertAnnotationJson(json: string): string;
  deleteAnnotation(id: string): void;
  conversationsJson(bookId: string): string;
  createConversationJson(bookId: string, title: string): string;
  messagesJson(conversationId: string): string;
  addMessageJson(json: string): string;
  deleteConversation(id: string): void;
  setting(key: string): string;
  setSetting(key: string, value: string, synced: boolean): void;
}

/** Stage 5 side (sync / account / E2EE / AI); network calls live outside TSX. */
export interface Stage6Services {
  ask(bookId: string, conversationId: string, question: string, sectionIndex: number, mode: "ask" | "summarize", title?: string): AskResult;
  summarizeToNote(bookId: string, sectionIndex: number): Annotation;
  syncStatus(): SyncStatus;
  sendCode(server: string, email: string): { devCode: string };
  verifyCode(server: string, email: string, code: string): SyncStatus;
  logout(): SyncStatus;
  syncNow(): { status: SyncStatus; locked: boolean };
  e2ee(passphrase: string): { status: SyncStatus; activated: boolean };
  devices(): Device[];
  revokeDevice(id: string): void;
  setUploadBooks(on: boolean): SyncStatus;
  aiConfig(): AIConfig;
  saveAIConfig(cfg: AIConfig): void;
}

export interface Stage6Backend extends Stage6Services {
  bookmarks(bookId: string): Bookmark[];
  addBookmark(bookId: string, locator: Locator, label: string): Bookmark;
  renameBookmark(id: string, label: string): void;
  deleteBookmark(id: string): void;
  annotations(bookId: string): Annotation[];
  upsertAnnotation(annotation: Annotation): Annotation;
  deleteAnnotation(id: string): void;
  conversations(bookId: string): Conversation[];
  messages(conversationId: string): Message[];
  deleteConversation(id: string): void;
  preferences(): Stage6Preferences;
  savePreferences(prefs: Stage6Preferences): void;
}

/** Wraps the real Rust binding (stage 2 store JSON + stage 5 services) as a `Stage6Backend`. */
export function adaptRustBinding(store: RustStoreBinding, services: Stage6Services): Stage6Backend {
  const parse = <T,>(raw: string, fallback: T): T => {
    if (raw === "") return fallback;
    return JSON.parse(raw) as T;
  };
  const get = (key: string, fallback: string): string => {
    const value = store.setting(key);
    return value === "" ? fallback : value;
  };
  return {
    ask: (bookId, conversationId, question, sectionIndex, mode, title) => services.ask(bookId, conversationId, question, sectionIndex, mode, title),
    summarizeToNote: (bookId, sectionIndex) => services.summarizeToNote(bookId, sectionIndex),
    syncStatus: () => services.syncStatus(),
    sendCode: (server, email) => services.sendCode(server, email),
    verifyCode: (server, email, code) => services.verifyCode(server, email, code),
    logout: () => services.logout(),
    syncNow: () => services.syncNow(),
    e2ee: (passphrase) => services.e2ee(passphrase),
    devices: () => services.devices(),
    revokeDevice: (id) => services.revokeDevice(id),
    setUploadBooks: (on) => services.setUploadBooks(on),
    aiConfig: () => services.aiConfig(),
    saveAIConfig: (cfg) => services.saveAIConfig(cfg),
    bookmarks: (bookId) => parse<Bookmark[]>(store.bookmarksJson(bookId), []),
    addBookmark: (bookId, locator, label) => parse<Bookmark>(store.addBookmarkJson(bookId, JSON.stringify(locator), label), { id: "", bookId, locator, label, createdAt: "" }),
    renameBookmark: (id, label) => store.renameBookmarkJson(id, label),
    deleteBookmark: (id) => store.deleteBookmark(id),
    annotations: (bookId) => parse<Annotation[]>(store.annotationsJson(bookId), []),
    upsertAnnotation: (annotation) => parse<Annotation>(store.upsertAnnotationJson(JSON.stringify(annotation)), annotation),
    deleteAnnotation: (id) => store.deleteAnnotation(id),
    conversations: (bookId) => parse<Conversation[]>(store.conversationsJson(bookId), []),
    messages: (conversationId) => parse<Message[]>(store.messagesJson(conversationId), []),
    deleteConversation: (id) => store.deleteConversation(id),
    preferences: () => {
      const theme = get("ui.theme", "");
      const accent = get("ui.accent", "");
      const language = get("ui.language", "");
      const rtheme = get("reader.theme", "");
      const font = get("reader.font", "serif");
      const leading = get("reader.line_height", "");
      return {
        appearance: {
          theme: theme === "light" || theme === "dark" ? theme : "",
          accent: accent === "blue" || accent === "ember" || accent === "purple" || accent === "pink" || accent === "green" || accent === "graphite" ? accent : "",
          language: language === "zh-Hans" || language === "en" ? language : "",
          eink: get("ui.eink", "false") === "true",
        },
        reader: {
          fontSize: clampFontSize(Number.parseFloat(get("reader.font_size", "18")) || 18),
          theme: rtheme === "light" || rtheme === "dark" || rtheme === "sepia" || rtheme === "eink" ? rtheme : "",
          font: font === "sans" || font === "kai" || font === "mono" ? font : "serif",
          leading: leading === "1.5" ? "tight" : leading === "2.3" ? "relaxed" : "normal",
          // Go stores these flags as "1" / "0" (`ui/app.go`): publisher fonts default on.
          publisherStyles: get("reader.publisher_styles", "0") === "1",
          publisherFonts: get("reader.publisher_fonts", "1") !== "0",
          animations: get("reader.animations", "1") !== "0",
        },
      };
    },
    savePreferences: (prefs) => {
      const { appearance, reader } = prefs;
      store.setSetting("ui.theme", appearance.theme, false);
      store.setSetting("ui.accent", appearance.accent, false);
      store.setSetting("ui.language", appearance.language, false);
      store.setSetting("ui.eink", appearance.eink ? "true" : "false", false);
      store.setSetting("reader.theme", reader.theme, true);
      store.setSetting("reader.font", reader.font, true);
      // Go stores a bare pixel number and "1"/"0" flags so the Go and Rust apps share the keys.
      store.setSetting("reader.font_size", String(clampFontSize(reader.fontSize)), true);
      store.setSetting("reader.line_height", String(leadingValue(reader.leading)), true);
      store.setSetting("reader.publisher_styles", reader.publisherStyles ? "1" : "0", false);
      store.setSetting("reader.publisher_fonts", reader.publisherFonts ? "1" : "0", false);
      store.setSetting("reader.animations", reader.animations ? "1" : "0", false);
    },
  };
}

// ------------------------------------------------------- theme & tokens

export interface AccentSwatch {
  id: Exclude<AccentId, "">;
  light: string;
  dark: string;
  labelKey: string;
}

/** Go `ui/theme.go` accentSwatches, in the same order. */
export const ACCENT_SWATCHES: AccentSwatch[] = [
  { id: "blue", light: "#007aff", dark: "#0a84ff", labelKey: "settingsAccentBlue" },
  { id: "ember", light: "#c8622a", dark: "#e0824d", labelKey: "settingsAccentEmber" },
  { id: "purple", light: "#af52de", dark: "#bf5af2", labelKey: "settingsAccentPurple" },
  { id: "pink", light: "#ff2d55", dark: "#ff375f", labelKey: "settingsAccentPink" },
  { id: "green", light: "#248a3d", dark: "#30d158", labelKey: "settingsAccentGreen" },
  { id: "graphite", light: "#6e6e73", dark: "#8e8e93", labelKey: "settingsAccentGraphite" },
];

export function resolveAccent(id: AccentId, dark: boolean, eink = false): string {
  if (eink) return "#000000";
  for (const s of ACCENT_SWATCHES) {
    if (s.id === id) return dark ? s.dark : s.light;
  }
  return dark ? "#0a84ff" : "#007aff";
}

export interface ThemeTokens {
  name: "light" | "dark" | "eink";
  dark: boolean;
  eink: boolean;
  background: string;
  surface: string;
  elevated: string;
  elevatedSubtle: string;
  border: string;
  hairline: string;
  hairlineWidth: number;
  text: string;
  textMuted: string;
  textTertiary: string;
  accent: string;
  accentText: string;
  /** Tint behind selected/accent chips. */
  accentSoft: string;
  danger: string;
  warning: string;
  success: string;
  successText: string;
  selection: string;
  shadow: string | null;
  radius: number;
  animations: boolean;
}

/**
 * E-Ink tokens: pure white paper, pure black ink, no accent hues, no shadows,
 * square corners and no motion — the high-contrast switch asked for in
 * `settings*`/`readerThemeEink`, applied to the whole app chrome.
 */
export const EINK_THEME: ThemeTokens = {
  name: "eink",
  dark: false,
  eink: true,
  background: "#ffffff",
  surface: "#ffffff",
  elevated: "#ffffff",
  elevatedSubtle: "#ffffff",
  border: "#000000",
  hairline: "#000000",
  hairlineWidth: 2,
  text: "#000000",
  textMuted: "#262626",
  textTertiary: "#3a3a3a",
  accent: "#000000",
  accentText: "#ffffff",
  accentSoft: "#000000",
  danger: "#000000",
  warning: "#000000",
  success: "#000000",
  successText: "#000000",
  selection: "#000000",
  shadow: null,
  radius: 2,
  animations: false,
};

export function lightTheme(accent: AccentId = ""): ThemeTokens {
  return {
    name: "light",
    dark: false,
    eink: false,
    background: "#ffffff",
    surface: "#f2f2f7",
    elevated: "#ffffff",
    elevatedSubtle: "#f7f7f9",
    border: "#00000017",
    hairline: "#00000014",
    hairlineWidth: 1,
    text: "#1d1d1f",
    textMuted: "#6e6e73",
    textTertiary: "#8e8e93",
    accent: resolveAccent(accent, false),
    accentText: "#ffffff",
    accentSoft: "#007aff24",
    danger: "#ff3b30",
    warning: "#ff9500",
    success: "#34c759",
    successText: "#1e8e3e",
    selection: "#007aff2e",
    shadow: "0 1px 3px #00000014",
    radius: 8,
    animations: true,
  };
}

export function darkTheme(accent: AccentId = ""): ThemeTokens {
  return {
    name: "dark",
    dark: true,
    eink: false,
    background: "#161618",
    surface: "#26262a",
    elevated: "#232327",
    elevatedSubtle: "#1e1e22",
    border: "#ffffff1a",
    hairline: "#ffffff14",
    hairlineWidth: 1,
    text: "#f5f5f7",
    textMuted: "#98989d",
    textTertiary: "#6e6e73",
    accent: resolveAccent(accent, true),
    accentText: "#ffffff",
    accentSoft: "#0a84ff3d",
    danger: "#ff453a",
    warning: "#ff9f0a",
    success: "#30d158",
    successText: "#30d158",
    selection: "#0a84ff47",
    shadow: "0 1px 3px #00000047",
    radius: 8,
    animations: true,
  };
}

/** Resolves the app chrome theme from the appearance preferences (E-Ink wins). */
export function resolveTheme(appearance: AppearancePrefs, systemDark = false): ThemeTokens {
  if (appearance.eink) return EINK_THEME;
  const dark = appearance.theme === "dark" || (appearance.theme === "" && systemDark);
  return dark ? darkTheme(appearance.accent) : lightTheme(appearance.accent);
}

/** Motion is off in E-Ink mode, on an E-Ink reader page, or when the reader switch is off. */
export function motionEnabled(prefs: Stage6Preferences): boolean {
  return !prefs.appearance.eink && prefs.reader.theme !== "eink" && prefs.reader.animations;
}

/** Reading surface colors (Go `readerPageColors`); E-Ink mode forces the pure pair. */
export function readerColors(reader: ReaderStyle, tokens: ThemeTokens): { background: string; text: string; muted: string } {
  if (tokens.eink || reader.theme === "eink") return { background: "#ffffff", text: "#000000", muted: "#333333" };
  switch (reader.theme) {
    case "light":
      return { background: "#fcfcfb", text: "#1d1d1f", muted: "#76767a" };
    case "dark":
      return { background: "#141416", text: "#dcdce0", muted: "#86868e" };
    case "sepia":
      return { background: "#f7f1e3", text: "#3d3226", muted: "#8a7965" };
  }
  return { background: tokens.background, text: tokens.text, muted: tokens.textMuted };
}

/** Go `render.FontStack` for the four reader fonts. */
export function readerFontFamily(font: ReaderFont): string {
  switch (font) {
    case "sans":
      return "-apple-system, 'PingFang SC', 'Helvetica Neue', sans-serif";
    case "kai":
      return "'Kaiti SC', 'STKaiti', KaiTi, serif";
    case "mono":
      return "'SF Mono', Menlo, monospace";
  }
  return "Georgia, 'Songti SC', serif";
}

export const THEME_ORDER: ReaderTheme[] = ["", "light", "dark", "sepia", "eink"];
export const FONT_ORDER: ReaderFont[] = ["serif", "sans", "kai", "mono"];
export const LEADING_ORDER: ReaderLeading[] = ["tight", "normal", "relaxed"];

export function readerThemeLabelKey(theme: ReaderTheme): string {
  switch (theme) {
    case "light":
      return "readerThemeLight";
    case "dark":
      return "readerThemeDark";
    case "sepia":
      return "readerThemeSepia";
    case "eink":
      return "readerThemeEink";
  }
  return "readerThemeAuto";
}

export function readerFontLabelKey(font: ReaderFont): string {
  switch (font) {
    case "sans":
      return "readerFontSans";
    case "kai":
      return "readerFontKai";
    case "mono":
      return "readerFontMono";
  }
  return "readerFontSerif";
}

export function readerLeadingLabelKey(leading: ReaderLeading): string {
  return leading === "tight" ? "readerLeadingTight" : leading === "relaxed" ? "readerLeadingRelaxed" : "readerLeadingNormal";
}

export function leadingValue(leading: ReaderLeading): number {
  return leading === "tight" ? 1.5 : leading === "relaxed" ?2.3 : 1.9;
}

export function clampFontSize(px: number): number {
  if (!Number.isFinite(px)) return 18;
  return Math.min(36, Math.max(12, Math.round(px)));
}

export function formatFontSize(px: number): string {
  return `${clampFontSize(px)}px`;
}

// ---------------------------------------------------------- note helpers

export const NOTE_COLORS: NoteColor[] = ["yellow", "green", "blue", "pink"];

/** Go `noteUIColor`; E-Ink mode renders every swatch as solid black ink. */
export function noteColorHex(color: string, eink = false): string {
  if (eink) return "#000000";
  switch (color) {
    case "green":
      return "#34c759";
    case "blue":
      return "#0a84ff";
    case "pink":
      return "#ff375f";
  }
  return "#f5b82e";
}

export function noteColorNameKey(color: string): string {
  switch (color) {
    case "green":
      return "readerNoteColorGreen";
    case "blue":
      return "readerNoteColorBlue";
    case "pink":
      return "readerNoteColorPink";
  }
  return "readerNoteColorYellow";
}

/** Go `nextNoteColor`: yellow → green → blue → pink → yellow. */
export function nextNoteColor(color: string): NoteColor {
  const at = NOTE_COLORS.indexOf(color as NoteColor);
  return at < 0 ? "yellow" : NOTE_COLORS[(at + 1) % NOTE_COLORS.length];
}

/** Go `truncateLabel`: trims, counts code points, appends `…` past `limit`. */
export function truncateLabel(text: string, limit: number): string {
  const runes = Array.from(text.trim());
  if (runes.length <= limit) return runes.join("");
  return `${runes.slice(0, limit).join("")}…`;
}

/** Go `noteSummaryTitle`: collapses whitespace, falls back to `(No content)`, cuts at `limit` runes. */
export function noteSummaryTitle(text: string, emptyLabel: string, limit = 60): string {
  const flat = text.trim().split(/\s+/).filter((part) => part !== "").join(" ");
  if (flat === "") return emptyLabel;
  return truncateLabel(flat, limit);
}

/** The title a note card shows: its note body, else its quoted text, flattened. */
export function noteTitle(note: Annotation, locale: Stage6Locale, limit = 60): string {
  const source = note.note.trim() !== "" ? note.note : (note.text ?? "");
  return noteSummaryTitle(source, stage6T(locale, "readerNoteEmpty"), limit);
}

export function countAINotes(notes: Annotation[]): number {
  return notes.filter((n) => n.source === "ai").length;
}

/** Notes visible in the panel: AI notes can be hidden, and an optional colour narrows the list. */
export function visibleNotes(notes: Annotation[], hideAI: boolean, color: "" | NoteColor = ""): Annotation[] {
  return notes.filter((n) => {
    if (hideAI && n.source === "ai") return false;
    if (color !== "" && n.color !== color) return false;
    return true;
  });
}

/** The coloured annotations: notes/highlights that quote book text, in the chosen colour. */
export function highlights(notes: Annotation[], color: "" | NoteColor = ""): Annotation[] {
  return notes.filter((n) => (n.text ?? "").trim() !== "" && (color === "" || n.color === color));
}

export function colorCounts(notes: Annotation[]): Record<NoteColor, number> {
  const out: Record<NoteColor, number> = { yellow: 0, green: 0, blue: 0, pink: 0 };
  for (const n of notes) {
    if (n.color in out) out[n.color as NoteColor] += 1;
  }
  return out;
}

// ------------------------------------------------------- locator & citations

/** A short locator label like `Section 2` / `第 2 节` (Go `ReaderPosition`-style unit label). */
export function locatorLabel(locator: Locator, locale: Stage6Locale): string {
  const unit = stage6T(locale, locator.kind === "epub" ? "readerUnitChapter" : "readerUnitPage");
  const num = locator.kind === "epub" ? (locator.spineIndex ?? 0) + 1 : (locator.page ?? 0) + 1;
  return `${unit} ${num}`;
}

/** Go `addBookmark` default label: `{unit} {num}` with the long unit name. */
export function defaultBookmarkLabel(book: BookContext, locator: Locator, existing: Bookmark[], locale: Stage6Locale): string {
  const num = existing.length + 1;
  const section = book.sections[locator.spineIndex ?? 0];
  const unit = section ? section.title : stage6T(locale, "readerUnitSectionLong");
  return `${unit} · ${num}`;
}

export function citationLabel(citation: Citation, locale: Stage6Locale): string {
  if (citation.title && citation.title.trim() !== "") return citation.title;
  return stage6T(locale, "readerAIExcerpt", { id: citation.chunkId });
}

/** Where pressing a citation goes: its section index and CFI (Go reader.go `cite-…` handler). */
export function citationTarget(citation: Citation, locale: Stage6Locale): JumpTarget {
  const index = Number.parseInt(citation.chunkId, 10);
  return {
    spineIndex: Number.isFinite(index) ? index : 0,
    cfi: citation.cfi ?? "",
    label: citationLabel(citation, locale),
  };
}

/** Where pressing a bookmark/highlight/note goes (Go `jumpLocator`). */
export function locatorTarget(locator: Locator, label: string): JumpTarget {
  return {
    spineIndex: locator.spineIndex ?? 0,
    cfi: locator.cfi ?? "",
    label,
  };
}

/** Formats a Unix-millisecond device heartbeat as the local `YYYY-MM-DD HH:MM` Go prints. */
export function formatDeviceTime(ms: number): string {
  if (!(ms > 0)) return "";
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

export function deviceLastSeen(device: Device, locale: Stage6Locale): string {
  const stamp = formatDeviceTime(device.lastSeenAt);
  return stamp === "" ? device.platform : `${device.platform} · ${stage6T(locale, "settingsDeviceLastSeen", { time: stamp })}`;
}

/** Masks an API key for display: never show the stored secret (Go keeps it device-local). */
/** Human-readable failure text for a thrown binding/store error. */
/** Sync servers and AI endpoints must be HTTPS (plain HTTP only for localhost, as in Go). */
export function isSecureURL(raw: string): boolean {
  const value = raw.trim();
  if (/^https:\/\/[^\s/]+/i.test(value)) return true;
  return /^http:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?(\/|$)/i.test(value);
}

function requireSecureURL(raw: string, what: string): void {
  if (!isSecureURL(raw)) throw new Error(`insecure ${what} url`);
}

export function readableError(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function maskKey(key: string): string {
  const trimmed = key.trim();
  if (trimmed === "") return "";
  if (trimmed.length <= 4) return "••••";
  if (trimmed.length <= 7) return "••••••";
  return `${trimmed.slice(0, 3)}••••••${trimmed.slice(-4)}`;
}

// ---------------------------------------------------------- theme labels

export function appearanceModeLabelKey(mode: AppTheme): string {
  return mode === "light" ? "readerThemeLight" : mode === "dark" ? "readerThemeDark" : "settingsLangAuto";
}

export function accentLabelKey(id: AccentId): string {
  if (id === "") return "settingsAccentAuto";
  for (const s of ACCENT_SWATCHES) if (s.id === id) return s.labelKey;
  return "settingsAccentAuto";
}

export function languagePrefLabel(pref: LanguagePref, locale: Stage6Locale): string {
  return languageName(pref, locale);
}

export function languageOptions(): LanguagePref[] {
  return ["", "zh-Hans", "en"];
}

// ------------------------------------------------------------- fixtures

export const FIXTURE_BOOK: BookContext = {
  id: "book-shanhai",
  title: "山海之间",
  author: "林远",
  sections: [
    {
      index: 0,
      title: "第一章 起点",
      paragraphs: [
        "少年在山脚的小站下车，手里攥着一只旧罗盘。",
        "站长说，往北走三天，就能看见海。",
      ],
    },
    {
      index: 1,
      title: "第二章 风暴",
      paragraphs: [
        "风从山口灌进来，像一条看不见的河。",
        "船老大把缆绳在手背上绕了三圈，示意众人伏低。",
        "灯塔的光在雨幕里断断续续，像一句没说完的话。",
      ],
    },
    {
      index: 2,
      title: "第三章 归途",
      paragraphs: [
        "灯塔亮起来的时候，整座岛都安静了。",
        "他合上罗盘，把一路记下的名字念了一遍。",
      ],
    },
  ],
};

export const MOCK_DEV_CODE = "246810";
export const MOCK_PASSPHRASE = "shanhai-2026";
export const PREVIEW_LOCALE: Stage6Locale = "zh-Hans";

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

// --------------------------------------------------------- mock backend

/**
 * In-memory stage 6 backend over a small fixture library. Deterministic: ids
 * and timestamps advance in fixed steps, so `nsh test` can assert on them and
 * screenshots stay stable.
 */
export class MockStage6Backend implements Stage6Backend {
  private marks: Bookmark[];
  private notes: Annotation[];
  private convos: Conversation[];
  private msgs: Message[];
  private devs: Device[];
  private sync: SyncStatus;
  private ai: AIConfig;
  private prefs: Stage6Preferences;
  private seq = 0;
  private stamp: number;

  constructor() {
    this.stamp = Date.parse("2026-12-31T02:32:00Z");
    this.marks = [
      {
        id: "bm-1",
        bookId: FIXTURE_BOOK.id,
        locator: { kind: "epub", spineIndex: 0, percent: 0.12, cfi: "epubcfi(/6/2!/4/2/2)" },
        label: "第一章 起点 · 第 1 节",
        createdAt: "2026-12-29T01:10:00Z",
      },
      {
        id: "bm-2",
        bookId: FIXTURE_BOOK.id,
        locator: { kind: "epub", spineIndex: 1, percent: 0.05, cfi: "epubcfi(/6/4!/4/2/2)" },
        label: "第二章 风暴 · 第 1 节",
        createdAt: "2026-12-29T02:20:00Z",
      },
      {
        id: "bm-3",
        bookId: FIXTURE_BOOK.id,
        locator: { kind: "epub", spineIndex: 2, percent: 0.4, cfi: "epubcfi(/6/6!/4/2/2)" },
        label: "灯塔亮起的那一段",
        createdAt: "2026-12-30T03:05:00Z",
      },
    ];
    this.notes = [
      {
        id: "an-1",
        bookId: FIXTURE_BOOK.id,
        locator: { kind: "epub", spineIndex: 1, percent: 0.22, cfi: "epubcfi(/6/4!/4/2/2/2)" },
        color: "yellow",
        text: "风从山口灌进来，像一条看不见的河。",
        note: "风从山口灌进来，像一条看不见的河。",
        createdAt: "2026-12-29T03:00:00Z",
        updatedAt: "2026-12-29T03:00:00Z",
      },
      {
        id: "an-2",
        bookId: FIXTURE_BOOK.id,
        locator: { kind: "epub", spineIndex: 1, percent: 0.35, cfi: "epubcfi(/6/4!/4/2/2/4)" },
        color: "green",
        text: "船老大把缆绳在手背上绕了三圈。",
        note: "把缆绳绕三圈——老水手的习惯，第三章归途会呼应。",
        createdAt: "2026-12-29T04:10:00Z",
        updatedAt: "2026-12-30T01:15:00Z",
      },
      {
        id: "an-3",
        bookId: FIXTURE_BOOK.id,
        locator: { kind: "epub", spineIndex: 2, percent: 0.40, cfi: "epubcfi(/6/6!/4/2/2/2)" },
        color: "pink",
        text: "灯塔亮起来的时候，整座岛都安静了。",
        note: "",
        createdAt: "2026-12-30T02:00:00Z",
        updatedAt: "2026-12-30T02:00:00Z",
      },
      {
        id: "an-4",
        bookId: FIXTURE_BOOK.id,
        locator: { kind: "epub", spineIndex: 0, percent: 0.08, cfi: "epubcfi(/6/2!/4/2/2)" },
        color: "blue",
        note: "## 本章要点\n- 少年在山脚的小站下车，带着一只旧罗盘\n- 目的地是北边的港口\n- “往北走三天，就能看见海”埋下主线",
        source: "ai",
        createdAt: "2026-12-30T02:20:00Z",
        updatedAt: "2026-12-30T02:20:00Z",
      },
    ];
    this.convos = [
      { id: "conv-1", bookId: FIXTURE_BOOK.id, title: "风从哪里来", createdAt: "2026-12-30T04:00:00Z" },
      { id: "conv-2", bookId: FIXTURE_BOOK.id, title: "总结第三章", createdAt: "2026-12-30T05:30:00Z" },
    ];
    this.msgs = [
      {
        id: "msg-1",
        conversationId: "conv-1",
        role: "user",
        content: "“像一条看不见的河”这句话是什么意思？",
        createdAt: "2026-12-30T04:00:00Z",
      },
      {
        id: "msg-2",
        conversationId: "conv-1",
        role: "assistant",
        content:
          "作者把灌进山口的风比作“看不见的河”：风没有形状，却像河水一样连续、有方向，也带着凉意。这里既写风暴将至，也暗示少年接下来会被这股力量推着走。后文灯塔与缆绳的细节都在回应它。",
        citations: [
          { chunkId: "1", title: "第二章 风暴", cfi: "epubcfi(/6/4!/4/2/2/2)" },
          { chunkId: "2", title: "第三章 归途", cfi: "epubcfi(/6/6!/4/2/2/2)" },
        ],
        createdAt: "2026-12-30T04:00:05Z",
      },
      {
        id: "msg-3",
        conversationId: "conv-1",
        role: "user",
        content: "缆绳绕三圈有什么讲究？",
        createdAt: "2026-12-30T04:02:00Z",
      },
      {
        id: "msg-4",
        conversationId: "conv-1",
        role: "assistant",
        content: "这是老水手在风浪里稳住缆绳的习惯做法：绕三圈增加摩擦，也能在紧要关头一把收紧。它把“经验”写成了动作，和后文归途里重新念起名字的仪式感相呼应。",
        citations: [{ chunkId: "1", title: "第二章 风暴", cfi: "epubcfi(/6/4!/4/2/2/4)" }],
        createdAt: "2026-12-30T04:02:05Z",
      },
      {
        id: "msg-5",
        conversationId: "conv-2",
        role: "user",
        content: "请总结本节的要点",
        createdAt: "2026-12-30T05:30:00Z",
      },
      {
        id: "msg-6",
        conversationId: "conv-2",
        role: "assistant",
        content: "归途一章有三层收束：灯塔亮起，风暴结束；罗盘合上，旅程完成；念出名字，把一路遇见的人一一点过。安静不是空无，而是被照亮后的确认。",
        citations: [{ chunkId: "2", title: "第三章 归途", cfi: "epubcfi(/6/6!/4/2/2/2)" }],
        createdAt: "2026-12-30T05:30:04Z",
      },
    ];
    this.devs = [
      { id: "dev-1", name: "jindeMacBook-Pro", platform: "macOS", lastSeenAt: this.stamp - 60_000, current: true },
      { id: "dev-2", name: "中甲的 iPhone", platform: "iOS", lastSeenAt: this.stamp - 3_600_000, current: false },
      { id: "dev-3", name: "arch", platform: "Linux", lastSeenAt: this.stamp - 86_400_000, current: false },
    ];
    this.sync = {
      signedIn: true,
      account: "jin@example.com",
      server: "https://sync.emberquire.app/v1",
      lastSync: "2026-12-31 10:32",
      state: "idle",
      e2ee: "locked",
      uploadBooks: true,
    };
    this.ai = {
      baseURL: "https://api.openai.com/v1",
      model: "gpt-4o-mini",
      summaryModel: "",
      embedModel: "text-embedding-3-small",
      apiKey: "sk-demo-emberquire-2026",
    };
    this.prefs = {
      appearance: { theme: "", accent: "", language: "", eink: false },
      reader: { fontSize: 18, theme: "", font: "serif", leading: "normal", publisherStyles: true, publisherFonts: true, animations: true },
    };
  }

  private nextId(prefix: string): string {
    this.seq += 1;
    return `${prefix}-${100 + this.seq}`;
  }

  private now(): string {
    this.stamp += 1000;
    return new Date(this.stamp).toISOString().replace(/\.\d{3}Z$/, "Z");
  }

  // ----- bookmarks
  bookmarks(bookId: string): Bookmark[] {
    return clone(this.marks.filter((m) => m.bookId === bookId));
  }

  addBookmark(bookId: string, locator: Locator, label: string): Bookmark {
    const mark: Bookmark = { id: this.nextId("bm"), bookId, locator: clone(locator), label: label.trim(), createdAt: this.now() };
    this.marks.push(mark);
    return clone(mark);
  }

  renameBookmark(id: string, label: string): void {
    const name = label.trim();
    if (name === "") throw new Error("bookmark label is blank");
    const mark = this.marks.find((m) => m.id === id);
    if (!mark) throw new Error(`bookmark ${id} not found`);
    mark.label = name;
  }

  deleteBookmark(id: string): void {
    const at = this.marks.findIndex((m) => m.id === id);
    if (at < 0) throw new Error(`bookmark ${id} not found`);
    this.marks.splice(at, 1);
  }

  // ----- annotations (notes + highlights)
  annotations(bookId: string): Annotation[] {
    return clone(this.notes.filter((n) => n.bookId === bookId));
  }

  upsertAnnotation(annotation: Annotation): Annotation {
    const now = this.now();
    const note = clone(annotation);
    if (note.id === "") {
      note.id = this.nextId("an");
      note.createdAt = now;
    } else {
      const at = this.notes.findIndex((n) => n.id === note.id);
      if (at >= 0) {
        note.createdAt = this.notes[at].createdAt;
        note.source = note.source ?? this.notes[at].source ?? "";
      }
    }
    note.note = note.note.trim();
    note.color = note.color || "yellow";
    note.updatedAt = now;
    const at = this.notes.findIndex((n) => n.id === note.id);
    if (at >= 0) this.notes[at] = note;
    else this.notes.push(note);
    return clone(note);
  }

  deleteAnnotation(id: string): void {
    const at = this.notes.findIndex((n) => n.id === id);
    if (at < 0) throw new Error(`note ${id} not found`);
    this.notes.splice(at, 1);
  }

  // ----- conversations & AI
  conversations(bookId: string): Conversation[] {
    return clone(this.convos.filter((c) => (c.bookId ?? "") === bookId));
  }

  messages(conversationId: string): Message[] {
    return clone(this.msgs.filter((m) => m.conversationId === conversationId));
  }

  deleteConversation(id: string): void {
    const at = this.convos.findIndex((c) => c.id === id);
    if (at < 0) throw new Error(`conversation ${id} not found`);
    this.convos.splice(at, 1);
    this.msgs = this.msgs.filter((m) => m.conversationId !== id);
  }

  private ensureConversation(bookId: string, conversationId: string, title: string): { conversation: Conversation; newConversation: boolean } {
    const existing = this.convos.find((c) => c.id === conversationId && (bookId === "" || c.bookId === bookId));
    if (existing) return { conversation: existing, newConversation: false };
    const conv: Conversation = { id: this.nextId("conv"), bookId, title, createdAt: this.now() };
    this.convos.push(conv);
    return { conversation: conv, newConversation: true };
  }

  private pushMessage(conversationId: string, role: string, content: string, citations?: Citation[]): Message {
    const msg: Message = { id: this.nextId("msg"), conversationId, role, content, createdAt: this.now() };
    if (citations && citations.length > 0) msg.citations = citations;
    this.msgs.push(msg);
    return msg;
  }

  private sectionCitations(bookId: string, indexes: number[]): Citation[] {
    void bookId;
    return indexes.map((i) => {
      const section = FIXTURE_BOOK.sections[i];
      return { chunkId: String(i), title: section ? section.title : "", cfi: this.sectionCfi(i) };
    });
  }

  private sectionCfi(index: number): string {
    // EPUB CFI of the first paragraph in the n-th spine item (matches the fixtures above).
    return `epubcfi(/6/${2 + index * 2}!/4/2/2${index >= 2 ? "/2" : ""})`;
  }

  ask(bookId: string, conversationId: string, question: string, sectionIndex: number, mode: "ask" | "summarize", chatTitle?: string): AskResult {
    const q = question.trim();
    if (q === "") throw new Error("question is blank");
    const title = chatTitle && chatTitle.trim() !== "" ? chatTitle.trim() : truncateLabel(q, 24);
    const { conversation, newConversation } = this.ensureConversation(bookId, conversationId, title);
    const section = FIXTURE_BOOK.sections[sectionIndex] ?? FIXTURE_BOOK.sections[0];
    this.pushMessage(conversation.id, "user", q);
    let answer: string;
    let citations: Citation[];
    if (mode === "summarize") {
      answer = `本节（${section.title}）要点：\n1. ${section.paragraphs[0]}\n2. ${section.paragraphs[section.paragraphs.length - 1]}\n关键词：${section.title.slice(-2)}、归途、罗盘。`;
      citations = this.sectionCitations(bookId, [section.index]);
    } else if (q.includes("风") || q.includes("第二章")) {
      answer =
        "作者把灌进山口的风比作“看不见的河”：风没有形状，却像河水一样连续、有方向，也带着凉意。这里既写风暴将至，也暗示少年接下来会被这股力量推着走。";
      citations = this.sectionCitations(bookId, [1, 2]);
    } else {
      answer = `围绕“${truncateLabel(q, 18)}”，可以从${section.title}入手：${section.paragraphs[0]}这句话把抽象的感受落在了具体的动作和物件上，后文会再次回应。`;
      citations = this.sectionCitations(bookId, [section.index]);
    }
    this.pushMessage(conversation.id, "assistant", answer, citations);
    return { conversation: clone(conversation), newConversation, messages: this.messages(conversation.id) };
  }

  summarizeToNote(bookId: string, sectionIndex: number): Annotation {
    const section = FIXTURE_BOOK.sections[sectionIndex] ?? FIXTURE_BOOK.sections[0];
    const note = `## ${section.title} · 要点\n- ${section.paragraphs[0]}\n- ${section.paragraphs[section.paragraphs.length - 1]}\n- 关键词：${section.title.slice(-2)}`;
    return this.upsertAnnotation({
      id: "",
      bookId,
      locator: { kind: "epub", spineIndex: section.index, percent: 0.08, cfi: this.sectionCfi(section.index) },
      color: "blue",
      note,
      source: "ai",
      createdAt: "",
      updatedAt: "",
    });
  }

  // ----- account & sync
  syncStatus(): SyncStatus {
    return clone(this.sync);
  }

  sendCode(server: string, email: string): { devCode: string } {
    requireSecureURL(server, "server");
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim())) throw new Error("invalid email");
    return { devCode: MOCK_DEV_CODE };
  }

  verifyCode(server: string, email: string, code: string): SyncStatus {
    requireSecureURL(server, "server");
    const trimmed = code.trim();
    if (!/^\d{6}$/.test(trimmed) || trimmed !== MOCK_DEV_CODE) throw new Error("invalid code");
    const host = server.trim().replace(/\/+$/, "");
    // A freshly signed-in account has no E2EE key record yet, so the first
    // passphrase enables E2EE (Go `a.e2eeEnabled == false` → "Enable E2EE").
    this.sync = {
      signedIn: true,
      account: email.trim(),
      server: host,
      lastSync: "",
      state: "idle",
      e2ee: "off",
      uploadBooks: true,
    };
    return clone(this.sync);
  }

  logout(): SyncStatus {
    this.sync = { signedIn: false, account: "", server: this.sync.server, lastSync: "", state: "idle", e2ee: "off", uploadBooks: false };
    this.devs = [];
    return clone(this.sync);
  }

  syncNow(): { status: SyncStatus; locked: boolean } {
    if (this.sync.e2ee === "locked") return { status: this.syncStatus(), locked: true };
    this.stamp += 60_000;
    this.sync.lastSync = "2026-12-31 10:47";
    this.sync.state = "idle";
    return { status: clone(this.sync), locked: false };
  }

  e2ee(passphrase: string): { status: SyncStatus; activated: boolean } {
    if (!this.sync.signedIn) throw new Error("not signed in");
    if (this.sync.e2ee === "unlocked") return { status: this.syncStatus(), activated: false };
    if (passphrase !== MOCK_PASSPHRASE) throw new Error("wrong-passphrase");
    const activated = this.sync.e2ee === "off";
    this.sync.e2ee = "unlocked";
    return { status: clone(this.sync), activated };
  }

  devices(): Device[] {
    return clone(this.devs).map((d) => ({ ...d, lastSeenAt: d.current ? this.stamp : d.lastSeenAt }));
  }

  revokeDevice(id: string): void {
    const device = this.devs.find((d) => d.id === id);
    if (!device) throw new Error(`device ${id} not found`);
    if (device.current) throw new Error("cannot revoke this device");
    this.devs = this.devs.filter((d) => d.id !== id);
  }

  setUploadBooks(on: boolean): SyncStatus {
    this.sync.uploadBooks = on;
    return clone(this.sync);
  }

  aiConfig(): AIConfig {
    return clone(this.ai);
  }

  saveAIConfig(cfg: AIConfig): void {
    const base = cfg.baseURL.trim();
    if (base !== "") requireSecureURL(base, "url");
    this.ai = {
      baseURL: base,
      model: cfg.model.trim(),
      summaryModel: cfg.summaryModel.trim(),
      embedModel: cfg.embedModel.trim(),
      apiKey: cfg.apiKey.trim() === "" ? this.ai.apiKey : cfg.apiKey.trim(),
    };
  }

  // ----- preferences
  preferences(): Stage6Preferences {
    return clone(this.prefs);
  }

  savePreferences(prefs: Stage6Preferences): void {
    this.prefs = clone(prefs);
  }
}

/** The preview/test backend; a fresh fixture library per app instance. */
export function mockStage6Backend(): Stage6Backend {
  return new MockStage6Backend();
}

export function resolvePrefLocale(pref: LanguagePref, system = "zh-Hans"): Stage6Locale {
  return resolveLocale(pref, system);
}

export { stage6T, languageName, resolveLocale };
