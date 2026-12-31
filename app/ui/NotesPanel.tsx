// Notes, coloured highlights and bookmarks panel (Go `ui/reader.go` notes /
// marks drawers + `reader.go` annotation helpers). Pure TSX over a
// `Stage6Backend`; the Rust binding is not merged yet, so the preview and
// tests use `mockStage6Backend()`.
import { Scroll, signal, Text, View } from "nsh";
import { Button, Input } from "nsh/base";
import {
  type Annotation,
  type Bookmark,
  type JumpTarget,
  NOTE_COLORS,
  type NoteColor,
  type Stage6Backend,
  type Stage6Locale,
  type ThemeTokens,
  countAINotes,
  highlights,
  locatorLabel,
  locatorTarget,
  noteColorHex,
  noteColorNameKey,
  noteTitle,
  readableError,
  stage6T,
  visibleNotes,
} from "./stage6";

export type NotesTab = "notes" | "highlights" | "bookmarks";

export interface NotesPanelProps {
  backend: Stage6Backend;
  bookId: string;
  bookTitle: string;
  sections: { index: number; title: string }[];
  locale: Stage6Locale;
  theme: ThemeTokens;
  /** Section the reader is on: new notes and bookmarks anchor here. */
  sectionIndex: number;
  /** Live section lookup (preferred over `sectionIndex` when the reader can move). */
  currentSection?: () => number;
  initialTab?: NotesTab;
  width?: number;
  onJump?: (target: JumpTarget) => void;
  onStatus?: (text: string) => void;
}

/** CFI of the first paragraph in a fixture section (matches `FIXTURE_BOOK`). */
function sectionCfi(index: number): string {
  return `epubcfi(/6/${2 + index * 2}!/4/2/2${index >= 2 ? "/2" : ""})`;
}

