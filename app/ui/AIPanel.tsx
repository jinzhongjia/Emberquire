// AI reading-assistant inspector (Go `ui/reader.go` AI panel): conversation
// chips, quick actions (summarize the current section, save the summary as an
// AI note), the chat transcript with tappable section citations, and the
// pinned composer. Renders over a `Stage6Backend`; the stage 5 AI binding is
// not wired into TSX yet, so the preview/tests use `mockStage6Backend()`.
import { Scroll, signal, Text, View } from "nsh";
import { Button, Input } from "nsh/base";
import {
  type Annotation,
  type Conversation,
  type JumpTarget,
  type Message,
  type Stage6Backend,
  type Stage6Locale,
  type ThemeTokens,
  citationLabel,
  citationTarget,
  readableError,
  stage6T,
  truncateLabel,
} from "./stage6";

export interface AIPanelProps {
  backend: Stage6Backend;
  bookId: string;
  locale: Stage6Locale;
  theme: ThemeTokens;
  /** Current section index; summarize / cite / save-as-note anchor here. */
  sectionIndex: number;
  /** Live section lookup (preferred over `sectionIndex` when the reader can move). */
  currentSection?: () => number;
  /** Conversation shown first; `""` starts on a blank new chat. */
  initialConversationId?: string;
  width?: number;
  onJump?: (target: JumpTarget) => void;
  onStatus?: (text: string) => void;
  /** Save as Note switches the reader to the Notes tab (Go `summarizeToNote`). */
  onSavedNote?: (note: Annotation) => void;
  onClose?: () => void;
}

