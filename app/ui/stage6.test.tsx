// Headless UI tests for stage 6 (`nsh test`): the notes / highlights /
// bookmarks panel, the AI assistant with citation jumps, and the account /
// sync / E2EE / theme / fonts / language page, all over the in-memory mock
// backend in `stage6.ts` (the real stage 2/5 bindings are not merged yet).
import { expect, open, test } from "nsh/test";
import { MOCK_DEV_CODE, MOCK_PASSPHRASE, languageName, stage6T } from "./stage6";

const zh = (key: string, args: Record<string, string | number> = {}) => stage6T("zh-Hans", key, args);
const en = (key: string, args: Record<string, string | number> = {}) => stage6T("en", key, args);

const NAV_NOTES = zh("navNotes");
const NAV_AI = zh("navAI");
const NAV_ACCOUNT = zh("navAccount");
const TAB = (key: string) => `${NAV_NOTES} · ${zh(key)}`;

const DESKTOP = { width: 1280, height: 900 };
const TALL = { width: 1280, height: 2100 };

test("notes: hide AI notes, create with a colour, edit and delete", async () => {
  const app = await open("./stage6-app.tsx", DESKTOP);
  // the panel opens on Notes over the mock reading surface
  expect(app.shows("text:" + zh("readerNoteAIBadge"))).toBe(true);
  expect(app.shows("text:风从山口灌进来，像一条看不见的河。")).toBe(true);

  // AI notes can be hidden and shown again
  await app.press(zh("readerNoteHideAI"));
  await app.waitFor("text:" + zh("readerNoteHideAI"), { state: "gone" });
  expect(app.shows("text:" + zh("readerNoteAIBadge"))).toBe(false);
  expect(app.shows(zh("readerNoteShowAI", { count: 1 }))).toBe(true);
  await app.press(zh("readerNoteShowAI", { count: 1 }));
  await app.waitFor("text:" + zh("readerNoteAIBadge"));

  // new note, anchored to the current section, with the green swatch
  await app.type(zh("readerNoteLabel"), "测试笔记：罗盘象征方向");
  await app.press(zh("readerNoteColorLabel", { name: zh("readerNoteColorGreen") }));
  await app.press(zh("commonSave"));
  await app.waitFor("text:测试笔记：罗盘象征方向");
  expect(app.shows("text:" + zh("statusNoteSaved"))).toBe(true);

  // edit the first note: the composer switches to Update, keeps the colour choice
  const firstNote = "风从山口灌进来，像一条看不见的河。";
  await app.press(`${zh("readerNoteEdit")} ${firstNote}`);
  await app.waitFor(zh("commonUpdate"));
  await app.clear(zh("readerNoteLabel"));
  await app.type(zh("readerNoteLabel"), "修订：风像一条看不见的河");
  await app.press(zh("readerNoteColorLabel", { name: zh("readerNoteColorBlue") }));
  await app.press(zh("commonUpdate"));
  await app.waitFor("text:修订：风像一条看不见的河");
  // after saving, the composer is back to its blank state (no Cancel/Update)
  expect(app.shows("text:" + zh("commonCancel"))).toBe(false);
  expect(app.shows(zh("commonUpdate"))).toBe(false);

  // delete the edited note
  await app.press(`${zh("readerNoteDelete")} 修订：风像一条看不见的河`);
  await app.waitFor("text:修订：风像一条看不见的河", { state: "gone" });
});

test("highlights: colour filter, and tapping one jumps to the quoted passage", async () => {
  const app = await open("./stage6-app.tsx", DESKTOP);
  await app.press(TAB("notesTabHighlights"));
  const yellow = "风从山口灌进来，像一条看不见的河。";
  const green = "船老大把缆绳在手背上绕了三圈。";
  const pink = "灯塔亮起来的时候，整座岛都安静了。";
  await app.waitFor("text:" + green);
  expect(app.shows(zh("readerHighlightJump", { label: yellow }))).toBe(true);
  expect(app.shows(zh("readerHighlightJump", { label: pink }))).toBe(true);
  // the AI summary note is not a highlight
  expect(app.count(zh("readerHighlightJump", { label: "anything" }))).toBe(0);

  // filter to green: only the green quote stays
  await app.press(zh("readerNoteColorGreen"));
  await app.waitFor("text:" + green);
  expect(app.shows(zh("readerHighlightJump", { label: yellow }))).toBe(false);
  expect(app.shows(zh("readerHighlightJump", { label: pink }))).toBe(false);

  // back to all colours
  await app.press(zh("notesColorFilterAll"));
  await app.waitFor("text:" + zh("readerNoteColorPink"));

  // jumping from the pink highlight moves the reader to chapter 3 at its CFI
  await app.press(zh("readerHighlightJump", { label: pink }));
  await app.waitFor("text:" + zh("readerJumped", { label: pink }));
  expect(app.texts().some((x) => x.includes("第三章 归途"))).toBe(true);
  expect(app.texts().some((x) => x.includes("epubcfi(/6/6!/4/2/2/2)"))).toBe(true);
});

