// Stage 6 preview harness: wires the notes/highlights/bookmarks panel, the AI
// inspector and the account/settings page to one in-memory mock backend so
// `nsh test` and `nsh run` can exercise them before the stage 2/5 Rust
// bindings land. `stage6-app.tsx`, `stage6-ai-app.tsx` and
// `stage6-account-app.tsx` mount it on a given page for screenshots.
import { Scroll, signal, Text, View } from "nsh";
import { Button } from "nsh/base";
import { AccountPage } from "./AccountPage";
import { AIPanel } from "./AIPanel";
import { NotesPanel, type NotesTab } from "./NotesPanel";
import {
  FIXTURE_BOOK,
  type JumpTarget,
  type ReaderStyle,
  type Stage6Backend,
  type Stage6Locale,
  type Stage6Preferences,
  type ThemeTokens,
  formatFontSize,
  leadingValue,
  mockStage6Backend,
  readerColors,
  readerFontFamily,
  readerFontLabelKey,
  readerLeadingLabelKey,
  readerThemeLabelKey,
  resolveLocale,
  resolveTheme,
  stage6T,
} from "./stage6";

export type Stage6Page = "notes" | "ai" | "account";

export interface Stage6PreviewProps {
  initialPage?: Stage6Page;
  /** Conversation the AI page opens on; `""` starts a fresh chat. */
  initialConversationId?: string;
  /** Start with the E-Ink switch already on (for the E-Ink screenshot). */
  initialEink?: boolean;
}

/** The reading surface mock the panels are attached to; shows where jumps land. */
function BookPane(props: { locale: Stage6Locale; theme: ThemeTokens; reader: ReaderStyle; sectionIndex: number; jump: JumpTarget | null }) {
  const t = (key: string, args: Record<string, string | number> = {}) => stage6T(props.locale, key, args);
  const colors = readerColors(props.reader, props.theme);
  const section = FIXTURE_BOOK.sections.find((s) => s.index === props.sectionIndex) ?? FIXTURE_BOOK.sections[0];
  const lineHeight = Math.round(props.reader.fontSize * leadingValue(props.reader.leading) * 1.05);
  return (
    <View style={{ flex: 1, backgroundColor: colors.background }}>
      {/* reader chrome */}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 8,
          height: 44,
          paddingHorizontal: 20,
          backgroundColor: props.theme.elevatedSubtle,
          borderBottomWidth: props.theme.hairlineWidth,
          borderColor: props.theme.hairline,
        }}
      >
        <Text style={{ fontSize: 12.5, fontWeight: 600, color: props.theme.text }}>{FIXTURE_BOOK.title}</Text>
        <Text style={{ fontSize: 11.5, color: props.theme.textMuted }}>{FIXTURE_BOOK.author}</Text>
        <View style={{ flex: 1 }} />
        <Text style={{ fontSize: 11.5, color: props.theme.textMuted }}>{`${section.title} · ${t(readerThemeLabelKey(props.reader.theme))} · ${t(readerFontLabelKey(props.reader.font))} · ${formatFontSize(props.reader.fontSize)} · ${t(readerLeadingLabelKey(props.reader.leading))}`}</Text>
      </View>
      {/* jump banner */}
      {props.jump ? (
        <View
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 8,
            paddingHorizontal: 20,
            paddingVertical: 8,
            backgroundColor: props.theme.eink ? props.theme.elevated : props.theme.accentSoft,
            borderBottomWidth: props.theme.hairlineWidth,
            borderColor: props.theme.border,
          }}
        >
          <Text style={{ fontSize: 12, fontWeight: 500, color: props.theme.eink ? props.theme.text : props.theme.accent }}>{`↗ ${t("readerJumped", { label: props.jump.label })}`}</Text>
          <Text style={{ fontSize: 11, color: props.theme.textMuted }}>{props.jump.cfi}</Text>
        </View>
      ) : (
        <View />
      )}
      <Scroll style={{ flex: 1 }}>
        <View style={{ alignItems: "center", paddingHorizontal: 32, paddingVertical: 28 }}>
          <View style={{ width: "100%", maxWidth: 620, gap: 16 }}>
            <Text style={{ fontFamily: readerFontFamily(props.reader.font), fontSize: props.reader.fontSize + 8, fontWeight: 600, color: colors.text }}>{section.title}</Text>
            {section.paragraphs.map((p, i) => (
              <Text
                style={{
                  fontFamily: readerFontFamily(props.reader.font),
                  fontSize: props.reader.fontSize,
                  lineHeight,
                  color: i === 0 && props.jump ? colors.text : colors.text,
                  textDecorationLine: i === 0 && props.jump ? "underline" : "none",
                }}
              >
                {p}
              </Text>
            ))}
            <Text style={{ fontSize: 11.5, color: colors.muted }}>{`${t("readerPosition", { current: section.index + 1, total: FIXTURE_BOOK.sections.length, unit: t("readerUnitSection") })}${props.reader.theme === "eink" || props.theme.eink ? ` · ${t("eInkMode")}` : ""}`}</Text>
          </View>
        </View>
      </Scroll>
    </View>
  );
}

