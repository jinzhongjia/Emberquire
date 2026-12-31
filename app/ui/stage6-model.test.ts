// Pure logic for stage 6 (no UI): the zh/en catalog subset, note/theme/font
// helpers, the mock backend behaviour, and the stage 2 JSON binding seam.
import { expect, test } from "nsh/test";
import {
  ACCENT_SWATCHES,
  type Annotation,
  type AppearancePrefs,
  type Bookmark,
  type Conversation,
  EINK_THEME,
  FIXTURE_BOOK,
  type Locator,
  MOCK_DEV_CODE,
  MOCK_PASSPHRASE,
  MockStage6Backend,
  type Message,
  type ReaderStyle,
  type Stage6Preferences,
  adaptRustBinding,
  citationLabel,
  citationTarget,
  clampFontSize,
  colorCounts,
  countAINotes,
  defaultBookmarkLabel,
  deviceLastSeen,
  isSecureURL,
  formatDeviceTime,
  formatFontSize,
  highlights,
  languageName,
  locatorLabel,
  locatorTarget,
  maskKey,
  motionEnabled,
  nextNoteColor,
  noteColorHex,
  noteColorNameKey,
  noteSummaryTitle,
  noteTitle,
  type Stage6Locale,
  readerColors,
  readerFontFamily,
  readerFontLabelKey,
  readerLeadingLabelKey,
  readerThemeLabelKey,
  resolveLocale,
  resolveTheme,
  stage6T,
  truncateLabel,
  visibleNotes,
} from "./stage6";

const BOOK = FIXTURE_BOOK.id;
const themeOf = (patch: { appearance?: Partial<AppearancePrefs>; reader?: Partial<ReaderStyle> }, systemDark = false) => resolveTheme(prefs(patch).appearance, systemDark);
const prefs = (patch: { appearance?: Partial<AppearancePrefs>; reader?: Partial<ReaderStyle> } = {}): Stage6Preferences => ({
  appearance: { theme: "", accent: "", language: "", eink: false, ...(patch.appearance ?? {}) },
  reader: { fontSize: 18, theme: "", font: "serif", leading: "normal", publisherStyles: true, publisherFonts: true, animations: true, ...(patch.reader ?? {}) },
});

test("i18n reuses the existing zh-Hans / en catalog entries and formats placeholders", () => {
  expect(stage6T("zh-Hans", "readerNotes")).toBe("笔记");
  expect(stage6T("en", "readerNotes")).toBe("Notes");
  expect(stage6T("zh-Hans", "readerBookmarkThis", { unit: "章" })).toBe("收藏本章");
  expect(stage6T("en", "readerBookmarkThis", { unit: "chapter" })).toBe("Bookmark chapter");
  expect(stage6T("zh-Hans", "readerNoteShowAI", { count: 2 })).toBe("显示 AI 笔记（已隐藏 2）");
  expect(stage6T("en", "readerNoteShowAI", { count: 2 })).toBe("Show AI Notes (2 hidden)");
  expect(stage6T("zh-Hans", "settingsDeviceLastSeen", { time: "2026-12-31 09:00" })).toBe("最近活跃 2026-12-31 09:00");
  expect(stage6T("en", "statusBookmarkSaved", { label: "Chapter 1" })).toBe("Bookmarked Chapter 1");
  expect(stage6T("zh-Hans", "statusE2EEActivated")).toBe("端到端加密已启用：此后同步的元数据与笔记加密，书籍文件不加密。");
  // unknown key falls back to the key itself
  expect(stage6T("en", "noSuchKey")).toBe("noSuchKey");
  // explicit override wins over the system locale; unknown system tags fall back to zh-Hans
  expect(resolveLocale("", "en-US")).toBe("en");
  expect(resolveLocale("zh-Hans", "en")).toBe("zh-Hans");
  expect(resolveLocale("", "fr-FR")).toBe("zh-Hans");
  expect(languageName("", "zh-Hans")).toBe("跟随系统");
  expect(languageName("", "en")).toBe("System Default");
  expect(languageName("en", "zh-Hans")).toBe("English");
  expect(languageName("zh-Hans", "en")).toBe("简体中文");
  // the new e-ink switch strings exist in both catalogs
  expect(stage6T("zh-Hans", "eInkMode")).toBe("墨水屏模式");
  expect(stage6T("en", "eInkMode")).toBe("E-Ink Mode");
  expect(stage6T("en", "eInkModeSub")).toBe("Disable animations and use high-contrast black-and-white colors");
});