test("bookmarks: add at the current section, rename, jump and delete", async () => {
  const app = await open("./stage6-app.tsx", DESKTOP);
  await app.press(TAB("readerBookmarks"));
  await app.waitFor("text:灯塔亮起的那一段");
  expect(app.shows("text:第一章 起点 · 第 1 节")).toBe(true);

  // add: label follows the reader's default `{unit} {num}` over the current section
  await app.press(zh("readerBookmarkThis", { unit: zh("readerUnitChapterLong") }));
  await app.waitFor("text:第 4 章");
  expect(app.shows("text:" + zh("statusBookmarkSaved", { label: "第 4 章" }))).toBe(true);

  // rename the third bookmark
  await app.press(zh("readerRenameItem", { label: "灯塔亮起的那一段" }));
  await app.waitFor(zh("readerBookmarkNamePlaceholder"));
  await app.clear(zh("readerBookmarkNamePlaceholder"));
  await app.type(zh("readerBookmarkNamePlaceholder"), "归途的灯塔");
  await app.press(zh("commonSave"));
  await app.waitFor("text:归途的灯塔");
  expect(app.shows("text:" + zh("statusBookmarkRenamed"))).toBe(true);
  expect(app.shows("text:灯塔亮起的那一段")).toBe(false);

  // jump to a bookmark in chapter 1: the reading surface moves there
  await app.press(zh("readerBookmarkJump", { label: "第一章 起点 · 第 1 节" }));
  await app.waitFor("text:" + zh("readerJumped", { label: "第一章 起点 · 第 1 节" }));
  expect(app.texts().some((x) => x.includes("第一章 起点"))).toBe(true);
  expect(app.texts().some((x) => x.includes("epubcfi(/6/2!/4/2/2)"))).toBe(true);

  // delete the renamed bookmark
  await app.press(zh("readerDeleteItem", { label: "归途的灯塔" }));
  await app.waitFor("text:归途的灯塔", { state: "gone" });
});

test("AI assistant: citation jump, conversation switch, ask, summarize and save as note", async () => {
  const app = await open("./stage6-app.tsx", DESKTOP);
  await app.press(NAV_AI);
  await app.waitFor("text:" + zh("readerAITitle"));
  await app.waitFor(zh("aiCitationJump", { label: "第二章 风暴" }));
  expect(app.shows(zh("aiCitationJump", { label: "第三章 归途" }))).toBe(true);

  // citation jump: pressing a citation moves the reader to that section and CFI
  await app.press(zh("aiCitationJump", { label: "第三章 归途" }));
  await app.waitFor("text:" + zh("aiCitationJumped", { label: "第三章 归途" }));
  await app.waitFor("text:灯塔亮起来的时候，整座岛都安静了。");
  expect(app.texts().some((x) => x.includes("第三章 归途"))).toBe(true);
  expect(app.texts().some((x) => x.includes("epubcfi(/6/6!/4/2/2/2)"))).toBe(true);

  // switch to another conversation thread
  await app.press(zh("aiChatChip", { title: "总结第三章" }));
  await app.waitFor("text:/归途一章有三层收束/");
  expect(app.shows("text:请总结本节的要点")).toBe(true);
  expect(app.shows(zh("aiCitationJump", { label: "第二章 风暴" }))).toBe(false);

  // new chat: empty state, then ask a question → a new conversation with citations
  await app.press(zh("readerAINewChat"));
  await app.waitFor("text:" + zh("readerAIEmptyTitle"));
  await app.type(zh("readerAIAskLabel"), "风从哪里来？");
  await app.press(zh("readerAIAsk"));
  await app.waitFor("text:/作者把灌进山口的风比作/");
  expect(app.shows(zh("aiChatChip", { title: "风从哪里来？" }))).toBe(true);
  expect(app.shows(zh("aiCitationJump", { label: "第二章 风暴" }))).toBe(true);
  expect(app.shows(zh("aiCitationJump", { label: "第三章 归途" }))).toBe(true);
  expect(app.shows("text:" + zh("statusAIAnswered"))).toBe(true);

  // summarize the current section (chapter 3 after the citation jump)
  await app.press(zh("readerAISummarize", { unit: zh("readerUnitChapterLong") }));
  await app.waitFor("text:/请总结本章的主要内容/");
  await app.waitFor("text:/本节（第三章 归途）要点/");
  expect(app.shows("text:" + zh("statusAIAnswered"))).toBe(true);

  // save as note: an AI note anchored to chapter 3 is created and the panel switches to Notes
  await app.press(zh("readerAISaveAsNote"));
  await app.waitFor("text:" + zh("statusAISummarySaved"));
  await app.waitFor("text:/## 第三章 归途 · 要点/");
  expect(app.shows("text:" + zh("readerNoteAIBadge"))).toBe(true);
  // two AI notes now sit in the list
  expect(app.texts().filter((t) => t === zh("readerNoteAIBadge")).length).toBe(2);
  expect(app.shows(zh("aiChatChip", { title: "风从哪里来？" }))).toBe(false);
});