export function AIPanel(props: AIPanelProps) {
  const { backend, bookId, locale, theme } = props;
  const t = (key: string, args: Record<string, string | number> = {}) => stage6T(locale, key, args);
  const unit = t("readerUnitChapterLong");

  const convos = signal<Conversation[]>(backend.conversations(bookId));
  const activeId = signal(props.initialConversationId ?? "");
  const messages = signal<Message[]>(activeId() !== "" ? backend.messages(activeId()) : []);
  const question = signal("");
  const busy = signal(false);
  const status = signal("");

  const say = (text: string) => {
    status.set(text);
    if (props.onStatus) props.onStatus(text);
  };

  const selectChat = (id: string) => {
    try {
      activeId.set(id);
      messages.set(backend.messages(id));
    } catch (e) {
      say(t("statusChatLoadFailed", { err: readableError(e) }));
    }
  };

  const newChat = () => {
    activeId.set("");
    messages.set([]);
    say(t("statusChatCreated"));
  };

  const sectionAt = () => (props.currentSection ? Math.max(0, Math.floor(props.currentSection())) : props.sectionIndex);

  const ask = (prompt: string, mode: "ask" | "summarize", clearDraft: boolean, chatTitle?: string) => {
    const q = prompt.trim();
    if (q === "" || busy()) return;
    busy.set(true);
    try {
      const res = backend.ask(bookId, activeId(), q, sectionAt(), mode, chatTitle);
      convos.set(backend.conversations(bookId));
      activeId.set(res.conversation.id);
      messages.set(res.messages);
      if (clearDraft) question.set("");
      say(t("statusAIAnswered"));
    } catch (e) {
      say(t("statusAIFailed", { err: readableError(e) }));
    }
    busy.set(false);
  };

  const summarize = () => ask(t("readerAISummaryPrompt", { unit }), "summarize", false, t("readerAISummaryTitle", { unit }));

  const saveAsNote = () => {
    if (busy()) return;
    busy.set(true);
    try {
      const note = backend.summarizeToNote(bookId, sectionAt());
      say(t("statusAISummarySaved"));
      if (props.onSavedNote) props.onSavedNote(note);
    } catch (e) {
      say(t("statusAISummaryFailed", { err: readableError(e) }));
    }
    busy.set(false);
  };

  const jumpToCitation = (citation: NonNullable<Message["citations"]>[number]) => {
    const target = citationTarget(citation, locale);
    if (props.onJump) props.onJump(target);
    say(t("aiCitationJumped", { label: target.label }));
  };

  const subtleBtn = {
    paddingHorizontal: 8,
    paddingVertical: 5,
    borderRadius: Math.min(theme.radius, 7),
    borderWidth: theme.eink ? 2 : 1,
    borderColor: theme.eink ? theme.border : theme.hairline,
    backgroundColor: theme.elevated,
  };
  const primaryBtn = {
    paddingHorizontal: 11,
    paddingVertical: 6,
    borderRadius: Math.min(theme.radius, 7),
    backgroundColor: theme.accent,
    borderWidth: theme.eink ? 2 : 0,
    borderColor: theme.accent,
  };

  return (
    <View
      style={{
        width: props.width ?? 340,
        flexShrink: 0,
        alignSelf: "stretch",
        flexDirection: "column",
        backgroundColor: theme.elevatedSubtle,
        borderLeftWidth: theme.hairlineWidth,
        borderColor: theme.border,
      }}
    >
      {() => {
        const chat = messages();
        const list = convos();
        const active = activeId();
        const isBusy = busy();

        return (
          <View style={{ flex: 1, flexDirection: "column" }}>
            {/* header */}
            <View style={{ flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 14, paddingVertical: 11 }}>
              <Text style={{ fontSize: 14, color: theme.eink ? theme.text : theme.accent }}>✦</Text>
              <Text style={{ flex: 1, fontSize: 13, fontWeight: 600, color: theme.text }}>{t("readerAITitle")}</Text>
              <Button accessibilityLabel={t("readerAINewChat")} disabled={isBusy} onPress={newChat} style={{ ...subtleBtn, paddingHorizontal: 8, paddingVertical: 3 }}>
                <Text style={{ fontSize: 13, fontWeight: 600, color: theme.text }}>＋</Text>
              </Button>
              {props.onClose ? (
                <Button accessibilityLabel={t("readerAIClose")} onPress={props.onClose} style={{ ...subtleBtn, paddingHorizontal: 8, paddingVertical: 3 }}>
                  <Text style={{ fontSize: 13, color: theme.text }}>×</Text>
                </Button>
              ) : (
                <View />
              )}
            </View>
            <View style={{ height: theme.hairlineWidth, backgroundColor: theme.hairline }} />

            {/* conversation chips */}
            {list.length > 1 ? (
              <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6, paddingHorizontal: 12, paddingTop: 8, paddingBottom: 2 }}>
                {list.map((conv) => {
                  const on = conv.id === active;
                  return (
                    <Button
                      accessibilityLabel={t("aiChatChip", { title: conv.title })}
                      selected={on}
                      disabled={isBusy}
                      onPress={() => selectChat(conv.id)}
                      style={{
                        paddingHorizontal: 9,
                        paddingVertical: 3,
                        borderRadius: 999,
                        borderWidth: theme.eink ? 2 : 0,
                        borderColor: theme.border,
                        backgroundColor: on ? (theme.eink ? theme.accent : theme.accentSoft) : theme.surface,
                      }}
                    >
                      <Text style={{ fontSize: 11.5, fontWeight: 500, color: on ? (theme.eink ? theme.accentText : theme.accent) : theme.textMuted }}>
                        {truncateLabel(conv.title, 10)}
                      </Text>
                    </Button>
                  );
                })}
              </View>
            ) : (
              <View />
            )}

            {/* quick actions */}
            <View style={{ flexDirection: "row", gap: 6, paddingHorizontal: 12, paddingTop: 10, paddingBottom: 6 }}>
              <Button accessibilityLabel={t("readerAISummarize", { unit })} disabled={isBusy} onPress={summarize} style={{ ...subtleBtn, flex: 1, alignItems: "center" }}>
                <Text style={{ fontSize: 12, fontWeight: 500, color: theme.text }}>{t("readerAISummarize", { unit })}</Text>
              </Button>
              <Button accessibilityLabel={t("readerAISaveAsNote")} disabled={isBusy} onPress={saveAsNote} style={{ ...subtleBtn, flex: 1, alignItems: "center" }}>
                <Text style={{ fontSize: 12, fontWeight: 500, color: theme.text }}>{t("readerAISaveAsNote")}</Text>
              </Button>
            </View>

            {/* transcript */}
            <Scroll style={{ flex: 1 }}>
              <View style={{ gap: 10, paddingHorizontal: 12, paddingTop: 8, paddingBottom: 12 }}>
                {chat.length === 0 && !isBusy ? (
                  <View style={{ alignItems: "center", gap: 6, paddingHorizontal: 8, paddingVertical: 20 }}>
                    <Text style={{ fontSize: 22, color: theme.textMuted }}>✦</Text>
                    <Text style={{ fontSize: 12.5, fontWeight: 500, color: theme.text }}>{t("readerAIEmptyTitle")}</Text>
                    <Text style={{ fontSize: 11.5, color: theme.textMuted, textAlign: "center" }}>{t("readerAIEmptySub")}</Text>
                  </View>
                ) : (
                  <View />
                )}
                {chat.map((msg) =>
                  msg.role === "user" ? (
                    <View style={{ flexDirection: "row", justifyContent: "flex-end" }}>
                      <View
                        style={{
                          maxWidth: 260,
                          paddingHorizontal: 12,
                          paddingVertical: 8,
                          borderRadius: 12,
                          borderBottomRightRadius: 3,
                          backgroundColor: theme.eink ? theme.elevated : theme.accentSoft,
                          borderWidth: theme.eink ? 2 : 0,
                          borderColor: theme.border,
                        }}
                      >
                        <Text style={{ fontSize: 12.5, lineHeight: 18, color: theme.text }}>{msg.content}</Text>
                      </View>
                    </View>
                  ) : (
                    <View style={{ gap: 6, paddingHorizontal: 12, paddingVertical: 10, borderRadius: 12, borderBottomLeftRadius: 3, backgroundColor: theme.elevated, borderWidth: theme.eink ? 2 : 1, borderColor: theme.eink ? theme.border : theme.hairline }}>
                      <Text style={{ fontSize: 12.5, lineHeight: 19, color: theme.text }}>{msg.content}</Text>
                      {(msg.citations ?? []).length > 0 ? (
                        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 5 }}>
                          {(msg.citations ?? []).map((cite) => {
                            const label = citationLabel(cite, locale);
                            return (
                              <Button
                                accessibilityLabel={t("aiCitationJump", { label })}
                                disabled={isBusy}
                                onPress={() => jumpToCitation(cite)}
                                style={{
                                  flexDirection: "row",
                                  alignItems: "center",
                                  gap: 3,
                                  paddingHorizontal: 7,
                                  paddingVertical: 2,
                                  borderRadius: 999,
                                  borderWidth: theme.eink ? 2 : 1,
                                  borderColor: theme.eink ? theme.border : theme.hairline,
                                  backgroundColor: theme.elevatedSubtle,
                                }}
                              >
                                <Text style={{ fontSize: 11, color: theme.eink ? theme.text : theme.accent }}>{`↗ ${truncateLabel(label, 14)}`}</Text>
                              </Button>
                            );
                          })}
                        </View>
                      ) : (
                        <View />
                      )}
                    </View>
                  ),
                )}
                {isBusy ? (
                  <Text style={{ fontSize: 12, color: theme.textMuted, paddingHorizontal: 4, paddingVertical: 2 }}>{t("readerAIThinking")}</Text>
                ) : (
                  <View />
                )}
              </View>
            </Scroll>

            {/* pinned composer */}
            <View style={{ height: theme.hairlineWidth, backgroundColor: theme.hairline }} />
            <View style={{ flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 12, paddingVertical: 10 }}>
              <Input
                style={{ flex: 1 }}
                placeholder={t("readerAIPlaceholder", { unit })}
                accessibilityLabel={t("readerAIAskLabel")}
                value={question()}
                onChange={({ value }) => question.set(value)}
              />
              <Button accessibilityLabel={t("readerAIAsk")} disabled={isBusy || question().trim() === ""} onPress={() => ask(question(), "ask", true)} style={primaryBtn}>
                <Text style={{ fontSize: 12.5, fontWeight: 500, color: theme.accentText }}>{t("readerAIAsk")}</Text>
              </Button>
            </View>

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