test("note colours, titles and truncation follow the Go helpers", () => {
  expect(noteColorHex("yellow")).toBe("#f5b82e");
  expect(noteColorHex("green")).toBe("#34c759");
  expect(noteColorHex("blue")).toBe("#0a84ff");
  expect(noteColorHex("pink")).toBe("#ff375f");
  expect(noteColorHex("unknown")).toBe("#f5b82e");
  expect(noteColorHex("pink", true)).toBe("#000000");
  expect(noteColorHex("blue", true)).toBe("#000000");
  expect(noteColorNameKey("pink")).toBe("readerNoteColorPink");
  expect(nextNoteColor("")).toBe("yellow");
  expect(nextNoteColor("yellow")).toBe("green");
  expect(nextNoteColor("green")).toBe("blue");
  expect(nextNoteColor("blue")).toBe("pink");
  expect(nextNoteColor("pink")).toBe("yellow");
  expect(noteSummaryTitle("  first\n\n second\tthird ", "(empty)")).toBe("first second third");
  expect(noteSummaryTitle("   ", "(empty)")).toBe("(empty)");
  expect(noteSummaryTitle("字".repeat(70), "(empty)")).toBe("字".repeat(60) + "…");
  expect(noteSummaryTitle("字".repeat(60), "(empty)")).toBe("字".repeat(60));
  expect(truncateLabel("  第一章 起点  ", 4)).toBe("第一章 …");
  expect(truncateLabel("abc", 10)).toBe("abc");
  const textOnly: Annotation = { id: "n1", bookId: BOOK, locator: { kind: "epub" }, color: "pink", text: "只有划线", note: "", createdAt: "", updatedAt: "" };
  expect(noteTitle(textOnly, "zh-Hans")).toBe("只有划线");
  expect(noteTitle({ ...textOnly, text: "" }, "zh-Hans")).toBe("（无内容）");
  expect(noteTitle({ ...textOnly, text: "" }, "en")).toBe("(No content)");
});

test("default bookmark label uses the section title and 1-based count", () => {
  expect(defaultBookmarkLabel(FIXTURE_BOOK, { kind: "epub", spineIndex: 1 }, [], "zh-Hans")).toBe("第二章 风暴 · 1");
  const existing: Bookmark[] = [{ id: "m", bookId: BOOK, locator: { kind: "epub" }, label: "x", createdAt: "" }];
  expect(defaultBookmarkLabel(FIXTURE_BOOK, { kind: "epub", spineIndex: 1 }, existing, "en")).toBe("第二章 风暴 · 2");
  expect(defaultBookmarkLabel(FIXTURE_BOOK, { kind: "epub", spineIndex: 99 }, [], "en")).toBe("section · 1");
});

test("visible notes, AI hiding, highlights and colour counts", () => {
  const b = new MockStage6Backend();
  const all = b.annotations(BOOK);
  expect(all.length).toBe(4);
  expect(countAINotes(all)).toBe(1);
  expect(visibleNotes(all, false).length).toBe(4);
  expect(visibleNotes(all, true).length).toBe(3);
  expect(visibleNotes(all, true).every((n) => n.source !== "ai")).toBe(true);
  expect(visibleNotes(all, false, "green").length).toBe(1);
  expect(highlights(all).length).toBe(3);
  expect(highlights(all, "pink").length).toBe(1);
  expect(highlights(all, "blue").length).toBe(0);
  expect(colorCounts(all)).toEqual({ yellow: 1, green: 1, blue: 1, pink: 1 });
});

