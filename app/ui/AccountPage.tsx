// Account, sync, E2EE, devices, AI configuration, reading appearance, theme,
// fonts and language settings (Go `ui/account.go`, `ui/theme.go`,
// `ui/fonts.go`, `ui/locale.go`). The E-Ink switch lives in the theme: when on,
// the page (and the preview chrome) switches to high-contrast black-and-white
// tokens, drops shadows/rounded corners and disables motion.
import { Scroll, signal, Text, View } from "nsh";
import { Button, Input, Switch } from "nsh/base";
import {
  ACCENT_SWATCHES,
  type AccentId,
  type AIConfig,
  type AppTheme,
  type AppearancePrefs,
  type Device,
  type LanguagePref,
  type ReaderFont,
  type ReaderLeading,
  type ReaderStyle,
  type ReaderTheme,
  type Stage6Backend,
  type Stage6Preferences,
  type SyncStatus,
  type ThemeTokens,
  clampFontSize,
  appearanceModeLabelKey,
  accentLabelKey,
  deviceLastSeen,
  formatFontSize,
  languageName,
  languageOptions,
  maskKey,
  motionEnabled,
  readableError,
  readerFontFamily,
  readerFontLabelKey,
  readerLeadingLabelKey,
  readerThemeLabelKey,
  resolveLocale,
  resolveTheme,
  stage6T,
} from "./stage6";

export interface AccountPageProps {
  backend: Stage6Backend;
  /** System appearance, used when the appearance mode is "System Default". */
  systemDark?: boolean;
  /** Called after every preference write so the surrounding chrome can follow the theme. */
  onPreferencesChange?: (prefs: Stage6Preferences) => void;
  onStatus?: (text: string) => void;
}