function Ic(props: { label: string; active: boolean; theme: ThemeTokens; onPress: () => void }) {
  const { theme } = props;
  return (
    <Button
      accessibilityLabel={props.label}
      selected={props.active}
      onPress={props.onPress}
      style={{
        paddingHorizontal: 12,
        paddingVertical: 5,
        borderRadius: 999,
        borderWidth: theme.eink ? 2 : 1,
        borderColor: props.active ? theme.accent : theme.border,
        backgroundColor: props.active ? theme.accent : theme.elevated,
      }}
    >
      <Text style={{ fontSize: 12.5, fontWeight: 500, color: props.active ? theme.accentText : theme.text }}>{props.label}</Text>
    </Button>
  );
}

export function Stage6Preview(props: Stage6PreviewProps) {
  const backend: Stage6Backend = mockStage6Backend();
  if (props.initialEink) {
    const start = backend.preferences();
    start.appearance.eink = true;
    backend.savePreferences(start);
  }
  const page = signal<Stage6Page>(props.initialPage ?? "notes");
  const prefs = signal<Stage6Preferences>(backend.preferences());
  const section = signal(1);
  const jump = signal<JumpTarget | null>(null);
  const flash = signal("");

  const locale = () => resolveLocale(prefs().appearance.language, "zh-Hans");
  const theme = () => resolveTheme(prefs().appearance, false);
  const onJump = (target: JumpTarget) => {
    section.set(target.spineIndex);
    jump.set(target);
  };

  return (
    <View style={{ flex: 1, backgroundColor: theme().background }}>
      {() => {
        const t = (key: string, args: Record<string, string | number> = {}) => stage6T(locale(), key, args);
        const th = theme();
        const loc = locale();
        const cur = prefs();
        const p = page();
        const tabDefs: { id: Stage6Page; label: string; open: string }[] = [
          { id: "notes", label: t("navNotes"), open: t("navNotes") },
          { id: "ai", label: t("navAI"), open: t("navAI") },
          { id: "account", label: t("navAccount"), open: t("navAccount") },
        ];
        return (
          <View style={{ flex: 1, backgroundColor: th.background }}>
            {/* preview navigation */}
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: 8,
                height: 44,
                paddingHorizontal: 16,
                backgroundColor: th.elevatedSubtle,
                borderBottomWidth: th.hairlineWidth,
                borderColor: th.hairline,
              }}
            >
              <Text style={{ fontSize: 12.5, fontWeight: 600, color: th.text }}>{`Emberquire · ${t("stage6Preview")}`}</Text>
              <Text style={{ fontSize: 11, color: th.textMuted }}>{t("accountSandboxNote")}</Text>
              <View style={{ flex: 1 }} />
              {tabDefs.map((tab) => (
                <Ic label={tab.open} active={p === tab.id} theme={th} onPress={() => page.set(tab.id)} />
              ))}
            </View>

            {p === "account" ? (
              <AccountPage
                backend={backend}
                onPreferencesChange={(next) => prefs.set(next)}
                onStatus={(text) => flash.set(text)}
              />
            ) : (
              <View style={{ flex: 1, flexDirection: "row" }}>
                {p === "notes" ? (
                  <NotesPanel
                    backend={backend}
                    bookId={FIXTURE_BOOK.id}
                    bookTitle={FIXTURE_BOOK.title}
                    sections={FIXTURE_BOOK.sections}
                    locale={loc}
                    theme={th}
                    sectionIndex={section()}
                    initialTab={"notes" as NotesTab}
                    width={330}
                    onJump={onJump}
                  />
                ) : (
                  <View />
                )}
                <BookPane locale={loc} theme={th} reader={cur.reader} sectionIndex={section()} jump={jump()} />
                {p === "ai" ? (
                  <AIPanel
                    backend={backend}
                    bookId={FIXTURE_BOOK.id}
                    locale={loc}
                    theme={th}
                    sectionIndex={section()}
                    initialConversationId={props.initialConversationId ?? "conv-1"}
                    width={360}
                    onJump={onJump}
                    onStatus={(text) => flash.set(text)}
                    onSavedNote={() => {
                      // Go `summarizeToNote` switches the reader to the Notes tab.
                      page.set("notes");
                    }}
                  />
                ) : (
                  <View />
                )}
              </View>
            )}

            {/* status line for the reader pages */}
            {p !== "account" && flash() !== "" ? (
              <View
                style={{
                  flexDirection: "row",
                  alignItems: "center",
                  paddingHorizontal: 16,
                  height: 28,
                  backgroundColor: th.elevatedSubtle,
                  borderTopWidth: th.hairlineWidth,
                  borderColor: th.hairline,
                }}
              >
                <Text style={{ fontSize: 11.5, color: th.textMuted }}>{flash()}</Text>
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