test("theme tokens: system, light, dark, accent swatches and the E-Ink switch", () => {
  const sys = prefs();
  expect(resolveTheme(sys.appearance, false).name).toBe("light");
  expect(resolveTheme(sys.appearance, true).name).toBe("dark");
  expect(themeOf({ appearance: { theme: "light" } }, true).name).toBe("light");
  expect(themeOf({ appearance: { theme: "dark" } }, false).name).toBe("dark");
  // Go accentSwatches light/dark pairs
  expect(ACCENT_SWATCHES.map((s) => s.id)).toEqual(["blue", "ember", "purple", "pink", "green", "graphite"]);
  expect(themeOf({ appearance: { accent: "ember" } }, false).accent).toBe("#c8622a");
  expect(themeOf({ appearance: { accent: "ember" } }, true).accent).toBe("#e0824d");
  expect(themeOf({ appearance: { accent: "green" } }, false).accent).toBe("#248a3d");
  expect(themeOf({ appearance: { accent: "graphite" } }, true).accent).toBe("#8e8e93");
  expect(themeOf({ appearance: { accent: "blue" } }, true).accent).toBe("#0a84ff");
  // E-Ink wins over mode and accent: pure black on white, no shadow, no motion, square corners
  const eink = themeOf({ appearance: { theme: "dark", accent: "pink", eink: true } }, true);
  expect(eink).toEqual(EINK_THEME);
  expect(eink.background).toBe("#ffffff");
  expect(eink.text).toBe("#000000");
  expect(eink.accent).toBe("#000000");
  expect(eink.border).toBe("#000000");
  expect(eink.shadow).toBe(null);
  expect(eink.animations).toBe(false);
  expect(eink.radius).toBe(2);
  expect(eink.eink).toBe(true);
  expect(themeOf({}, false).shadow).not.toBe(null);
});

test("E-Ink mode disables motion and forces high-contrast reading colours", () => {
  expect(motionEnabled(prefs())).toBe(true);
  expect(motionEnabled(prefs({ reader: { animations: false } }))).toBe(false);
  expect(motionEnabled(prefs({ reader: { theme: "eink" } }))).toBe(false);
  // the switch is on, but the e-ink switch overrides it
  expect(motionEnabled(prefs({ appearance: { eink: true }, reader: { animations: true } }))).toBe(false);
  expect(prefs({ appearance: { eink: true } }).reader.animations).toBe(true);

  const light = themeOf({}, false);
  const dark = themeOf({}, true);
  expect(readerColors(prefs({ reader: { theme: "sepia" } }).reader, light)).toEqual({ background: "#f7f1e3", text: "#3d3226", muted: "#8a7965" });
  expect(readerColors(prefs({ reader: { theme: "dark" } }).reader, light)).toEqual({ background: "#141416", text: "#dcdce0", muted: "#86868e" });
  expect(readerColors(prefs().reader, dark).background).toBe("#161618");
  // explicit E-Ink reader theme or the app-wide E-Ink mode both give white/black
  expect(readerColors(prefs({ reader: { theme: "eink" } }).reader, light)).toEqual({ background: "#ffffff", text: "#000000", muted: "#333333" });
  expect(readerColors(prefs({ reader: { theme: "sepia" } }).reader, EINK_THEME)).toEqual({ background: "#ffffff", text: "#000000", muted: "#333333" });

  expect(readerFontFamily("serif")).toContain("Songti SC");
  expect(readerFontFamily("sans")).toContain("PingFang SC");
  expect(readerFontFamily("kai")).toContain("Kaiti SC");
  expect(readerFontFamily("mono")).toContain("SF Mono");
  expect(readerThemeLabelKey("eink")).toBe("readerThemeEink");
  expect(readerFontLabelKey("kai")).toBe("readerFontKai");
  expect(readerLeadingLabelKey("relaxed")).toBe("readerLeadingRelaxed");
  expect(clampFontSize(5)).toBe(12);
  expect(clampFontSize(99)).toBe(36);
  expect(clampFontSize(18.4)).toBe(18);
  expect(formatFontSize(22)).toBe("22px");
});