test("account: sync status, E2EE unlock, devices, uploads and AI settings", async () => {
  const app = await open("./stage6-app.tsx", TALL);
  await app.press(NAV_ACCOUNT);
  await app.waitFor("text:" + zh("settingsTitle"));
  expect(app.shows("text:" + zh("settingsSectionAppearance"))).toBe(true);
  expect(app.shows("text:" + zh("settingsSectionAccount"))).toBe(true);
  expect(app.shows("text:" + zh("settingsSectionDevices"))).toBe(true);
  expect(app.shows("text:" + zh("settingsSectionAI"))).toBe(true);
  expect(app.shows("text:jin@example.com")).toBe(true);
  expect(app.shows("text:" + zh("settingsSignedIn"))).toBe(true);

  // sync while E2EE is locked asks for the passphrase first
  await app.press(zh("shelfSyncNow"));
  await app.waitFor("text:" + zh("statusE2EELockedSyncNow"));
  expect(app.shows("text:" + zh("accountE2EELocked"))).toBe(true);

  // wrong passphrase keeps it locked
  await app.type(zh("settingsPassphraseLabel"), "wrong-passphrase");
  await app.press(zh("settingsE2EEUnlock"));
  await app.waitFor("text:" + zh("statusWrongPassphrase"));
  expect(app.shows("text:✓ " + zh("settingsE2EEUnlocked"))).toBe(false);

  // the right passphrase unlocks and sync resumes
  await app.clear(zh("settingsPassphraseLabel"));
  await app.type(zh("settingsPassphraseLabel"), MOCK_PASSPHRASE);
  await app.press(zh("settingsE2EEUnlock"));
  await app.waitFor("text:" + zh("statusE2EEUnlocked"));
  expect(app.shows("text:✓ " + zh("settingsE2EEUnlocked"))).toBe(true);
  expect(app.shows("text:" + zh("settingsE2EEEnabled"))).toBe(true);
  await app.press(zh("shelfSyncNow"));
  await app.waitFor("text:" + zh("statusSyncDone"));
  await app.waitFor("text:" + zh("shelfLastSynced", { time: "2026-12-31 10:47" }));

  // devices: revoke another device, keep this one
  expect(app.shows("text:jindeMacBook-Pro")).toBe(true);
  expect(app.shows("text:中甲的 iPhone")).toBe(true);
  expect(app.shows("text:arch")).toBe(true);
  await app.press(`${zh("settingsDeviceRevoke")} 中甲的 iPhone`);
  await app.waitFor("text:" + zh("statusDeviceRevoked"));
  await app.waitFor("text:中甲的 iPhone", { state: "gone" });
  expect(app.shows("text:jindeMacBook-Pro")).toBe(true);

  // book file uploads toggle
  await app.press(zh("settingsUploadBooks"));
  await app.waitFor("text:" + zh("statusUploadDisabled"));
  await app.press(zh("settingsUploadBooks"));
  await app.waitFor("text:" + zh("statusUploadEnabled"));

  // AI settings: the stored key is shown masked, never in the clear
  expect(app.shows("text:sk-••••••2026")).toBe(true);
  expect(app.texts().some((t) => t.includes("sk-demo-emberquire-2026"))).toBe(false);
  await app.clear(zh("settingsAIModel"));
  await app.type(zh("settingsAIModel"), "gpt-5-mini");
  await app.press(zh("settingsAISave"));
  await app.waitFor("text:" + zh("statusAISettingsSaved"));
});

