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
  /** Tab the notes panel opens on (for the highlights / bookmarks screenshots). */
  initialTab?: NotesTab;
}

/** The reading surface mock the panels are attached to; shows where jumps land. */
function BookPane(props: { locale: Stage6Locale; theme: ThemeTokens; reader: ReaderStyle; sectionIndex: number; jump: JumpTarget | null }) {
  return (
    <View style={{ flex: 1, backgroundColor: "#ffffff" }}>
      {() => {
        const t = (key: string, args: Record<string, string | number> = {}) => stage6T(props.locale, key, args);
        const theme = props.theme;
        const reader = props.reader;
        const colors = readerColors(reader, theme);
        const section = FIXTURE_BOOK.sections.find((s) => s.index === props.sectionIndex) ?? FIXTURE_BOOK.sections[0];
        const lineHeight = Math.round(reader.fontSize * leadingValue(reader.leading) * 1.05);
        const at = props.jump;
        return (
          <View style={{ flex: 1, backgroundColor: colors.background }}>
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: 8,
                height: 44,
                paddingHorizontal: 20,
                backgroundColor: theme.elevatedSubtle,
                borderBottomWidth: theme.hairlineWidth,
                borderColor: theme.hairline,
              }}
            >
              <Text style={{ fontSize: 12.5, fontWeight: 600, color: theme.text }}>{FIXTURE_BOOK.title}</Text>
              <Text style={{ fontSize: 11.5, color: theme.textMuted }}>{FIXTURE_BOOK.author}</Text>
              <View style={{ flex: 1 }} />
              <Text style={{ fontSize: 11.5, color: theme.textMuted }}>{`${section.title} · ${t(readerThemeLabelKey(reader.theme))} · ${t(readerFontLabelKey(reader.font))} · ${formatFontSize(reader.fontSize)} · ${t(readerLeadingLabelKey(reader.leading))}`}</Text>
            </View>
            {at ? (
              <View
                style={{
                  flexDirection: "row",
                  alignItems: "center",
                  gap: 8,
                  paddingHorizontal: 20,
                  paddingVertical: 8,
                  backgroundColor: theme.eink ? theme.elevated : theme.accentSoft,
                  borderBottomWidth: theme.hairlineWidth,
                  borderColor: theme.border,
                }}
              >
                <Text style={{ fontSize: 12, fontWeight: 500, color: theme.eink ? theme.text : theme.accent }}>{`↗ ${t("readerJumped", { label: at.label })}`}</Text>
                <Text style={{ fontSize: 11, color: theme.textMuted }}>{at.cfi}</Text>
              </View>
            ) : (
              <View />
            )}
            <Scroll style={{ flex: 1 }}>
              <View style={{ alignItems: "center", paddingHorizontal: 32, paddingVertical: 28 }}>
                <View style={{ width: "100%", maxWidth: 620, gap: 16 }}>
                  <Text style={{ fontFamily: readerFontFamily(reader.font), fontSize: reader.fontSize + 8, fontWeight: 600, color: colors.text }}>{section.title}</Text>
                  {section.paragraphs.map((p, i) => (
                    <Text
                      style={{
                        fontFamily: readerFontFamily(reader.font),
                        fontSize: reader.fontSize,
                        lineHeight,
                        color: colors.text,
                        textDecorationLine: i === 0 && at ? "underline" : "none",
                      }}
                    >
                      {p}
                    </Text>
                  ))}
                  <Text style={{ fontSize: 11.5, color: colors.muted }}>{`${t("readerPosition", { current: section.index + 1, total: FIXTURE_BOOK.sections.length, unit: t("readerUnitSection") })}${reader.theme === "eink" || theme.eink ? ` · ${t("eInkMode")}` : ""}`}</Text>
                </View>
              </View>
            </Scroll>
          </View>
        );
      }}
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
  const section = signal(1);
  const jump = signal<JumpTarget | null>(null);
  const flash = signal("");
  // Bumped when the account page saves preferences so the preview bar follows
  // the theme; the page body does not read it, so the account page is never remounted.
  const tick = signal(0);

  const onJump = (target: JumpTarget) => {
    section.set(target.spineIndex);
    jump.set(target);
  };
  const onPrefsChanged = () => tick.set(tick() + 1);
  const onStatus = (text: string) => flash.set(text);

  return (
    <View style={{ flex: 1, backgroundColor: "#ffffff" }}>
      {() => {
        tick();
        const prefs = backend.preferences();
        const loc = resolveLocale(prefs.appearance.language, "zh-Hans");
        const th = resolveTheme(prefs.appearance, false);
        const t = (key: string, args: Record<string, string | number> = {}) => stage6T(loc, key, args);
        const p = page();
        const tabDefs: { id: Stage6Page; label: string }[] = [
          { id: "notes", label: t("navNotes") },
          { id: "ai", label: t("navAI") },
          { id: "account", label: t("navAccount") },
        ];
        return (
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
              <Ic label={tab.label} active={p === tab.id} theme={th} onPress={() => page.set(tab.id)} />
            ))}
          </View>
        );
      }}
      {() => {
        const p = page();
        const prefs = backend.preferences();
        const loc = resolveLocale(prefs.appearance.language, "zh-Hans");
        const th = resolveTheme(prefs.appearance, false);
        const reader = prefs.reader;
        if (p === "account") {
          return <AccountPage backend={backend} onPreferencesChange={onPrefsChanged} onStatus={onStatus} />;
        }
        return (
          <View style={{ flex: 1, flexDirection: "row" }}>
            {p === "notes" ? (
              <NotesPanel
                backend={backend}
                bookId={FIXTURE_BOOK.id}
                bookTitle={FIXTURE_BOOK.title}
                sections={FIXTURE_BOOK.sections}
                locale={loc}
                theme={th}
                sectionIndex={0}
                currentSection={() => section()}
                initialTab={props.initialTab ?? "notes"}
                width={330}
                onJump={onJump}
                onStatus={onStatus}
              />
            ) : (
              <View />
            )}
            {() => <BookPane locale={loc} theme={th} reader={reader} sectionIndex={section()} jump={jump()} />}
            {p === "ai" ? (
              <AIPanel
                backend={backend}
                bookId={FIXTURE_BOOK.id}
                locale={loc}
                theme={th}
                sectionIndex={0}
                currentSection={() => section()}
                initialConversationId={props.initialConversationId ?? "conv-1"}
                width={360}
                onJump={onJump}
                onStatus={onStatus}
                onSavedNote={() => page.set("notes")}
              />
            ) : (
              <View />
            )}
          </View>
        );
      }}
      {() => {
        const p = page();
        if (p === "account" || flash() === "") return <View />;
        const th = resolveTheme(backend.preferences().appearance, false);
        return (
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
        );
      }}
    </View>
  );
}