test("citations, locators, device times and key masking", () => {
  const zh: Stage6Locale = "zh-Hans";
  const en: Stage6Locale = "en";
  expect(citationTarget({ chunkId: "2", title: "第三章 归途", cfi: "epubcfi(/6/6!/4/2/2)" }, zh)).toEqual({ spineIndex: 2, cfi: "epubcfi(/6/6!/4/2/2)", label: "第三章 归途" });
  expect(citationTarget({ chunkId: "1" }, zh)).toEqual({ spineIndex: 1, cfi: "", label: "节选 1" });
  expect(citationTarget({ chunkId: "1" }, en).label).toBe("Excerpt 1");
  expect(citationTarget({ chunkId: "not-a-number", cfi: "x" }, en).spineIndex).toBe(0);
  expect(citationLabel({ chunkId: "3", title: "  " }, zh)).toBe("节选 3");
  expect(locatorTarget({ kind: "epub", spineIndex: 1, cfi: "c" }, "第二章")).toEqual({ spineIndex: 1, cfi: "c", label: "第二章" });
  expect(locatorTarget({ kind: "pdf" }, "p").spineIndex).toBe(0);
  expect(locatorLabel({ kind: "epub", spineIndex: 1 }, zh)).toBe("章 2");
  expect(locatorLabel({ kind: "pdf", page: 4 }, en)).toBe("pg 5");
  expect(formatDeviceTime(0)).toBe("");
  expect(formatDeviceTime(1_700_000_000_000)).not.toBe("");
  const seen = deviceLastSeen({ id: "d", name: "n", platform: "macOS", lastSeenAt: 1_700_000_000_000, current: false }, en);
  expect(seen.startsWith("macOS · Last active ")).toBe(true);
  expect(deviceLastSeen({ id: "d", name: "n", platform: "Linux", lastSeenAt: 0, current: false }, en)).toBe("Linux");
  expect(maskKey("sk-demo-emberquire-2026")).toBe("sk-••••••2026");
  expect(maskKey("abc1234")).toBe("••••••");
  expect(isSecureURL("https://sync.example.com/v1")).toBe(true);
  expect(isSecureURL("http://localhost:8787/v1")).toBe(true);
  expect(isSecureURL("http://sync.example.com/v1")).toBe(false);
  expect(maskKey("")).toBe("");
  expect(maskKey("abc")).toBe("••••");
});

test("mock backend: bookmark create, rename, delete and per-book filtering", () => {
  const b = new MockStage6Backend();
  expect(b.bookmarks(BOOK).length).toBe(3);
  expect(b.bookmarks("another-book").length).toBe(0);
  const added = b.addBookmark(BOOK, { kind: "epub", spineIndex: 2, cfi: "epubcfi(/6/6!/4/2/2)" }, "  新书签  ");
  expect(added.id).toBe("bm-101");
  expect(added.label).toBe("新书签");
  expect(added.createdAt.endsWith("Z")).toBe(true);
  expect(b.bookmarks(BOOK).length).toBe(4);
  b.renameBookmark(added.id, "改过的书签");
  expect(b.bookmarks(BOOK).find((m) => m.id === added.id)?.label).toBe("改过的书签");
  expect(() => b.renameBookmark(added.id, "   ")).toThrow();
  expect(() => b.renameBookmark("missing", "x")).toThrow();
  b.deleteBookmark(added.id);
  expect(b.bookmarks(BOOK).length).toBe(3);
  expect(() => b.deleteBookmark(added.id)).toThrow();
});

test("mock backend: annotation upsert keeps ids and creation time, delete removes", () => {
  const b = new MockStage6Backend();
  const created = b.upsertAnnotation({ id: "", bookId: BOOK, locator: { kind: "epub", spineIndex: 1, cfi: "c1" }, color: "green", text: "划线", note: "  一条新笔记  ", createdAt: "", updatedAt: "" });
  expect(created.id).toBe("an-101");
  expect(created.note).toBe("一条新笔记");
  expect(created.createdAt !== "").toBe(true);
  expect(b.annotations(BOOK).length).toBe(5);
  const updated = b.upsertAnnotation({ ...created, color: "pink", note: "改过了" });
  expect(updated.id).toBe(created.id);
  expect(updated.createdAt).toBe(created.createdAt);
  expect(updated.color).toBe("pink");
  expect(b.annotations(BOOK).find((n) => n.id === created.id)?.note).toBe("改过了");
  // editing an AI note keeps its source unless explicitly cleared
  const ai = b.annotations(BOOK).find((n) => n.source === "ai");
  expect(ai).toBeDefined();
  const edited = b.upsertAnnotation({ ...(ai as Annotation), note: "人工修订" });
  expect(edited.source).toBe("ai");
  expect(edited.id).toBe((ai as Annotation).id);
  b.deleteAnnotation(created.id);
  expect(b.annotations(BOOK).length).toBe(4);
  expect(() => b.deleteAnnotation(created.id)).toThrow();
});