export function NotesPanel(props: NotesPanelProps) {
  const { backend, bookId, sections, locale, theme } = props;
  const t = (key: string, args: Record<string, string | number> = {}) => stage6T(locale, key, args);

  const tab = signal<NotesTab>(props.initialTab ?? "notes");
  const notes = signal<Annotation[]>(backend.annotations(bookId));
  const marks = signal<Bookmark[]>(backend.bookmarks(bookId));
  const draft = signal("");
  const noteColor = signal<NoteColor>("yellow");
  const editingNote = signal("");
  const hideAI = signal(false);
  const highlightColor = signal<"" | NoteColor>("");
  const editingMark = signal("");
  const markDraft = signal("");
  const status = signal("");

  const refreshNotes = () => notes.set(backend.annotations(bookId));
  const refreshMarks = () => marks.set(backend.bookmarks(bookId));

  const sectionAt = () => (props.currentSection ? Math.max(0, Math.floor(props.currentSection())) : props.sectionIndex);
  const currentSection = () => {
    const found = sections.find((s) => s.index === sectionAt());
    return found ? found.title : "";
  };
  const currentLocator = () => ({
    kind: "epub",
    spineIndex: sectionAt(),
    percent: 0.5,
    cfi: sectionCfi(sectionAt()),
  });

  const say = (text: string) => {
    status.set(text);
    if (props.onStatus) props.onStatus(text);
  };

  const resetComposer = () => {
    editingNote.set("");
    draft.set("");
    noteColor.set("yellow");
  };

  const saveNote = () => {
    try {
      const existing = notes().find((n) => n.id === editingNote());
      const base: Annotation = existing
        ? { ...existing }
        : {
            id: "",
            bookId,
            locator: currentLocator(),
            color: noteColor(),
            note: "",
            source: "",
            createdAt: "",
            updatedAt: "",
          };
      base.color = noteColor();
      // Editing an AI summary keeps the generated body unless the user rewrote it.
      base.note = draft().trim();
      if (existing && existing.source === "ai" && base.note === "") base.note = existing.note;
      backend.upsertAnnotation(base);
      refreshNotes();
      resetComposer();
      say(t("statusNoteSaved"));
    } catch (e) {
      say(t("statusNoteSaveFailed", { err: readableError(e) }));
    }
  };

  const startEditNote = (note: Annotation) => {
    editingNote.set(note.id);
    draft.set(note.note !== "" ? note.note : (note.text ?? ""));
    noteColor.set((NOTE_COLORS.includes(note.color as NoteColor) ? note.color : "yellow") as NoteColor);
    tab.set("notes");
  };

  const removeNote = (note: Annotation) => {
    try {
      backend.deleteAnnotation(note.id);
      refreshNotes();
      if (editingNote() === note.id) resetComposer();
    } catch (e) {
      say(t("statusNoteDeleteFailed", { err: readableError(e) }));
    }
  };

  const addMark = () => {
    try {
      const locator = currentLocator();
      const existing = marks();
      // Go `ReaderBookmarkDefaultLabel(unitLong, len(marks)+1)`; EPub sections are chapters.
      const label = t("readerBookmarkDefaultLabel", { unit: t("readerUnitChapterLong"), num: existing.length + 1 });
      const mark = backend.addBookmark(bookId, locator, label);
      refreshMarks();
      say(t("statusBookmarkSaved", { label: mark.label }));
    } catch (e) {
      say(t("statusBookmarkSaveFailed", { err: readableError(e) }));
    }
  };

  const saveMarkName = (mark: Bookmark) => {
    const name = markDraft().trim();
    if (name === "") return;
    try {
      backend.renameBookmark(mark.id, name);
      refreshMarks();
      editingMark.set("");
      markDraft.set("");
      say(t("statusBookmarkRenamed"));
    } catch (e) {
      say(t("statusBookmarkSaveFailed", { err: readableError(e) }));
    }
  };

  const removeMark = (mark: Bookmark) => {
    try {
      backend.deleteBookmark(mark.id);
      refreshMarks();
      if (editingMark() === mark.id) editingMark.set("");
    } catch (e) {
      say(t("statusBookmarkDeleteFailed", { err: readableError(e) }));
    }
  };

  const jump = (target: JumpTarget) => {
    if (props.onJump) props.onJump(target);
    say(t("readerJumped", { label: target.label }));
  };

  const chipStyle = (active: boolean) => ({
    paddingHorizontal: 10,
    paddingVertical: 5,
    borderRadius: 999,
    borderWidth: theme.eink ? 2 : 1,
    borderColor: active ? theme.accent : theme.border,
    backgroundColor: active ? theme.accent : theme.elevated,
  });
  const chipText = (active: boolean) => ({ fontSize: 12, fontWeight: 500 as const, color: active ? theme.accentText : theme.text });
  const cardStyle = {
    padding: 9,
    borderRadius: theme.radius,
    borderWidth: theme.eink ? 2 : 1,
    borderColor: theme.eink ? theme.border : theme.hairline,
    backgroundColor: theme.elevated,
    gap: 6,
  };
  const primaryStyle = {
    paddingHorizontal: 11,
    paddingVertical: 5,
    borderRadius: Math.min(theme.radius, 7),
    backgroundColor: theme.accent,
    borderWidth: theme.eink ? 2 : 0,
    borderColor: theme.accent,
  };
  const ghostStyle = {
    paddingHorizontal: 8,
    paddingVertical: 4,
    borderRadius: Math.min(theme.radius, 7),
    borderWidth: theme.eink ? 2 : 1,
    borderColor: theme.eink ? theme.border : theme.hairline,
    backgroundColor: theme.elevated,
  };
  const iconBtnStyle = {
    paddingHorizontal: 7,
    paddingVertical: 3,
    borderRadius: 6,
    borderWidth: theme.eink ? 2 : 1,
    borderColor: theme.eink ? theme.border : theme.hairline,
    backgroundColor: theme.elevated,
  };

  const titleKey = () => (tab() === "bookmarks" ? "readerBookmarks" : tab() === "highlights" ? "notesTabHighlights" : "readerNotes");
  const tabCount = () => (tab() === "bookmarks" ? marks().length : tab() === "highlights" ? highlights(notes()).length : notes().length);

  return (
    <View
      style={{
        width: props.width ?? 320,
        flexShrink: 0,
        alignSelf: "stretch",
        flexDirection: "column",
        backgroundColor: theme.elevatedSubtle,
        borderRightWidth: theme.hairlineWidth,
        borderColor: theme.border,
      }}
    >
      {() => {
        const noteList = visibleNotes(notes(), hideAI());
        const aiCount = countAINotes(notes());
        const hlList = highlights(notes(), highlightColor());
        const markList = marks();
        const editing = editingNote();
        const tabKey = tab();

        return (
          <View style={{ flex: 1, flexDirection: "column" }}>
            {/* header */}
            <View style={{ flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 14, paddingTop: 12, paddingBottom: 8 }}>
              <Text style={{ flex: 1, fontSize: 13, fontWeight: 600, color: theme.text }}>{t(titleKey())}</Text>
              <Text style={{ fontSize: 11.5, color: theme.textMuted }}>{String(tabCount())}</Text>
            </View>

            {/* tabs */}
            <View style={{ flexDirection: "row", gap: 6, paddingHorizontal: 12, paddingBottom: 8 }}>
              {(["notes", "highlights", "bookmarks"] as NotesTab[]).map((id) => {
                const label = id === "notes" ? t("readerNotes") : id === "highlights" ? t("notesTabHighlights") : t("readerBookmarks");
                const active = tabKey === id;
                return (
                  <Button
                    accessibilityLabel={`${t("navNotes")} · ${label}`}
                    selected={active}
                    onPress={() => tab.set(id)}
                    style={chipStyle(active)}
                  >
                    <Text style={chipText(active)}>{label}</Text>
                  </Button>
                );
              })}
            </View>

            <View style={{ height: theme.hairlineWidth, backgroundColor: theme.hairline }} />

            <Scroll style={{ flex: 1 }}>
              <View style={{ gap: 8, padding: 10 }}>
                {tabKey === "notes" ? (
                  <View style={{ gap: 8 }}>
                    {/* composer card */}
                    <View style={{ ...cardStyle, padding: 10, gap: 8 }}>
                      <Input
                        placeholder={t("readerNotePlaceholder")}
                        accessibilityLabel={t("readerNoteLabel")}
                        value={draft()}
                        onChange={({ value }) => draft.set(value)}
                      />
                      <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
                        {NOTE_COLORS.map((col) => {
                          const selected = (editing !== "" ? noteColor() : noteColor() || "yellow") === col;
                          const colorName = t(noteColorNameKey(col));
                          return (
                            <Button
                              accessibilityLabel={t("readerNoteColorLabel", { name: colorName })}
                              selected={selected}
                              onPress={() => noteColor.set(col)}
                              style={{
                                width: 28,
                                height: 28,
                                alignItems: "center",
                                justifyContent: "center",
                                borderRadius: 999,
                                borderWidth: 2,
                                borderColor: selected ? theme.text : theme.elevatedSubtle,
                              }}
                            >
                              <View style={{ width: 14, height: 14, borderRadius: 999, backgroundColor: noteColorHex(col, theme.eink) }} />
                            </Button>
                          );
                        })}
                        <View style={{ flex: 1 }} />
                        {editing !== "" ? (
                          <Button accessibilityLabel={t("commonCancel")} onPress={resetComposer} style={ghostStyle}>
                            <Text style={{ fontSize: 12, color: theme.text }}>{t("commonCancel")}</Text>
                          </Button>
                        ) : (
                          <View />
                        )}
                        <Button accessibilityLabel={editing !== "" ? t("commonUpdate") : t("commonSave")} onPress={saveNote} style={primaryStyle}>
                          <Text style={{ fontSize: 12, fontWeight: 500, color: theme.accentText }}>{editing !== "" ? t("commonUpdate") : t("commonSave")}</Text>
                        </Button>
                      </View>
                    </View>

                    {/* AI note visibility toggle */}
                    {aiCount > 0 ? (
                      <Button
                        accessibilityLabel={hideAI() ? t("readerNoteShowAI", { count: aiCount }) : t("readerNoteHideAI")}
                        onPress={() => hideAI.set(!hideAI())}
                        style={{ paddingVertical: 5, paddingHorizontal: 8, borderRadius: 7, borderWidth: 1, borderColor: theme.eink ? theme.border : theme.hairline, backgroundColor: theme.elevated }}
                      >
                        <Text style={{ fontSize: 11.5, color: theme.textMuted }}>{hideAI() ? t("readerNoteShowAI", { count: aiCount }) : t("readerNoteHideAI")}</Text>
                      </Button>
                    ) : (
                      <View />
                    )}

                    {noteList.length === 0 ? (
                      <Text style={{ fontSize: 12.5, color: theme.textMuted, paddingHorizontal: 2, paddingVertical: 6 }}>
                        {notes().length > 0 && hideAI() ? t("readerNoteAIHidden") : t("readerNoNotes")}
                      </Text>
                    ) : (
                      <View style={{ gap: 8 }}>
                        {noteList.map((note) => {
                          const title = noteTitle(note, locale);
                          return (
                            <View style={{ ...cardStyle, flexDirection: "row", alignItems: "stretch", padding: 9 }}>
                              <View style={{ width: 3, borderRadius: theme.eink ? 0 : 2, backgroundColor: noteColorHex(note.color, theme.eink) }} />
                              <View style={{ flex: 1, gap: 4 }}>
                                {note.source === "ai" ? (
                                  <Text style={{ fontSize: 10, fontWeight: 600, color: theme.eink ? theme.text : theme.accent }}>{t("readerNoteAIBadge")}</Text>
                                ) : (
                                  <View />
                                )}
                                <Button
                                  accessibilityLabel={t("readerNoteJump", { label: title })}
                                  disabled={!props.onJump}
                                  onPress={() => jump(locatorTarget(note.locator, title))}
                                  style={{ paddingVertical: 1, alignItems: "flex-start" }}
                                >
                                  <Text style={{ fontSize: 12.5, lineHeight: 18, color: theme.text }}>{title}</Text>
                                </Button>
                                <View style={{ flexDirection: "row", alignItems: "center", gap: 4 }}>
                                  <Text style={{ flex: 1, fontSize: 11, color: theme.textMuted }}>{locatorLabel(note.locator, locale)}</Text>
                                  <Button accessibilityLabel={`${t("readerNoteEdit")} ${title}`} onPress={() => startEditNote(note)} style={iconBtnStyle}>
                                    <Text style={{ fontSize: 11.5, color: theme.text }}>✎</Text>
                                  </Button>
                                  <Button accessibilityLabel={`${t("readerNoteDelete")} ${title}`} onPress={() => removeNote(note)} style={iconBtnStyle}>
                                    <Text style={{ fontSize: 11.5, color: theme.danger }}>🗑</Text>
                                  </Button>
                                </View>
                              </View>
                            </View>
                          );
                        })}
                      </View>
                    )}
                  </View>
                ) : (
                  <View />
                )}

                {tabKey === "highlights" ? (
                  <View style={{ gap: 8 }}>
                    <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
                      <Button accessibilityLabel={t("notesColorFilterAll")} selected={highlightColor() === ""} onPress={() => highlightColor.set("")} style={chipStyle(highlightColor() === "")}>
                        <Text style={chipText(highlightColor() === "")}>{t("notesColorFilterAll")}</Text>
                      </Button>
                      {NOTE_COLORS.map((col) => {
                        const active = highlightColor() === col;
                        const name = t(noteColorNameKey(col));
                        return (
                          <Button accessibilityLabel={name} selected={active} onPress={() => highlightColor.set(col)} style={chipStyle(active)}>
                            <View style={{ flexDirection: "row", alignItems: "center", gap: 5 }}>
                              <View style={{ width: 10, height: 10, borderRadius: 999, backgroundColor: noteColorHex(col, theme.eink) }} />
                              <Text style={chipText(active)}>{name}</Text>
                            </View>
                          </Button>
                        );
                      })}
                    </View>
                    {hlList.length === 0 ? (
                      <Text style={{ fontSize: 12.5, color: theme.textMuted, paddingHorizontal: 2, paddingVertical: 6 }}>{t("readerNoNotes")}</Text>
                    ) : (
                      <View style={{ gap: 8 }}>
                        {hlList.map((note) => {
                          const label = locatorLabel(note.locator, locale);
                          const quote = note.text ?? "";
                          return (
                            <View style={{ ...cardStyle, flexDirection: "row", alignItems: "stretch", padding: 9 }}>
                              <View style={{ width: 3, borderRadius: theme.eink ? 0 : 2, backgroundColor: noteColorHex(note.color, theme.eink) }} />
                              <View style={{ flex: 1, gap: 4 }}>
                                <Text style={{ fontSize: 10, fontWeight: 600, color: theme.textMuted }}>{`${t(noteColorNameKey(note.color))} · ${label}`}</Text>
                                <Button
                                  accessibilityLabel={t("readerHighlightJump", { label: quote })}
                                  disabled={!props.onJump}
                                  onPress={() => jump(locatorTarget(note.locator, quote))}
                                  style={{ paddingVertical: 1, alignItems: "flex-start" }}
                                >
                                  <Text style={{ fontSize: 12.5, lineHeight: 18, color: theme.text }}>{quote}</Text>
                                </Button>
                                {note.note.trim() !== "" && note.note.trim() !== quote.trim() ? (
                                  <Text style={{ fontSize: 11.5, lineHeight: 17, color: theme.textMuted }}>{note.note}</Text>
                                ) : (
                                  <View />
                                )}
                              </View>
                            </View>
                          );
                        })}
                      </View>
                    )}
                  </View>
                ) : (
                  <View />
                )}

                {tabKey === "bookmarks" ? (
                  <View style={{ gap: 8 }}>
                    <Button accessibilityLabel={t("readerBookmarkThis", { unit: t("readerUnitChapterLong") })} onPress={addMark} style={{ ...primaryStyle, alignItems: "center", paddingVertical: 7 }}>
                      <Text style={{ fontSize: 12.5, fontWeight: 500, color: theme.accentText }}>{`+ ${t("readerBookmarkThis", { unit: t("readerUnitChapterLong") })}`}</Text>
                    </Button>
                    {markList.length === 0 ? (
                      <Text style={{ fontSize: 12.5, color: theme.textMuted, paddingHorizontal: 2, paddingVertical: 6 }}>{t("readerNoBookmarks")}</Text>
                    ) : (
                      <View style={{ gap: 8 }}>
                        {markList.map((mark) => {
                          const renaming = editingMark() === mark.id;
                          return (
                            <View style={{ ...cardStyle, padding: 9 }}>
                              <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
                                <Button
                                  accessibilityLabel={t("readerBookmarkJump", { label: mark.label })}
                                  disabled={!props.onJump}
                                  onPress={() => jump(locatorTarget(mark.locator, mark.label))}
                                  style={{ flex: 1, flexDirection: "row", alignItems: "center", gap: 6, paddingVertical: 1 }}
                                >
                                  <Text style={{ fontSize: 12, color: theme.eink ? theme.text : theme.accent }}>▸</Text>
                                  <Text style={{ flex: 1, fontSize: 12.5, fontWeight: 500, color: theme.text }}>{mark.label}</Text>
                                </Button>
                                <Button
                                  accessibilityLabel={t("readerRenameItem", { label: mark.label })}
                                  onPress={() => {
                                    editingMark.set(mark.id);
                                    markDraft.set(mark.label);
                                  }}
                                  style={iconBtnStyle}
                                >
                                  <Text style={{ fontSize: 11.5, color: theme.text }}>✎</Text>
                                </Button>
                                <Button accessibilityLabel={t("readerDeleteItem", { label: mark.label })} onPress={() => removeMark(mark)} style={iconBtnStyle}>
                                  <Text style={{ fontSize: 11.5, color: theme.danger }}>🗑</Text>
                                </Button>
                              </View>
                              {renaming ? (
                                <View style={{ gap: 6, paddingTop: 2 }}>
                                  <Input
                                    placeholder={t("readerBookmarkNamePlaceholder")}
                                    accessibilityLabel={t("readerBookmarkNamePlaceholder")}
                                    value={markDraft()}
                                    onChange={({ value }) => markDraft.set(value)}
                                  />
                                  <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: 6 }}>
                                    <Button
                                      accessibilityLabel={t("commonCancel")}
                                      onPress={() => {
                                        editingMark.set("");
                                        markDraft.set("");
                                      }}
                                      style={ghostStyle}
                                    >
                                      <Text style={{ fontSize: 12, color: theme.text }}>{t("commonCancel")}</Text>
                                    </Button>
                                    <Button
                                      accessibilityLabel={t("commonSave")}
                                      disabled={markDraft().trim() === ""}
                                      onPress={() => saveMarkName(mark)}
                                      style={primaryStyle}
                                    >
                                      <Text style={{ fontSize: 12, fontWeight: 500, color: theme.accentText }}>{t("commonSave")}</Text>
                                    </Button>
                                  </View>
                                </View>
                              ) : (
                                <View />
                              )}
                            </View>
                          );
                        })}
                      </View>
                    )}
                  </View>
                ) : (
                  <View />
                )}
              </View>
            </Scroll>

            {status() !== "" ? (
              <View style={{ paddingHorizontal: 12, paddingVertical: 8, borderTopWidth: theme.hairlineWidth, borderColor: theme.hairline }}>
                <Text style={{ fontSize: 11.5, color: theme.textMuted }}>{status()}</Text>
              </View>
            ) : (
              <View />
            )}
          </View>
        );
      }}
    </View>
  );
}