export function AccountPage(props: AccountPageProps) {
  const { backend } = props;

  const prefs = signal<Stage6Preferences>(backend.preferences());
  const sync = signal<SyncStatus>(backend.syncStatus());
  const devices = signal<Device[]>(backend.devices());

  const server = signal(sync().server);
  const email = signal("");
  const code = signal("");
  const codeSent = signal(false);
  const passphrase = signal("");
  const status = signal("");

  const cfg = backend.aiConfig();
  const aiBase = signal(cfg.baseURL);
  const aiModel = signal(cfg.model);
  const aiSummary = signal(cfg.summaryModel);
  const aiEmbed = signal(cfg.embedModel);
  const aiKey = signal("");
  const aiSavedKey = signal(maskKey(cfg.apiKey));

  const say = (text: string) => {
    status.set(text);
    if (props.onStatus) props.onStatus(text);
  };

  const updatePrefs = (next: Stage6Preferences) => {
    prefs.set(next);
    backend.savePreferences(next);
    if (props.onPreferencesChange) props.onPreferencesChange(next);
  };
  const patchAppearance = (patch: Partial<AppearancePrefs>) => {
    const cur = prefs();
    updatePrefs({ appearance: { ...cur.appearance, ...patch }, reader: cur.reader });
  };
  const patchReader = (patch: Partial<ReaderStyle>) => {
    const cur = prefs();
    updatePrefs({ appearance: cur.appearance, reader: { ...cur.reader, ...patch } });
  };

  const setTheme = (mode: AppTheme) => patchAppearance({ theme: mode });
  const setAccent = (accent: AccentId) => patchAppearance({ accent });
  const setLanguage = (language: LanguagePref) => patchAppearance({ language });
  const setEink = (on: boolean) => {
    patchAppearance({ eink: on });
    say(on ? stage6T(resolveLocale(prefs().appearance.language, "zh-Hans"), "eInkOn") : stage6T(resolveLocale(prefs().appearance.language, "zh-Hans"), "eInkOff"));
  };

  const stepFont = (delta: number) => patchReader({ fontSize: clampFontSize(prefs().reader.fontSize + delta) });

  const sendCode = () => {
    const addr = email().trim();
    if (addr === "") return;
    try {
      const res = backend.sendCode(server(), addr);
      codeSent.set(true);
      code.set("");
      const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
      let text = stage6T(loc, "statusCodeSent");
      if (res.devCode !== "") text = `${text} ${stage6T(loc, "statusDevCode", { code: res.devCode })}`;
      say(text);
    } catch (e) {
      say(stage6T(resolveLocale(prefs().appearance.language, "zh-Hans"), "statusCodeSendFailed", { err: readableError(e) }));
    }
  };

  const signIn = () => {
    const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
    if (code().trim().length !== 6) return;
    try {
      const next = backend.verifyCode(server(), email(), code());
      sync.set(next);
      devices.set(backend.devices());
      passphrase.set("");
      code.set("");
      say(stage6T(loc, "statusSignedInPreparing"));
    } catch (e) {
      say(stage6T(loc, "statusSignInFailed", { err: readableError(e) }));
    }
  };

  const signOut = () => {
    const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
    try {
      const next = backend.logout();
      sync.set(next);
      devices.set([]);
      passphrase.set("");
      codeSent.set(false);
      code.set("");
      email.set("");
      say(stage6T(loc, "statusSignedOut"));
    } catch (e) {
      say(readableError(e));
    }
  };

  const syncNow = () => {
    const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
    try {
      const res = backend.syncNow();
      sync.set(res.status);
      say(stage6T(loc, res.locked ? "statusE2EELockedSyncNow" : "statusSyncDone"));
    } catch (e) {
      say(stage6T(loc, "statusSyncFailed", { err: readableError(e) }));
    }
  };

  const submitPassphrase = () => {
    const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
    if (passphrase() === "") return;
    try {
      const res = backend.e2ee(passphrase());
      sync.set(res.status);
      passphrase.set("");
      say(stage6T(loc, res.activated ? "statusE2EEActivated" : "statusE2EEUnlocked"));
    } catch (e) {
      const msg = readableError(e);
      say(msg === "wrong-passphrase" ? stage6T(loc, "statusWrongPassphrase") : stage6T(loc, "statusE2EESetupFailed", { err: msg }));
    }
  };

  const refreshDevices = () => {
    const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
    try {
      devices.set(backend.devices());
    } catch (e) {
      say(stage6T(loc, "statusDevicesLoadFailed", { err: readableError(e) }));
    }
  };

  const revoke = (device: Device) => {
    const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
    try {
      backend.revokeDevice(device.id);
      devices.set(backend.devices());
      say(stage6T(loc, "statusDeviceRevoked"));
    } catch (e) {
      say(stage6T(loc, "statusRevokeFailed", { err: readableError(e) }));
    }
  };

  const toggleUpload = (on: boolean) => {
    const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
    try {
      sync.set(backend.setUploadBooks(on));
      say(stage6T(loc, on ? "statusUploadEnabled" : "statusUploadDisabled"));
    } catch (e) {
      say(stage6T(loc, "statusUploadSettingFailed", { err: readableError(e) }));
    }
  };

  const saveAI = () => {
    const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
    try {
      const next: AIConfig = {
        baseURL: aiBase(),
        model: aiModel(),
        summaryModel: aiSummary(),
        embedModel: aiEmbed(),
        apiKey: aiKey(),
      };
      backend.saveAIConfig(next);
      const saved = backend.aiConfig();
      aiBase.set(saved.baseURL);
      aiModel.set(saved.model);
      aiSummary.set(saved.summaryModel);
      aiEmbed.set(saved.embedModel);
      aiKey.set("");
      aiSavedKey.set(maskKey(saved.apiKey));
      say(stage6T(loc, "statusAISettingsSaved"));
    } catch (e) {
      say(stage6T(loc, "statusAIFailed", { err: readableError(e) }));
    }
  };

  return (
    <View style={{ flex: 1, backgroundColor: "#ffffff" }}>
      {() => {
        const loc = resolveLocale(prefs().appearance.language, "zh-Hans");
        const t = (key: string, args: Record<string, string | number> = {}) => stage6T(loc, key, args);
        const th: ThemeTokens = resolveTheme(prefs().appearance, props.systemDark ?? false);
        const ap = prefs().appearance;
        const rd = prefs().reader;
        const st = sync();
        const eink = th.eink;
        const motionOn = motionEnabled(prefs());

        const sectionLabel = (label: string) => (
          <Text style={{ fontSize: 12, fontWeight: 600, color: th.textMuted, paddingLeft: 4, paddingBottom: 2 }}>{label}</Text>
        );
        const groupStyle = {
          backgroundColor: th.elevated,
          borderRadius: th.radius,
          borderWidth: eink ? 2 : 1,
          borderColor: eink ? th.border : th.hairline,
          boxShadow: th.shadow ?? undefined,
        };
        const rowStyle = { flexDirection: "row" as const, alignItems: "center" as const, gap: 12, paddingHorizontal: 16, paddingVertical: 11 };
        const colStyle = { flex: 1, gap: 2 };
        const titleStyle = { fontSize: 13, fontWeight: 500 as const, color: th.text };
        const subStyle = { fontSize: 11.5, color: th.textMuted };
        const divider = () => <View style={{ height: th.hairlineWidth, backgroundColor: th.hairline }} />;
        const footnote = (text: string) => <Text style={{ fontSize: 11.5, lineHeight: 17, color: th.textTertiary, paddingLeft: 4, paddingRight: 4 }}>{text}</Text>;
        const labelText = { width: 104, fontSize: 13, fontWeight: 500 as const, color: th.text };
        const formRow = (label: string, control: any) => (
          <View style={rowStyle}>
            <Text style={labelText}>{label}</Text>
            <View style={{ flex: 1, flexDirection: "row", alignItems: "center", gap: 8 }}>{control}</View>
          </View>
        );
        const chip = (active: boolean, label: string, a11y: string, onPress: () => void) => (
          <Button
            accessibilityLabel={a11y}
            selected={active}
            onPress={onPress}
            style={{
              paddingHorizontal: 10,
              paddingVertical: 4,
              borderRadius: 999,
              borderWidth: eink ? 2 : 1,
              borderColor: active ? th.accent : th.border,
              backgroundColor: active ? th.accent : th.elevated,
            }}
          >
            <Text style={{ fontSize: 12, fontWeight: 500, color: active ? th.accentText : th.text }}>{label}</Text>
          </Button>
        );
        const toggle = (value: boolean, label: string, onChange: (v: boolean) => void, disabled = false) => (
          <Switch
            accessibilityLabel={label}
            checked={value}
            disabled={disabled}
            onChange={({ checked }) => onChange(checked)}
            trackStyle={{
              width: 38,
              height: 22,
              borderRadius: eink ? 3 : 11,
              backgroundColor: value ? th.accent : eink ? th.elevated : th.border,
              borderWidth: eink ? 2 : 0,
              borderColor: th.border,
              justifyContent: value ? "flex-end" : "flex-start",
              paddingHorizontal: 2,
            }}
            thumbStyle={{ width: 16, height: 16, borderRadius: eink ? 1 : 999, backgroundColor: value ? th.accentText : eink ? th.accent : th.elevated }}
          />
        );
        const primaryBtn = {
          paddingHorizontal: 12,
          paddingVertical: 5,
          borderRadius: Math.min(th.radius, 7),
          backgroundColor: th.accent,
          borderWidth: eink ? 2 : 0,
          borderColor: th.accent,
        };
        const ghostBtn = {
          paddingHorizontal: 11,
          paddingVertical: 5,
          borderRadius: Math.min(th.radius, 7),
          borderWidth: eink ? 2 : 1,
          borderColor: eink ? th.border : th.hairline,
          backgroundColor: th.elevated,
        };
        const dividerBox = <View style={{ height: th.hairlineWidth, backgroundColor: th.hairline }} />;

        const appearanceModes: AppTheme[] = ["", "light", "dark"];
        const readerThemes: ReaderTheme[] = ["", "light", "dark", "sepia", "eink"];
        const fonts: ReaderFont[] = ["serif", "sans", "kai", "mono"];
        const leadings: ReaderLeading[] = ["tight", "normal", "relaxed"];

        return (
          <View style={{ flex: 1, backgroundColor: th.background }}>
            {/* page header */}
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: 10,
                height: 52,
                paddingHorizontal: 20,
                backgroundColor: th.elevatedSubtle,
                borderBottomWidth: th.hairlineWidth,
                borderColor: th.hairline,
              }}
            >
              <Text style={{ fontSize: 15, fontWeight: 600, color: th.text }}>{t("settingsTitle")}</Text>
              <View style={{ flex: 1 }} />
              {st.signedIn ? (
                <View style={{ flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 10, paddingVertical: 3, borderRadius: 999, backgroundColor: eink ? th.elevated : th.success === th.accent ? th.accentSoft : "#30d15824", borderWidth: eink ? 2 : 0, borderColor: th.border }}>
                  <View style={{ width: 6, height: 6, borderRadius: 999, backgroundColor: eink ? th.text : th.success }} />
                  <Text style={{ fontSize: 11.5, fontWeight: 500, color: th.successText }}>{t("settingsSignedIn")}</Text>
                </View>
              ) : (
                <View />
              )}
            </View>

            <Scroll style={{ flex: 1 }}>
              <View style={{ alignItems: "center", paddingHorizontal: 24, paddingTop: 20, paddingBottom: 36 }}>
                <View style={{ width: "100%", maxWidth: 720, gap: 18 }}>
                  {/* ------------------------------------------------ Appearance & language */}
                  <View style={{ gap: 6 }}>
                    {sectionLabel(t("settingsSectionAppearance"))}
                    <View style={groupStyle}>
                      {/* appearance mode */}
                      <View style={rowStyle}>
                        <Text style={{ flex: 1, fontSize: 13, fontWeight: 500, color: th.text }}>{t("settingsAppearance")}</Text>
                        <View style={{ flexDirection: "row", gap: 4, padding: 3, borderRadius: 9, backgroundColor: th.surface, borderWidth: eink ? 2 : 0, borderColor: th.border }}>
                          {appearanceModes.map((mode) => {
                            const active = ap.theme === mode;
                            const label = t(appearanceModeLabelKey(mode));
                            return (
                              <Button
                                accessibilityLabel={`${t("settingsAppearance")} ${label}`}
                                selected={active}
                                onPress={() => setTheme(mode)}
                                style={{
                                  paddingHorizontal: 11,
                                  paddingVertical: 4,
                                  borderRadius: 6,
                                  backgroundColor: active ? th.elevated : th.surface,
                                }}
                              >
                                <Text style={{ fontSize: 12, fontWeight: 500, color: active ? th.text : th.textMuted }}>{label}</Text>
                              </Button>
                            );
                          })}
                        </View>
                      </View>
                      {divider()}
                      {/* accent swatches */}
                      <View style={rowStyle}>
                        <Text style={{ flex: 1, fontSize: 13, fontWeight: 500, color: th.text }}>{t("settingsAccentColor")}</Text>
                        <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
                          {(["", ...ACCENT_SWATCHES.map((s) => s.id)] as AccentId[]).map((id) => {
                            const active = ap.accent === id;
                            const name = t(accentLabelKey(id));
                            const swatch = ACCENT_SWATCHES.find((s) => s.id === id);
                            const fill = eink ? "#000000" : id === "" ? th.accent : swatch ? (th.dark ? swatch.dark : swatch.light) : th.accent;
                            return (
                              <Button
                                accessibilityLabel={name}
                                selected={active}
                                onPress={() => setAccent(id)}
                                style={{
                                  width: 26,
                                  height: 26,
                                  alignItems: "center",
                                  justifyContent: "center",
                                  borderRadius: 999,
                                  borderWidth: 2,
                                  borderColor: active ? th.text : th.elevated,
                                }}
                              >
                                <View style={{ width: 16, height: 16, alignItems: "center", justifyContent: "center", borderRadius: eink ? 1 : 999, backgroundColor: fill, borderWidth: id === "" && !eink ? 1 : 0, borderColor: th.border }}>
                                  {active ? <View style={{ width: 5, height: 5, borderRadius: 999, backgroundColor: "#ffffff" }} /> : <View />}
                                </View>
                              </Button>
                            );
                          })}
                        </View>
                      </View>
                      {divider()}
                      {/* language */}
                      <View style={rowStyle}>
                        <Text style={{ flex: 1, fontSize: 13, fontWeight: 500, color: th.text }}>{t("settingsLanguage")}</Text>
                        <View style={{ flexDirection: "row", gap: 6 }}>
                          {languageOptions().map((tag) => {
                            const name = languageName(tag, loc);
                            return chip(ap.language === tag, name, `${t("settingsLanguage")} ${name}`, () => setLanguage(tag));
                          })}
                        </View>
                      </View>
                      {divider()}
                      {/* E-Ink mode switch */}
                      <View style={rowStyle}>
                        <View style={colStyle}>
                          <Text style={titleStyle}>{t("eInkMode")}</Text>
                          <Text style={subStyle}>{t("eInkModeSub")}</Text>
                        </View>
                        {eink ? (
                          <View style={{ paddingHorizontal: 8, paddingVertical: 2, borderRadius: 4, backgroundColor: th.accent }}>
                            <Text style={{ fontSize: 10.5, fontWeight: 600, color: th.accentText }}>{t("eInkMode")}</Text>
                          </View>
                        ) : (
                          <View />
                        )}
                        {toggle(ap.eink, t("eInkMode"), setEink)}
                      </View>
                    </View>
                    {footnote(t("settingsAppearanceFootnote"))}
                  </View>

                  {/* ------------------------------------------------ Reading (theme / fonts) */}
                  <View style={{ gap: 6 }}>
                    {sectionLabel(t("readerSettings"))}
                    <View style={groupStyle}>
                      {/* reader theme */}
                      <View style={rowStyle}>
                        <Text style={{ width: 104, fontSize: 13, fontWeight: 500, color: th.text }}>{t("readerAppearance")}</Text>
                        <View style={{ flex: 1, flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
                          {readerThemes.map((rt) => {
                            const label = t(readerThemeLabelKey(rt));
                            return chip(rd.theme === rt, label, t("readerThemeLabel", { name: label }), () => patchReader({ theme: rt }));
                          })}
                        </View>
                      </View>
                      {divider()}
                      {/* reader font */}
                      <View style={rowStyle}>
                        <Text style={{ width: 104, fontSize: 13, fontWeight: 500, color: th.text }}>{t("readerFont")}</Text>
                        <View style={{ flex: 1, flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
                          {fonts.map((f) => {
                            const label = t(readerFontLabelKey(f));
                            return chip(rd.font === f, label, `${t("readerFont")} ${label}`, () => patchReader({ font: f }));
                          })}
                        </View>
                      </View>
                      {divider()}
                      {/* size + line height */}
                      <View style={rowStyle}>
                        <Text style={{ width: 104, fontSize: 13, fontWeight: 500, color: th.text }}>{t("readerFontSize")}</Text>
                        <View style={{ flex: 1, flexDirection: "row", alignItems: "center", gap: 8 }}>
                          <Button accessibilityLabel={`${t("readerFontSize")} -`} disabled={rd.fontSize <= 12} onPress={() => stepFont(-1)} style={{ ...ghostBtn, paddingHorizontal: 10, paddingVertical: 3 }}>
                            <Text style={{ fontSize: 13, color: th.text }}>−</Text>
                          </Button>
                          <Text style={{ minWidth: 46, fontSize: 13, fontWeight: 600, color: th.text, textAlign: "center" }}>{formatFontSize(rd.fontSize)}</Text>
                          <Button accessibilityLabel={`${t("readerFontSize")} +`} disabled={rd.fontSize >= 36} onPress={() => stepFont(1)} style={{ ...ghostBtn, paddingHorizontal: 10, paddingVertical: 3 }}>
                            <Text style={{ fontSize: 13, color: th.text }}>+</Text>
                          </Button>
                          <View style={{ width: 8 }} />
                          <Text style={{ fontSize: 12.5, color: th.textMuted }}>{`${t("readerLineHeight")} · ${t(readerLeadingLabelKey(rd.leading))}`}</Text>
                        </View>
                      </View>
                      {divider()}
                      {/* leading chips */}
                      <View style={rowStyle}>
                        <Text style={{ width: 104, fontSize: 13, fontWeight: 500, color: th.text }}>{t("readerLineHeight")}</Text>
                        <View style={{ flex: 1, flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
                          {leadings.map((l) => {
                            const label = t(readerLeadingLabelKey(l));
                            return chip(rd.leading === l, label, `${t("readerLineHeight")} ${label}`, () => patchReader({ leading: l }));
                          })}
                        </View>
                      </View>
                      {divider()}
                      {/* publisher styles */}
                      <View style={rowStyle}>
                        <View style={colStyle}>
                          <Text style={titleStyle}>{t("readerPublisherStyles")}</Text>
                          <Text style={subStyle}>{t("readerPublisherStylesSub")}</Text>
                        </View>
                        {toggle(rd.publisherStyles, t("readerPublisherStyles"), (v) => patchReader({ publisherStyles: v }))}
                      </View>
                      {divider()}
                      {/* publisher fonts */}
                      <View style={rowStyle}>
                        <View style={colStyle}>
                          <Text style={titleStyle}>{t("readerPublisherFonts")}</Text>
                          <Text style={subStyle}>{t("readerPublisherFontsSub")}</Text>
                        </View>
                        {toggle(rd.publisherFonts, t("readerPublisherFonts"), (v) => patchReader({ publisherFonts: v }))}
                      </View>
                      {divider()}
                      {/* animations (forced off by E-Ink mode) */}
                      <View style={rowStyle}>
                        <View style={colStyle}>
                          <Text style={titleStyle}>{t("readerAnimations")}</Text>
                          <Text style={subStyle}>{motionOn ? t("readerAnimationsOn") : t("readerAnimationsOff")}</Text>
                        </View>
                        {toggle(motionOn, t("readerAnimations"), (v) => patchReader({ animations: v }), eink || rd.theme === "eink")}
                      </View>
                      {/* type specimen */}
                      <View style={{ height: th.hairlineWidth, backgroundColor: th.hairline }} />
                      <View style={{ paddingHorizontal: 16, paddingVertical: 12, gap: 4 }}>
                        <Text
                          style={{
                            fontSize: rd.fontSize,
                            lineHeight: Math.round(rd.fontSize * (rd.leading === "tight" ? 1.5 : rd.leading === "relaxed" ? 2.3 : 1.9)),
                            fontFamily: readerFontFamily(rd.font),
                            color: th.text,
                          }}
                        >
                          {t("readerAIEmptyTitle")}
                        </Text>
                        <Text style={{ fontSize: 11.5, color: th.textMuted }}>
                          {`${t(readerThemeLabelKey(rd.theme))} · ${t(readerFontLabelKey(rd.font))} · ${formatFontSize(rd.fontSize)} · ${t(readerLeadingLabelKey(rd.leading))}`}
                        </Text>
                      </View>
                    </View>
                  </View>

                  {/* ------------------------------------------------ Cloud sync account & E2EE */}
                  <View style={{ gap: 6 }}>
                    {sectionLabel(t("settingsSectionAccount"))}
                    <View style={groupStyle}>
                      {st.signedIn ? (
                        <View style={rowStyle}>
                          <View style={{ width: 36, height: 36, alignItems: "center", justifyContent: "center", borderRadius: eink ? 2 : 999, backgroundColor: eink ? th.elevated : th.accentSoft, borderWidth: eink ? 2 : 0, borderColor: th.border }}>
                            <Text style={{ fontSize: 15, fontWeight: 700, color: th.eink ? th.text : th.accent }}>{Array.from(st.account.trim())[0]?.toUpperCase() ?? "?"}</Text>
                          </View>
                          <View style={{ flex: 1, gap: 1 }}>
                            <Text style={{ fontSize: 14, fontWeight: 600, color: th.text }}>{st.account}</Text>
                            <Text style={{ fontSize: 11.5, color: th.textMuted }}>{st.server}</Text>
                          </View>
                          <Button accessibilityLabel={t("shelfSyncNow")} onPress={syncNow} style={primaryBtn}>
                            <Text style={{ fontSize: 12.5, fontWeight: 500, color: th.accentText }}>{t("shelfSyncNow")}</Text>
                          </Button>
                          <Button accessibilityLabel={t("settingsSignOut")} onPress={signOut} style={ghostBtn}>
                            <Text style={{ fontSize: 12.5, color: th.text }}>{t("settingsSignOut")}</Text>
                          </Button>
                        </View>
                      ) : (
                        <View style={{ gap: 0 }}>
                          {formRow(
                            t("settingsServer"),
                            <Input
                              style={{ flex: 1 }}
                              placeholder="https://sync.example.com/v1"
                              accessibilityLabel={t("settingsServer")}
                              value={server()}
                              onChange={({ value }) => server.set(value)}
                            />,
                          )}
                          {divider()}
                          {formRow(
                            t("settingsEmail"),
                            <Input
                              style={{ flex: 1 }}
                              placeholder="you@example.com"
                              accessibilityLabel={t("settingsEmail")}
                              value={email()}
                              onChange={({ value }) => email.set(value)}
                            />,
                          )}
                          {codeSent() ? (
                            <View style={{ gap: 0 }}>
                              {divider()}
                              {formRow(
                                t("settingsCode"),
                                <Input
                                  style={{ width: 180 }}
                                  placeholder={t("settingsCodePlaceholder")}
                                  accessibilityLabel={t("settingsCode")}
                                  value={code()}
                                  onChange={({ value }) => code.set(value)}
                                />,
                              )}
                            </View>
                          ) : (
                            <View />
                          )}
                          {divider()}
                          <View style={{ flexDirection: "row", justifyContent: "flex-end", alignItems: "center", gap: 8, paddingHorizontal: 16, paddingVertical: 11 }}>
                            <Button accessibilityLabel={t("settingsSendCode")} disabled={email().trim() === ""} onPress={sendCode} style={ghostBtn}>
                              <Text style={{ fontSize: 12.5, color: th.text }}>{t("settingsSendCode")}</Text>
                            </Button>
                            {codeSent() ? (
                              <Button accessibilityLabel={t("settingsSignIn")} disabled={code().trim().length !== 6} onPress={signIn} style={primaryBtn}>
                                <Text style={{ fontSize: 12.5, fontWeight: 500, color: th.accentText }}>{t("settingsSignIn")}</Text>
                              </Button>
                            ) : (
                              <View />
                            )}
                          </View>
                        </View>
                      )}

                      {/* E2EE */}
                      {st.signedIn ? (
                        <View style={{ gap: 0 }}>
                          {dividerBox}
                          {st.e2ee === "unlocked" ? (
                            <View style={rowStyle}>
                              <Text style={{ fontSize: 15, color: th.textMuted }}>🔒</Text>
                              <View style={colStyle}>
                                <Text style={titleStyle}>{t("settingsE2EEEnabled")}</Text>
                                <Text style={subStyle}>{t("settingsE2EEEnabledSub")}</Text>
                              </View>
                              <View style={{ flexDirection: "row", alignItems: "center", gap: 5, paddingHorizontal: 9, paddingVertical: 3, borderRadius: 999, backgroundColor: eink ? th.elevated : "#30d15824", borderWidth: eink ? 2 : 0, borderColor: th.border }}>
                                <Text style={{ fontSize: 11.5, fontWeight: 500, color: th.successText }}>{`✓ ${t("settingsE2EEUnlocked")}`}</Text>
                              </View>
                            </View>
                          ) : (
                            <View style={rowStyle}>
                              <Text style={{ fontSize: 15, color: th.textMuted }}>🔒</Text>
                              <Input
                                style={{ flex: 1 }}
                                placeholder={t("settingsPassphrasePlaceholder")}
                                accessibilityLabel={t("settingsPassphraseLabel")}
                                value={passphrase()}
                                onChange={({ value }) => passphrase.set(value)}
                              />
                              {st.e2ee === "locked" ? (
                                <View style={{ paddingHorizontal: 8, paddingVertical: 2, borderRadius: 999, borderWidth: eink ? 2 : 1, borderColor: th.border, backgroundColor: eink ? th.elevated : th.surface }}>
                                  <Text style={{ fontSize: 11, fontWeight: 500, color: th.textMuted }}>{t("accountE2EELocked")}</Text>
                                </View>
                              ) : (
                                <View />
                              )}
                              <Button accessibilityLabel={st.e2ee === "off" ? t("settingsE2EEEnable") : t("settingsE2EEUnlock")} disabled={passphrase() === ""} onPress={submitPassphrase} style={ghostBtn}>
                                <Text style={{ fontSize: 12.5, color: th.text }}>{st.e2ee === "off" ? t("settingsE2EEEnable") : t("settingsE2EEUnlock")}</Text>
                              </Button>
                            </View>
                          )}
                        </View>
                      ) : (
                        <View />
                      )}
                    </View>
                    {footnote(st.signedIn && st.e2ee !== "unlocked" ? t("settingsAccountFootnoteE2EE") : t("settingsAccountFootnote"))}
                  </View>

                  {/* ------------------------------------------------ Devices & book files */}
                  {st.signedIn ? (
                    <View style={{ gap: 6 }}>
                      {sectionLabel(t("settingsSectionDevices"))}
                      <View style={groupStyle}>
                        <View style={rowStyle}>
                          <View style={colStyle}>
                            <Text style={titleStyle}>{t("settingsUploadBooks")}</Text>
                            <Text style={subStyle}>{t("settingsUploadBooksSub")}</Text>
                          </View>
                          {toggle(st.uploadBooks, t("settingsUploadBooks"), toggleUpload)}
                        </View>
                        {dividerBox}
                        <View style={{ flexDirection: "row", alignItems: "center", paddingHorizontal: 16, paddingTop: 10, paddingBottom: 6 }}>
                          <Text style={{ fontSize: 12.5, fontWeight: 600, color: th.textMuted }}>{t("settingsDevicesTitle")}</Text>
                          <View style={{ flex: 1 }} />
                          <Button accessibilityLabel={t("commonRefresh")} onPress={refreshDevices} style={{ ...ghostBtn, paddingHorizontal: 9, paddingVertical: 3 }}>
                            <Text style={{ fontSize: 11.5, color: th.text }}>{t("commonRefresh")}</Text>
                          </Button>
                        </View>
                        {devices().length === 0 ? (
                          <Text style={{ fontSize: 12.5, color: th.textMuted, paddingHorizontal: 16, paddingBottom: 14 }}>{t("settingsDevicesEmpty")}</Text>
                        ) : (
                          <View>
                            {devices().map((device, i) => (
                              <View>
                                {i > 0 ? dividerBox : <View />}
                                <View style={{ flexDirection: "row", alignItems: "center", gap: 12, paddingHorizontal: 16, paddingVertical: 10 }}>
                                  <Text style={{ fontSize: 14, color: th.textMuted }}>▣</Text>
                                  <View style={{ flex: 1, gap: 1 }}>
                                    <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
                                      <Text style={{ fontSize: 13, fontWeight: 500, color: th.text }}>{device.name}</Text>
                                      {device.current ? (
                                        <View style={{ paddingHorizontal: 6, paddingVertical: 1, borderRadius: 999, backgroundColor: eink ? th.elevated : th.accentSoft, borderWidth: eink ? 2 : 0, borderColor: th.border }}>
                                          <Text style={{ fontSize: 10.5, fontWeight: 500, color: th.eink ? th.text : th.accent }}>{t("settingsDeviceCurrent")}</Text>
                                        </View>
                                      ) : (
                                        <View />
                                      )}
                                    </View>
                                    <Text style={{ fontSize: 11.5, color: th.textMuted }}>{deviceLastSeen(device, loc)}</Text>
                                  </View>
                                  {device.current ? (
                                    <View />
                                  ) : (
                                    <Button accessibilityLabel={`${t("settingsDeviceRevoke")} ${device.name}`} onPress={() => revoke(device)} style={{ paddingHorizontal: 10, paddingVertical: 3, borderRadius: 6, borderWidth: eink ? 2 : 1, borderColor: eink ? th.border : th.hairline, backgroundColor: th.elevated }}>
                                      <Text style={{ fontSize: 12, color: th.danger }}>{t("settingsDeviceRevoke")}</Text>
                                    </Button>
                                  )}
                                </View>
                              </View>
                            ))}
                          </View>
                        )}
                      </View>
                    </View>
                  ) : (
                    <View />
                  )}

                  {/* ------------------------------------------------ AI reading assistant */}
                  <View style={{ gap: 6 }}>
                    {sectionLabel(t("settingsSectionAI"))}
                    <View style={groupStyle}>
                      {formRow(
                        t("settingsAIBaseURL"),
                        <Input style={{ flex: 1 }} placeholder="https://api.openai.com/v1" accessibilityLabel={t("settingsAIBaseURL")} value={aiBase()} onChange={({ value }) => aiBase.set(value)} />,
                      )}
                      {divider()}
                      {formRow(
                        t("settingsAIModel"),
                        <Input style={{ flex: 1 }} placeholder="gpt-4o-mini" accessibilityLabel={t("settingsAIModel")} value={aiModel()} onChange={({ value }) => aiModel.set(value)} />,
                      )}
                      {divider()}
                      {formRow(
                        t("settingsAISummaryModel"),
                        <Input style={{ flex: 1 }} placeholder={t("settingsAISummaryPlaceholder")} accessibilityLabel={t("settingsAISummaryModel")} value={aiSummary()} onChange={({ value }) => aiSummary.set(value)} />,
                      )}
                      {divider()}
                      {formRow(
                        t("settingsAIEmbedModel"),
                        <Input style={{ flex: 1 }} placeholder={t("settingsAIEmbedPlaceholder")} accessibilityLabel={t("settingsAIEmbedModel")} value={aiEmbed()} onChange={({ value }) => aiEmbed.set(value)} />,
                      )}
                      {divider()}
                      {formRow(
                        t("settingsAIKey"),
                        <View style={{ flex: 1, flexDirection: "row", alignItems: "center", gap: 8 }}>
                          <Input style={{ flex: 1 }} placeholder={aiSavedKey() !== "" ? aiSavedKey() : "sk-…"} accessibilityLabel={t("settingsAIKey")} value={aiKey()} onChange={({ value }) => aiKey.set(value)} />
                          {aiSavedKey() !== "" ? <Text style={{ fontSize: 11.5, color: th.textMuted }}>{aiSavedKey()}</Text> : <View />}
                        </View>,
                      )}
                      {divider()}
                      <View style={{ flexDirection: "row", justifyContent: "flex-end", paddingHorizontal: 16, paddingVertical: 11 }}>
                        <Button accessibilityLabel={t("settingsAISave")} onPress={saveAI} style={primaryBtn}>
                          <Text style={{ fontSize: 12.5, fontWeight: 500, color: th.accentText }}>{t("settingsAISave")}</Text>
                        </Button>
                      </View>
                    </View>
                    {footnote(t("settingsAIFootnote"))}
                  </View>

                  {/* footer status */}
                  {status() !== "" || st.lastSync !== "" ? (
                    <View style={{ flexDirection: "row", alignItems: "center", paddingHorizontal: 4, gap: 8 }}>
                      {status() !== "" ? <Text style={{ fontSize: 12, color: th.textMuted }}>{status()}</Text> : <View />}
                      <View style={{ flex: 1 }} />
                      {st.lastSync !== "" ? <Text style={{ fontSize: 11.5, color: th.textTertiary }}>{t("shelfLastSynced", { time: st.lastSync })}</Text> : <View />}
                    </View>
                  ) : (
                    <View />
                  )}
                </View>
              </View>
            </Scroll>
          </View>
        );
      }}
    </View>
  );
}