test("mock backend: AI conversations, citations, summarize and save as note", () => {
  const b = new MockStage6Backend();
  expect(b.conversations(BOOK).map((c) => c.id)).toEqual(["conv-1", "conv-2"]);
  expect(b.messages("conv-1").length).toBe(4);
  expect(b.messages("conv-1")[1].citations?.map((c) => c.chunkId)).toEqual(["1", "2"]);

  const first = b.ask(BOOK, "", "风从哪里来？", 1, "ask");
  expect(first.newConversation).toBe(true);
  expect(first.conversation.id).toBe("conv-101");
  expect(first.conversation.title).toBe("风从哪里来？");
  expect(first.messages.length).toBe(2);
  expect(first.messages[0].role).toBe("user");
  expect(first.messages[1].role).toBe("assistant");
  expect(first.messages[1].content).toContain("看不见的河");
  expect(first.messages[1].citations?.map((c) => c.title)).toEqual(["第二章 风暴", "第三章 归途"]);
  expect(b.conversations(BOOK).length).toBe(3);

  const second = b.ask(BOOK, first.conversation.id, "再讲讲罗盘", 1, "ask");
  expect(second.newConversation).toBe(false);
  expect(second.messages.length).toBe(4);
  expect(second.messages[3].citations?.map((c) => c.chunkId)).toEqual(["1"]);

  const summarized = b.ask(BOOK, "", "请总结本章节的主要内容，列出要点和关键术语。", 2, "summarize");
  expect(summarized.newConversation).toBe(true);
  expect(summarized.messages[1].content).toContain("第三章 归途");
  expect(summarized.messages[1].citations?.map((c) => c.chunkId)).toEqual(["2"]);
  expect(() => b.ask(BOOK, "", "   ", 1, "ask")).toThrow();

  const before = b.annotations(BOOK).length;
  const note = b.summarizeToNote(BOOK, 2);
  expect(note.source).toBe("ai");
  expect(note.color).toBe("blue");
  expect(note.note).toContain("第三章 归途");
  expect(note.locator.spineIndex).toBe(2);
  expect(b.annotations(BOOK).length).toBe(before + 1);

  b.deleteConversation(first.conversation.id);
  expect(b.conversations(BOOK).length).toBe(3);
  expect(b.messages(first.conversation.id).length).toBe(0);
  expect(() => b.deleteConversation(first.conversation.id)).toThrow();
});

test("mock backend: sync, E2EE unlock/enable, devices, uploads and AI config", () => {
  const b = new MockStage6Backend();
  const start = b.syncStatus();
  expect(start.signedIn).toBe(true);
  expect(start.e2ee).toBe("locked");

  // sync while E2EE is locked stays local
  const lockedSync = b.syncNow();
  expect(lockedSync.locked).toBe(true);
  expect(lockedSync.status.lastSync).toBe(start.lastSync);

  expect(() => b.e2ee("wrong-passphrase")).toThrow();
  const unlocked = b.e2ee(MOCK_PASSPHRASE);
  expect(unlocked.activated).toBe(false);
  expect(unlocked.status.e2ee).toBe("unlocked");
  const synced = b.syncNow();
  expect(synced.locked).toBe(false);
  expect(synced.status.lastSync).toBe("2026-12-31 10:47");
  // already unlocked: idempotent
  expect(b.e2ee("anything").status.e2ee).toBe("unlocked");

  const devs = b.devices();
  expect(devs.map((d) => d.id)).toEqual(["dev-1", "dev-2", "dev-3"]);
  expect(devs.filter((d) => d.current).length).toBe(1);
  expect(() => b.revokeDevice("dev-1")).toThrow();
  b.revokeDevice("dev-2");
  expect(b.devices().map((d) => d.id)).toEqual(["dev-1", "dev-3"]);

  expect(b.setUploadBooks(false).uploadBooks).toBe(false);
  expect(b.setUploadBooks(true).uploadBooks).toBe(true);

  const cfg = b.aiConfig();
  expect(cfg.apiKey).toBe("sk-demo-emberquire-2026");
  b.saveAIConfig({ ...cfg, model: "  gpt-5-mini ", apiKey: "", summaryModel: " mini ", embedModel: "" });
  const saved = b.aiConfig();
  expect(saved.model).toBe("gpt-5-mini");
  expect(saved.summaryModel).toBe("mini");
  expect(saved.embedModel).toBe("");
  expect(saved.apiKey).toBe(cfg.apiKey); // empty key keeps the stored one
  b.saveAIConfig({ ...saved, apiKey: "sk-new-key-1234" });
  expect(b.aiConfig().apiKey).toBe("sk-new-key-1234");
  expect(() => b.saveAIConfig({ ...saved, baseURL: "not a url" })).toThrow();
  expect(() => b.saveAIConfig({ ...saved, baseURL: "http://api.example.com/v1" })).toThrow();
  expect(b.saveAIConfig({ ...saved, baseURL: "http://localhost:11434/v1" }) === undefined).toBe(true);
  expect(b.aiConfig().baseURL).toBe("http://localhost:11434/v1");

  const out = b.logout();
  expect(out.signedIn).toBe(false);
  expect(out.e2ee).toBe("off");
  expect(b.devices().length).toBe(0);

  expect(() => b.sendCode("https://sync.example.com/v1", "bad")).toThrow();
  expect(() => b.sendCode("http://sync.example.com/v1", "reader@example.com")).toThrow();
  expect(b.sendCode("https://sync.example.com/v1", "reader@example.com").devCode).toBe(MOCK_DEV_CODE);
  expect(() => b.verifyCode("https://sync.example.com/v1", "reader@example.com", "000000")).toThrow();
  const signedIn = b.verifyCode("https://sync.example.com/v1/", "reader@example.com", MOCK_DEV_CODE);
  expect(signedIn.signedIn).toBe(true);
  expect(signedIn.account).toBe("reader@example.com");
  expect(signedIn.server).toBe("https://sync.example.com/v1");
  expect(signedIn.e2ee).toBe("off");
  // a fresh account enables E2EE with its first passphrase
  const enabled = b.e2ee(MOCK_PASSPHRASE);
  expect(enabled.activated).toBe(true);
  expect(enabled.status.e2ee).toBe("unlocked");
});