test("theme, E-Ink switch and language: e-ink disables motion and high-contrast tokens apply, UI switches language", async () => {
  const app = await open("./stage6-app.tsx", TALL);
  await app.press(NAV_ACCOUNT);
  await app.waitFor("text:" + zh("settingsTitle"));

  // appearance mode and accent swatches are pressable
  await app.press(`${zh("settingsAppearance")} ${zh("readerThemeDark")}`);
  await app.press(zh("settingsAccentEmber"));
  // reader theme / font / size / leading controls
  await app.press(zh("readerThemeLabel", { name: zh("readerThemeEink") }));
  await app.press(`${zh("readerFont")} ${zh("readerFontKai")}`);
  await app.press(`${zh("readerFontSize")} +`);
  await app.waitFor("text:19px");
  await app.press(`${zh("readerLineHeight")} ${zh("readerLeadingRelaxed")}`);
  // an E-Ink reader theme already forces motion off
  await app.waitFor("text:" + zh("readerAnimationsOff"));

  // switch the reader back to auto, then turn on the app-wide E-Ink mode
  await app.press(zh("readerThemeLabel", { name: zh("readerThemeAuto") }));
  await app.waitFor("text:" + zh("readerAnimationsOn"));
  await app.press(zh("eInkMode"));
  await app.waitFor("text:" + zh("eInkOn"));
  await app.waitFor("text:" + zh("readerAnimationsOff"));
  expect(app.shows("text:" + zh("eInkModeSub"))).toBe(true);
  // the animations switch is disabled while E-Ink mode is on
  expect(app.enabled(zh("readerAnimations"))).toBe(false);

  // language: switch to English → every label follows at once
  await app.press(`${zh("settingsLanguage")} ${languageName("en", "zh-Hans")}`);
  await app.waitFor("text:" + en("settingsTitle"));
  await app.waitFor("text:" + en("settingsSectionAppearance"));
  await app.waitFor("text:" + en("eInkModeSub"));
  expect(app.shows("text:" + en("readerAnimationsOff"))).toBe(true);
  expect(app.shows("text:" + zh("settingsTitle"))).toBe(false);

  // turning E-Ink off in English reports in English and motion returns
  await app.press(en("eInkMode"));
  await app.waitFor("text:" + en("eInkOff"));
  await app.waitFor("text:" + en("readerAnimationsOn"));
  expect(app.enabled(en("readerAnimations"))).toBe(true);

  // back to Simplified Chinese
  await app.press(`${en("settingsLanguage")} ${languageName("zh-Hans", "en")}`);
  await app.waitFor("text:" + zh("settingsTitle"));
});

test("signed out: send code, sign in, enable E2EE on the fresh account", async () => {
  const app = await open("./stage6-app.tsx", TALL);
  await app.press(NAV_ACCOUNT);
  await app.waitFor("text:jin@example.com");

  await app.press(zh("settingsSignOut"));
  await app.waitFor("text:" + zh("statusSignedOut"));
  expect(app.shows("text:jin@example.com")).toBe(false);
  expect(app.shows(zh("settingsSendCode"))).toBe(true);
  // nothing to send without an email
  expect(app.enabled(zh("settingsSendCode"))).toBe(false);
  expect(app.shows(zh("settingsSignIn"))).toBe(false);

  await app.type(zh("settingsEmail"), "reader@example.com");
  expect(app.enabled(zh("settingsSendCode"))).toBe(true);
  await app.press(zh("settingsSendCode"));
  await app.waitFor("text:/验证码已发送，10 分钟内有效。/");
  await app.waitFor("text:/开发模式验证码：246810/");

  // the code field appears; Sign In stays disabled until six digits are typed
  await app.waitFor("text:" + zh("settingsCodePlaceholder"));
  expect(app.enabled(zh("settingsSignIn"))).toBe(false);
  await app.type(zh("settingsCode"), MOCK_DEV_CODE);
  expect(app.enabled(zh("settingsSignIn"))).toBe(true);
  await app.press(zh("settingsSignIn"));
  await app.waitFor("text:" + zh("statusSignedInPreparing"));
  await app.waitFor("text:reader@example.com");
  expect(app.shows("text:" + zh("settingsSectionDevices"))).toBe(true);

  // a fresh account has no E2EE yet: the first passphrase enables it
  expect(app.shows(zh("settingsE2EEEnable"))).toBe(true);
  expect(app.shows(zh("settingsE2EEUnlock"))).toBe(false);
  await app.type(zh("settingsPassphraseLabel"), MOCK_PASSPHRASE);
  await app.press(zh("settingsE2EEEnable"));
  await app.waitFor("text:" + zh("statusE2EEActivated"));
  expect(app.shows("text:✓ " + zh("settingsE2EEUnlocked"))).toBe(true);
});