test("preferences round-trip (appearance, e-ink, reader style)", () => {
  const b = new MockStage6Backend();
  const initial = b.preferences();
  expect(initial.appearance).toEqual({ theme: "", accent: "", language: "", eink: false });
  expect(initial.reader).toEqual({ fontSize: 18, theme: "", font: "serif", leading: "normal", publisherStyles: true, publisherFonts: true, animations: true });
  const next = prefs({
    appearance: { theme: "dark", accent: "ember", language: "en", eink: true },
    reader: { fontSize: 22, theme: "sepia", font: "kai", leading: "relaxed", publisherStyles: false, publisherFonts: false, animations: false },
  });
  b.savePreferences(next);
  expect(b.preferences()).toEqual(next);
  // returned copies do not alias the store
  const read = b.preferences();
  read.appearance.eink = false;
  expect(b.preferences().appearance.eink).toBe(true);
});

test("adaptRustBinding speaks the stage 2 JSON contract and the stage 5 services", () => {
  const store = new FakeStoreBinding();
  const services = new MockStage6Backend();
  const binding = adaptRustBinding(store, services);

  const mark = binding.addBookmark(BOOK, { kind: "epub", spineIndex: 1, cfi: "epubcfi(/6/4)" }, "新书签");
  expect(mark.id).toBe("bm-1");
  expect(store.calls).toContain('addBookmarkJson(book-shanhai,{"kind":"epub","spineIndex":1,"cfi":"epubcfi(/6/4)"},新书签)');
  expect(binding.bookmarks(BOOK).map((m) => m.label)).toEqual(["新书签"]);
  binding.renameBookmark("bm-1", "改名");
  expect(binding.bookmarks(BOOK)[0].label).toBe("改名");
  binding.deleteBookmark("bm-1");
  expect(binding.bookmarks(BOOK).length).toBe(0);

  const note = binding.upsertAnnotation({ id: "", bookId: BOOK, locator: { kind: "epub", spineIndex: 0 }, color: "yellow", note: "手写", createdAt: "", updatedAt: "" });
  expect(note.id).toBe("an-2");
  expect(binding.annotations(BOOK).map((n) => n.note)).toEqual(["手写"]);
  binding.deleteAnnotation(note.id);
  expect(binding.annotations(BOOK).length).toBe(0);

  const conv: Conversation = { id: "c1", bookId: BOOK, title: "新会话", createdAt: "2026-12-31T00:00:00Z" };
  store.convos.push(conv);
  const msg: Message = { id: "m1", conversationId: "c1", role: "user", content: "你好", createdAt: "2026-12-31T00:00:01Z" };
  store.msgs.push(msg);
  expect(binding.conversations(BOOK)).toEqual([conv]);
  expect(binding.messages("c1")).toEqual([msg]);
  binding.deleteConversation("c1");
  expect(store.convos.length).toBe(0);

  // preferences map to the same local/synced setting keys as Go
  binding.savePreferences(prefs({
    appearance: { theme: "dark", accent: "purple", language: "en", eink: true },
    reader: { fontSize: 21, theme: "eink", font: "mono", leading: "relaxed", publisherStyles: false, publisherFonts: true, animations: false },
  }));
  expect(store.settings["ui.theme"]).toBe("dark");
  expect(store.settings["ui.accent"]).toBe("purple");
  expect(store.settings["ui.language"]).toBe("en");
  expect(store.settings["ui.eink"]).toBe("true");
  expect(store.settings["reader.theme"]).toBe("eink");
  expect(store.settings["reader.font"]).toBe("mono");
  expect(store.settings["reader.font_size"]).toBe("21");
  expect(store.settings["reader.line_height"]).toBe("2.3");
  expect(store.settings["reader.animations"]).toBe("0");
  expect(store.settings["reader.publisher_styles"]).toBe("0");
  expect(store.settings["reader.publisher_fonts"]).toBe("1");
  expect(store.synced["reader.theme"]).toBe(true);
  expect(store.synced["ui.eink"]).toBe(false);
  const back = binding.preferences();
  expect(back.appearance).toEqual({ theme: "dark", accent: "purple", language: "en", eink: true });
  expect(back.reader).toEqual({ fontSize: 21, theme: "eink", font: "mono", leading: "relaxed", publisherStyles: false, publisherFonts: true, animations: false });

  // service methods pass straight through
  expect(binding.syncStatus().e2ee).toBe("locked");
  expect(binding.aiConfig().apiKey).toBe("sk-demo-emberquire-2026");
  expect(binding.ask(BOOK, "", "风从哪里来？", 1, "ask").messages.length).toBe(2);
});

/** In-memory stand-in for the planned stage 2 `Library` JSON methods. */
class FakeStoreBinding {
  marks: Bookmark[] = [];
  notes: Annotation[] = [];
  convos: Conversation[] = [];
  msgs: Message[] = [];
  settings: Record<string, string> = {};
  synced: Record<string, boolean> = {};
  calls: string[] = [];
  private seq = 0;

  bookmarksJson(bookId: string): string {
    return JSON.stringify(this.marks.filter((m) => m.bookId === bookId));
  }
  addBookmarkJson(bookId: string, locatorJson: string, label: string): string {
    this.calls.push(`addBookmarkJson(${bookId},${locatorJson},${label})`);
    this.seq += 1;
    const mark: Bookmark = { id: `bm-${this.seq}`, bookId, locator: JSON.parse(locatorJson) as Locator, label, createdAt: "2026-12-31T00:00:00Z" };
    this.marks.push(mark);
    return JSON.stringify(mark);
  }
  renameBookmarkJson(id: string, label: string): void {
    const m = this.marks.find((x) => x.id === id);
    if (m) m.label = label;
  }
  deleteBookmark(id: string): void {
    this.marks = this.marks.filter((m) => m.id !== id);
  }
  annotationsJson(bookId: string): string {
    return JSON.stringify(this.notes.filter((n) => n.bookId === bookId));
  }
  upsertAnnotationJson(json: string): string {
    const note = JSON.parse(json) as Annotation;
    if (note.id === "") {
      this.seq += 1;
      note.id = `an-${this.seq}`;
    }
    note.updatedAt = "2026-12-31T00:00:01Z";
    this.notes = this.notes.filter((n) => n.id !== note.id).concat([note]);
    return JSON.stringify(note);
  }
  deleteAnnotation(id: string): void {
    this.notes = this.notes.filter((n) => n.id !== id);
  }
  conversationsJson(bookId: string): string {
    return JSON.stringify(this.convos.filter((c) => c.bookId === bookId));
  }
  createConversationJson(bookId: string, title: string): string {
    const conv: Conversation = { id: `c-${++this.seq}`, bookId, title, createdAt: "2026-12-31T00:00:00Z" };
    this.convos.push(conv);
    return JSON.stringify(conv);
  }
  messagesJson(conversationId: string): string {
    return JSON.stringify(this.msgs.filter((m) => m.conversationId === conversationId));
  }
  addMessageJson(json: string): string {
    const msg = JSON.parse(json) as Message;
    this.msgs.push(msg);
    return JSON.stringify(msg);
  }
  deleteConversation(id: string): void {
    this.convos = this.convos.filter((c) => c.id !== id);
    this.msgs = this.msgs.filter((m) => m.conversationId !== id);
  }
  setting(key: string): string {
    return this.settings[key] ?? "";
  }
  setSetting(key: string, value: string, synced: boolean): void {
    this.settings[key] = value;
    this.synced[key] = synced;
  }
}
