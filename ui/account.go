package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	esync "emberquire/internal/sync"
	"emberquire/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// accountView renders the sync account, language, and AI configuration screen
// in a calm macOS System Settings-inspired grouped layout.
func (a *App) accountView() {
	c := ui.Current()
	p := paletteFor()
	m := a.m()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar()
	topBarH := max(float32(52), bar.Height)
	leftPad := max(float32(16), bar.Left+12)

	sectionLabel := func(label string) {
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.Padding(0, 0, 0, 4))
	}
	group := func(build func()) {
		// TODO(mygo 1.0): .Background(p.Elevated) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Shadow(p.ShadowSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(style.Fill), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(12), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: p.ShadowSubtle})).Children(build)
	}
	footnote := func(text string) {
		// TODO(mygo 1.0): .TextColor(p.TextTertiary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(11.5), style.TextColor(p.TextTertiary), style.LineHeight(1.45), style.Padding(0, 4))
	}
	formRow := func(label string, build func()) {
		ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Padding(11, 16)).Children(func() {
			ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Width(104), style.NoShrink(true))
			ui.Row().Style(style.Grow(1), style.Align(style.Center), style.Gap(8)).Children(build)
		})
	}

	successText := style.Palette.Success
	if !p.Dark {
		successText = style.Hex("#1e8e3e")
	}

	// TODO(mygo 1.0): .Background(p.SettingsBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.SettingsBg)).Children(func() {
		// Unified macOS toolbar header.
		// TODO(mygo 1.0): .Height(topBarH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(leftPad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(p.ElevatedSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(topBarH), style.NoShrink(true), style.Padding(0, 20, 0, leftPad), style.Gap(10), style.Align(style.Center), style.Background(p.ElevatedSubtle)).DragWindow().Children(func() {
			if ghostTextButton("back-shelf", iconBack, m.CommonBackToShelf(), false, a.busy) {
				a.screen = "shelf"
			}
			// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Hairline), style.Margin(0, 2))
			ui.Text(m.SettingsTitle()).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(style.Palette.Text), style.LetterSpacing(-0.2))
			ui.Spacer()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.account != "" {
				// TODO(mygo 1.0): .Background(style.Palette.Success.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(3, 10), style.Radius(999), style.Background(style.Palette.Success.Alpha(0.14))).Children(func() {
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.Background(style.Palette.Success))
					ui.Text(m.SettingsSignedIn()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(successText))
				})
			}
		})
		// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))

		ui.ScrollView().Style(style.Grow(1)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(24, 24, 40, 24)).Children(func() {
				ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(680), style.Gap(20)).Children(func() {
					// Section 0: Appearance & Language.
					ui.Column().Style(style.Gap(7)).Children(func() {
						sectionLabel(m.SettingsSectionAppearance())
						group(func() {
							// Row 1: Appearance mode segmented control.
							ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(11, 16)).Children(func() {
								ui.Text(m.SettingsAppearance()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1))
								ui.Row().Style(style.Background(style.Palette.Surface), style.Radius(8), style.Padding(3), style.Gap(2)).Children(func() {
									// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
									for _, opt := range []struct {
										id, label string
									}{
										{"", m.SettingsLangAuto()},
										{"light", m.ReaderThemeLight()},
										{"dark", m.ReaderThemeDark()},
									} {
										o := opt
										key := "app-theme-auto"
										if o.id != "" {
											key = "app-theme-" + o.id
										}
										active := a.appTheme == o.id
										btn := ui.ButtonBase().Key(key).Style(style.Padding(4, 11), style.Radius(6), style.Align(style.Center), style.Justify(style.Center))
										fgCol := style.Palette.TextMuted
										// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
										if active {
											// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
											// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
											btn.Background(p.Elevated).Shadow(0, 1, 3, 0, p.ShadowSubtle)
											fgCol = style.Palette.Text
										} else if btn.Hovered() {
											fgCol = style.Palette.Text
										}
										btn.Children(func() {
											ui.Text(o.label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fgCol), style.SingleLine(true))
										})
										btn.OnClick(func() {
											defer touch()
											a.setAppTheme(o.id)
										})
									}
								})
							})
							ui.Box().Style(style.Width(style.Fill), style.Padding(0, 16)).Children(func() {
								// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
							})

							// Row 2: Accent color swatches.
							accentName := func(id string) string {
								switch id {
								case "blue":
									return m.SettingsAccentBlue()
								case "ember":
									return m.SettingsAccentEmber()
								case "purple":
									return m.SettingsAccentPurple()
								case "pink":
									return m.SettingsAccentPink()
								case "green":
									return m.SettingsAccentGreen()
								case "graphite":
									return m.SettingsAccentGraphite()
								}
								return m.SettingsAccentAuto()
							}
							ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(11, 16)).Children(func() {
								ui.Text(m.SettingsAccentColor()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1))
								ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									// System default auto swatch.
									autoActive := a.appAccent == ""
									autoRing := style.Transparent
									if autoActive {
										autoRing = style.Palette.Text.Alpha(0.5)
									}
									autoDot := ui.ButtonBase().Key("app-accent-auto").Label(m.SettingsAccentAuto()).Tooltip(m.SettingsAccentAuto()).Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(999), style.BorderWidth(1.5), style.BorderColor(autoRing))
									autoDot.Children(func() {
										// TODO(mygo 1.0): .Border(p.PopoverBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										ui.Box().Style(style.Width(16), style.Height(16), style.Radius(999), style.BorderWidth(1), style.BorderColor(p.PopoverBorder), ui.GradientFill(ui.LinearGradient{
											Angle: 135,
											From:  style.Hex("#007aff"),
											To:    style.Hex("#34c759"),
										}), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
											// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
											if autoActive {
												ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.Background(style.Hex("#ffffff")))
											}
										})
									})
									autoDot.OnClick(func() {
										defer touch()
										a.setAppAccent("")
									})
									// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
									for _, sw := range accentSwatches {
										s := sw
										col := s.lightColor
										if p.Dark {
											col = s.darkColor
										}
										active := a.appAccent == s.id
										ring := style.Transparent
										if active {
											ring = col.Alpha(0.65)
										}
										tip := accentName(s.id)
										dot := ui.ButtonBase().Key("app-accent-"+s.id).Label(tip).Tooltip(tip).Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center), style.Radius(999), style.BorderWidth(1.5), style.BorderColor(ring))
										dot.Children(func() {
											// TODO(mygo 1.0): .Background(col) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
											ui.Box().Style(style.Width(16), style.Height(16), style.Radius(999), style.Background(col), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
												if active {
													ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.Background(style.Hex("#ffffff")))
												}
											})
										})
										dot.OnClick(func() {
											defer touch()
											a.setAppAccent(s.id)
										})
									}
								})
							})
							ui.Box().Style(style.Width(style.Fill), style.Padding(0, 16)).Children(func() {
								// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
							})

							// Row 3: Language selector.
							ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(11, 16)).Children(func() {
								ui.Text(m.SettingsLanguage()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1))
								langBtn := ui.PopoverMenuButton(languageDisplayName(a.lang, m), func(menu *ui.Menu) {
									menu.Item(m.SettingsLangAuto()).Radio(a.lang == "").OnClick(func() {
										defer touch()
										a.setLanguage("")
									})
									menu.Separator()
									for _, tag := range locales.Catalog.Languages() {
										lang := tag
										menu.Item(languageDisplayName(lang, m)).Radio(a.lang == lang).OnClick(func() {
											defer touch()
											a.setLanguage(lang)
										})
									}
								}, appleMenuOpts(p)).Key("language-picker")

								// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
								// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
								// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
								langBtn.FontSize(12.5).Padding(4, 10).Radius(7)
							})
						})
						footnote(m.SettingsAppearanceFootnote())
					})

					// Section 1: Cloud Sync Account & E2EE.
					ui.Column().Style(style.Gap(7)).Children(func() {
						sectionLabel(m.SettingsSectionAccount())
						group(func() {
							// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							if a.account != "" {
								initial := m.CommonUnknown()
								runes := []rune(strings.TrimSpace(a.account))
								if len(runes) > 0 {
									initial = strings.ToUpper(string(runes[0]))
								}
								ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(14, 16)).Children(func() {
									// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Column().Style(style.Width(36), style.Height(36), style.Align(style.Center), style.Justify(style.Center), style.Radius(999), style.Background(style.Palette.Accent.Alpha(0.14))).Children(func() {
										ui.Text(initial).Style(style.FontSize(15), style.FontWeight(700), style.TextColor(style.Palette.Accent))
									})
									ui.Column().Style(style.Gap(1), style.Grow(1)).Children(func() {
										ui.Text(a.account).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
										if a.syncServer != "" {
											ui.Text(a.syncServer).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
										}
									})
									ui.PrimaryButton(m.ShelfSyncNow()).Key("sync-now").Disabled(a.busy).Style(style.FontSize(12.5), style.Padding(5, 12), style.Radius(7)).OnClick(func() {
										defer touch()
										a.syncNow()
									})
									ui.Button(m.SettingsSignOut()).Key("logout").Disabled(a.busy).Style(style.FontSize(12.5), style.Padding(5, 11), style.Radius(7)).OnClick(func() {
										defer touch()
										a.logout()
									})
								})
							} else {
								formRow(m.SettingsServer(), func() {
									// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.syncServer in a *ui.Signal and pass it
									ui.TextInput(&a.syncServer).Placeholder("https://sync.example.com/v1").Label(m.SettingsServer()).Style(style.Grow(1))
								})
								// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
								formRow(m.SettingsEmail(), func() {
									// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.syncEmail in a *ui.Signal and pass it
									ui.TextInput(&a.syncEmail).Placeholder("you@example.com").Label(m.SettingsEmail()).Style(style.Grow(1))
								})
								if a.codeSent {
									// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
									formRow(m.SettingsCode(), func() {
										// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.syncCode in a *ui.Signal and pass it
										ui.TextInput(&a.syncCode).Placeholder(m.SettingsCodePlaceholder()).Label(m.SettingsCode()).Style(style.Width(160))
									})
								}
								// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
								ui.Row().Style(style.Gap(8), style.Padding(11, 16), style.Justify(style.End), style.Align(style.Center)).Children(func() {
									ui.Button(m.SettingsSendCode()).Key("send-code").Disabled(a.busy || strings.TrimSpace(a.syncEmail) == "").Style(style.FontSize(12.5), style.Padding(5, 12), style.Radius(7)).OnClick(func() {
										defer touch()
										a.sendCode()
									})
									// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
									if a.codeSent && ui.PrimaryButton(m.SettingsSignIn()).Key("login").Disabled(a.busy || len(strings.TrimSpace(a.syncCode)) != 6).Style(style.FontSize(12.5), style.Padding(5, 14), style.Radius(7)).Clicked() {
										a.verifyCode()
									}
								})
							}

							// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							if a.syncKey != nil || (a.e2eeChecked && a.syncKey == nil) {
								// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
								ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(12, 16)).Children(func() {
									ui.Icon(iconLock).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted))
									if a.syncKey != nil {
										ui.Column().Style(style.Gap(1), style.Grow(1)).Children(func() {
											ui.Text(m.SettingsE2EEEnabled()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text))
											ui.Text(m.SettingsE2EEEnabledSub()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
										})
										// TODO(mygo 1.0): .Background(style.Palette.Success.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										ui.Row().Style(style.Gap(5), style.Align(style.Center), style.Padding(3, 9), style.Radius(999), style.Background(style.Palette.Success.Alpha(0.14))).Children(func() {
											ui.Icon(iconCheck).Style(style.Width(11), style.Height(11), style.TextColor(successText))
											ui.Text(m.SettingsE2EEUnlocked()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(successText))
										})
									} else {
										label := m.SettingsE2EEEnable()
										if a.e2eeEnabled {
											label = m.SettingsE2EEUnlock()
										}
										// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.passphrase in a *ui.Signal and pass it
										ui.TextInput(&a.passphrase).Placeholder(m.SettingsPassphrasePlaceholder()).Label(m.SettingsPassphraseLabel()).Style(style.Grow(1))
										ui.Button(label).Key("e2ee").Disabled(a.busy || a.passphrase == "").Style(style.FontSize(12.5), style.Padding(5, 11), style.Radius(7)).OnClick(func() {
											defer touch()
											a.e2ee()
										})
									}
								})
							}
						})
						if a.account != "" && a.e2eeChecked && a.syncKey == nil {
							footnote(m.SettingsAccountFootnoteE2EE())
						} else {
							footnote(m.SettingsAccountFootnote())
						}
					})

					// Section 2: Devices & Book File Upload.
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if a.account != "" {
						ui.Column().Style(style.Gap(7)).Children(func() {
							sectionLabel(m.SettingsSectionDevices())
							group(func() {
								uploadOn := a.uploadBooks
								ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(12, 16)).Children(func() {
									ui.Column().Style(style.Gap(1), style.Grow(1)).Children(func() {
										ui.Text(m.SettingsUploadBooks()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text))
										ui.Text(m.SettingsUploadBooksSub()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
									})
									// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep uploadOn in a *ui.Signal and pass it
									// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
									// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
									if ui.Switch(&uploadOn).Key("toggle-upload-books").Disabled(a.busy).Changed() {
										a.toggleBookUpload()
									}
								})
								// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
								ui.Row().Style(style.Padding(11, 16, 8, 16), style.Align(style.Center)).Children(func() {
									ui.Text(m.SettingsDevicesTitle()).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
									ui.Spacer()
									if ghostTextButton("devices-refresh", iconSync, m.CommonRefresh(), false, a.busy) {
										a.loadDevices()
									}
								})
								if len(a.devices) == 0 {
									ui.Text(m.SettingsDevicesEmpty()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(0, 16, 14, 16))
								}
								for i, device := range a.devices {
									d := device
									if i > 0 {
										ui.Box().Style(style.Width(style.Fill), style.Padding(0, 16)).Children(func() {
											// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
											ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
										})
									}
									sub := d.Platform
									if d.LastSeenAt > 0 {
										sub += " · " + m.SettingsDeviceLastSeen(time.UnixMilli(d.LastSeenAt).Local().Format("2006-01-02 15:04"))
									}
									ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(10, 16)).Children(func() {
										ui.Icon(iconLaptop).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted))
										ui.Column().Style(style.Gap(1), style.Grow(1)).Children(func() {
											ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
												ui.Text(d.Name).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
												if d.Current {
													// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
													ui.Text(m.SettingsDeviceCurrent()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(style.Palette.Accent), style.Padding(1, 6), style.Radius(999), style.Background(style.Palette.Accent.Alpha(0.12)))
												}
											})
											ui.Text(sub).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
										})
										if !d.Current {
											ui.Button(m.SettingsDeviceRevoke()).Key("revoke-"+d.ID).Disabled(a.busy).Style(style.FontSize(12), style.Padding(3, 10), style.TextColor(style.Palette.Danger), style.Radius(6)).OnClick(func() {
												defer touch()
												a.revokeDevice(d.ID)
											})
										}
									})
								}
							})
						})
					}

					// Section 3: AI Reading Assistant.
					ui.Column().Style(style.Gap(7)).Children(func() {
						sectionLabel(m.SettingsSectionAI())
						group(func() {
							formRow(m.SettingsAIBaseURL(), func() {
								// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.aiBase in a *ui.Signal and pass it
								ui.TextInput(&a.aiBase).Placeholder("https://api.openai.com/v1").Label(m.SettingsAIBaseURL()).Style(style.Grow(1))
							})
							// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
							formRow(m.SettingsAIModel(), func() {
								// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.aiModel in a *ui.Signal and pass it
								ui.TextInput(&a.aiModel).Placeholder("gpt-4o-mini").Label(m.SettingsAIModel()).Style(style.Grow(1))
							})
							// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
							formRow(m.SettingsAISummaryModel(), func() {
								// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.aiSummary in a *ui.Signal and pass it
								ui.TextInput(&a.aiSummary).Placeholder(m.SettingsAISummaryPlaceholder()).Label(m.SettingsAISummaryModel()).Style(style.Grow(1))
							})
							// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
							formRow(m.SettingsAIEmbedModel(), func() {
								// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.aiEmbed in a *ui.Signal and pass it
								ui.TextInput(&a.aiEmbed).Placeholder(m.SettingsAIEmbedPlaceholder()).Label(m.SettingsAIEmbedModel()).Style(style.Grow(1))
							})
							// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
							formRow(m.SettingsAIKey(), func() {
								// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.aiKey in a *ui.Signal and pass it
								ui.TextInput(&a.aiKey).Placeholder("sk-…").Label(m.SettingsAIKey()).Style(style.Grow(1))
							})
							// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
							ui.Row().Style(style.Padding(11, 16), style.Justify(style.End)).Children(func() {
								ui.PrimaryButton(m.SettingsAISave()).Key("ai-save").Disabled(a.busy).Style(style.FontSize(12.5), style.Padding(5, 14), style.Radius(7)).OnClick(func() {
									defer touch()
									a.saveAIConfig()
								})
							})
						})
						footnote(m.SettingsAIFootnote())
					})

					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if a.lastSync != "" || a.status != "" {
						ui.Row().Style(style.Align(style.Center), style.Padding(0, 4)).Children(func() {
							if a.status != "" {
								ui.Text(a.status).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
							}
							ui.Spacer()
							if a.lastSync != "" {
								// TODO(mygo 1.0): .TextColor(p.TextTertiary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(m.ShelfLastSynced(a.lastSync)).Style(style.FontSize(11.5), style.TextColor(p.TextTertiary))
							}
						})
					}
				})
			})
		})
	})
}
func (a *App) accountClient() *esync.Client {
	base := strings.TrimSpace(strings.TrimSuffix(a.syncServer, "/"))
	return &esync.Client{BaseURL: base, Token: a.accessToken, RefreshToken: a.refreshToken, OnTokens: a.persistTokens}
}

func (a *App) sendCode() {
	a.busy, a.status = true, a.bgm().StatusSendingCode()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		resp, err := a.accountClient().AuthCode(a.ctx, strings.TrimSpace(a.syncEmail))
		a.window.Update(func() {
			a.busy = false
			switch {
			case err != nil:
				a.status = a.bgm().StatusCodeSendFailed(err.Error())
			default:
				a.codeSent = true
				a.status = a.bgm().StatusCodeSent()
				if resp.DevCode != "" {
					a.status = a.bgm().StatusDevCode(resp.DevCode)
				}
			}
		})
	}()
}

func (a *App) verifyCode() {
	a.busy, a.status = true, a.bgm().StatusSigningIn()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		device, err := a.storage.DeviceID(a.ctx)
		var resp esync.VerifyResponse
		if err == nil {
			name := a.bgm().SettingsDeviceDesktop()
			platform := runtime.GOOS
			resp, err = a.accountClient().AuthVerify(a.ctx, strings.TrimSpace(a.syncEmail), strings.TrimSpace(a.syncCode), device, name, platform)
		}
		var tokErr error
		if err == nil {
			for k, v := range map[string]string{
				"sync.base_url":      strings.TrimSuffix(strings.TrimSpace(a.syncServer), "/"),
				"sync.access_token":  resp.AccessToken,
				"sync.refresh_token": resp.RefreshToken,
				"sync.account":       strings.TrimSpace(a.syncEmail),
			} {
				if tokErr = a.storage.SetSetting(a.ctx, k, v); tokErr != nil {
					break
				}
			}
		}
		a.window.Update(func() {
			a.busy = false
			switch {
			case err != nil:
				a.status = a.bgm().StatusSignInFailed(err.Error())
			case tokErr != nil:
				a.status = a.bgm().StatusSaveCredsFailed(tokErr.Error())
			default:
				a.account = strings.TrimSpace(a.syncEmail)
				a.accessToken, a.refreshToken = resp.AccessToken, resp.RefreshToken
				a.codeSent, a.syncCode = false, ""
				a.client = nil
				a.devices = nil
				a.e2eeChecked, a.e2eeEnabled, a.syncKey = false, false, nil
				a.prepareSync()
				a.status = a.bgm().StatusSignedInPreparing()
			}
		})
	}()
}

// stopSync halts the background sync loop and detaches the engine.
func (a *App) stopSync() {
	if a.syncCancel != nil {
		a.syncCancel()
		a.syncCancel = nil
	}
	a.engine.Store(nil)
}

// startSync (re)creates the engine and runs it in the background. It
// refuses to run while the account is known to require E2EE but no key
// has been unlocked, so plaintext ops are never pushed to an E2EE account.
func (a *App) startSync() {
	if a.e2eeEnabled && a.syncKey == nil {
		a.stopSync()
		a.status = a.bgm().StatusE2EELocked()
		return
	}
	if a.syncCancel != nil {
		a.syncCancel()
	}
	client := a.syncClient()
	if client == nil {
		return
	}
	device, err := a.storage.DeviceID(a.ctx)
	if err != nil {
		a.status = a.bgm().StatusDeviceIDFailed(err.Error())
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.syncCancel = cancel
	engine := esync.NewEngine(a.storage, client, a.syncKey, device)
	engine.OnSync = func() {
		books, err := a.storage.Books(context.Background())
		a.window.Update(func() {
			if err == nil {
				a.books = books
			}
			a.applySyncedShelfPrefs()
			a.refreshShelfData()
			a.applySyncedStyle()
		})
	}
	a.engine.Store(engine)
	go engine.Run(ctx)
}

func (a *App) kickSync() {
	if engine := a.engine.Load(); engine != nil {
		engine.Kick()
	}
}

func (a *App) syncNow() {
	engine := a.engine.Load()
	if engine == nil {
		if a.e2eeEnabled && a.syncKey == nil {
			a.status = a.bgm().StatusE2EELockedSyncNow()
		} else {
			a.status = a.bgm().StatusNotSignedIn()
		}
		return
	}
	a.busy, a.status = true, a.bgm().StatusSyncing()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := engine.Sync(a.ctx)
		uploadErr := a.uploadPendingBooks()
		books, _ := a.storage.Books(a.ctx)
		a.window.Update(func() {
			a.busy = false
			if books != nil {
				a.books = books
			}
			a.applySyncedShelfPrefs()
			a.refreshShelfData()
			a.setLastSync()
			switch {
			case err != nil:
				a.status = a.bgm().StatusSyncFailed(err.Error())
			case uploadErr != nil:
				a.status = a.bgm().StatusUploadFailed(uploadErr.Error())
			default:
				a.status = a.bgm().StatusSyncDone()
			}
		})
	}()
}

// uploadPendingBooks pushes local book files the server does not have yet.
func (a *App) uploadPendingBooks() error {
	if !a.uploadBooks {
		return nil
	}
	client := a.syncClient()
	if client == nil {
		return nil
	}
	books, err := a.storage.Books(a.ctx)
	if err != nil {
		return err
	}
	for _, book := range books {
		if book.Path == "" || len(book.Hash) != 64 {
			continue
		}
		if a.bookUploaded(book.Hash) {
			continue
		}
		_, file, err := a.library.OpenBook(a.ctx, book.ID)
		if err != nil {
			continue // file vanished locally; skip quietly
		}
		err = client.UploadBook(a.ctx, book.Hash, book.Format, book.Size, file)
		file.Close()
		if err != nil {
			var httpErr *esync.HTTPError
			if errors.As(err, &httpErr) && httpErr.Status == 413 && strings.Contains(httpErr.Body, "quota_exceeded") {
				return fmt.Errorf("%s", a.bgm().StatusQuotaExceeded(book.Title))
			}
			return fmt.Errorf("%s: %w", book.Title, err)
		}
		a.markBookUploaded(book.Hash)
	}
	return nil
}

// uploadScope identifies the signed-in server and account so upload
// deduplication does not leak across accounts or servers.
func (a *App) uploadScope() string {
	server := strings.TrimSuffix(strings.TrimSpace(a.syncServer), "/")
	if server == "" {
		server, _ = a.storage.Setting(a.ctx, "sync.base_url")
	}
	account := strings.TrimSpace(a.account)
	if account == "" {
		account, _ = a.storage.Setting(a.ctx, "sync.account")
	}
	return server + "|" + account
}

// bookUploaded reports whether this book file was already uploaded to the
// currently signed-in server and account.
func (a *App) bookUploaded(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	v, _ := a.storage.Setting(a.ctx, "sync.uploaded."+a.uploadScope()+"."+hash)
	return v == "1"
}

// markBookUploaded records that the server already holds this book file.
func (a *App) markBookUploaded(hash string) {
	if len(hash) != 64 {
		return
	}
	_ = a.storage.SetSetting(a.ctx, "sync.uploaded."+a.uploadScope()+"."+hash, "1")
}

// e2eePinKey scopes the local "this account uses E2EE" pin so a server
// cannot silently downgrade the account back to plaintext sync.
func (a *App) e2eePinKey() string { return "sync.e2ee." + a.uploadScope() }

func (a *App) e2eePinned() bool {
	v, _ := a.storage.Setting(a.ctx, a.e2eePinKey())
	return v == "1"
}

func (a *App) setE2EEPinned() {
	_ = a.storage.SetSetting(a.ctx, a.e2eePinKey(), "1")
}

func (a *App) logout() {
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		if a.syncCancel != nil {
			a.syncCancel()
			a.syncCancel = nil
		}
		a.engine.Store(nil)
		a.client = nil
		if a.accessToken != "" {
			_ = a.accountClient().Logout(a.ctx)
		}
		for _, k := range []string{"sync.access_token", "sync.refresh_token", "sync.account"} {
			_ = a.storage.SetSetting(a.ctx, k, "")
		}
		a.window.Update(func() {
			a.busy = false
			a.account, a.accessToken, a.refreshToken, a.lastSync = "", "", "", ""
			a.devices = nil
			a.syncKey, a.e2eeChecked, a.e2eeEnabled, a.passphrase = nil, false, false, ""
			a.status = a.bgm().StatusSignedOut()
		})
	}()
}

// loadDevices refreshes the signed-in account's active device list.
func (a *App) loadDevices() {
	if a.account == "" || a.busy {
		return
	}
	client := a.syncClient()
	if client == nil {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		devices, err := client.Devices(a.ctx)
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusDevicesLoadFailed(err.Error())
				return
			}
			a.devices = devices
		})
	}()
}

// revokeDevice signs out another device on the server.
func (a *App) revokeDevice(id string) {
	if a.account == "" || a.busy {
		return
	}
	client := a.syncClient()
	if client == nil {
		return
	}
	a.busy, a.status = true, a.bgm().StatusRevokingDevice()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := client.RevokeDevice(a.ctx, id)
		var devices []esync.Device
		if err == nil {
			devices, _ = client.Devices(a.ctx)
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusRevokeFailed(err.Error())
				return
			}
			if devices != nil {
				a.devices = devices
			}
			a.status = a.bgm().StatusDeviceRevoked()
		})
	}()
}

// toggleBookUpload flips the local preference for uploading book files.
func (a *App) toggleBookUpload() {
	if a.busy {
		return
	}
	next := !a.uploadBooks
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		value := "1"
		if !next {
			value = "0"
		}
		err := a.storage.SetSetting(a.ctx, "sync.upload_books", value)
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusUploadSettingFailed(err.Error())
				return
			}
			a.uploadBooks = next
			if next {
				a.status = a.bgm().StatusUploadEnabled()
			} else {
				a.status = a.bgm().StatusUploadDisabled()
			}
		})
	}()
}

func (a *App) saveAIConfig() {
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		var err error
		for k, v := range map[string]string{
			"ai.base_url":      strings.TrimSuffix(strings.TrimSpace(a.aiBase), "/"),
			"ai.model":         strings.TrimSpace(a.aiModel),
			"ai.summary_model": strings.TrimSpace(a.aiSummary),
			"ai.embed_model":   strings.TrimSpace(a.aiEmbed),
			"ai.api_key":       strings.TrimSpace(a.aiKey),
		} {
			if err == nil {
				err = a.storage.SetSetting(a.ctx, k, v)
			}
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusBookMetaFailed(err.Error())
				return
			}
			a.status = a.bgm().StatusAISettingsSaved()
		})
	}()
}

// prepareSync fetches the wrapped-key record first and only starts the
// sync engine in plaintext mode when the account is not E2EE-protected.
// For E2EE accounts the engine stays stopped until the user unlocks a key.
func (a *App) prepareSync() {
	client := a.syncClient()
	if client == nil {
		return
	}
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		info, err := client.GetKey(a.ctx)
		a.window.Update(func() {
			if a.ctx.Err() != nil {
				return
			}
			a.e2eeChecked = true
			if err != nil {
				a.stopSync()
				a.status = a.bgm().StatusReadE2EEFailed(err.Error())
				return
			}
			if info.E2EE == 0 && a.e2eePinned() {
				a.e2eeEnabled = false
				a.stopSync()
				a.status = a.bgm().StatusE2EEDowngradeBlocked()
				return
			}
			a.e2eeEnabled = info.E2EE != 0
			if a.e2eeEnabled {
				a.setE2EEPinned()
				if a.syncKey == nil {
					a.stopSync()
					a.status = a.bgm().StatusE2EELocked()
					return
				}
			}
			a.startSync()
		})
	}()
}

// e2ee either unlocks the existing wrapped master key (server has one)
// or generates a fresh master key, wraps and uploads it.
func (a *App) e2ee() {
	client := a.syncClient()
	passphrase := a.passphrase
	if client == nil || passphrase == "" {
		return
	}
	a.stopSync()
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		info, err := client.GetKey(a.ctx)
		var key *esync.Key
		existingKey := err == nil && info.E2EE != 0
		if err == nil && info.E2EE == 0 && a.e2eePinned() {
			err = fmt.Errorf("%s", a.bgm().StatusE2EEDowngradeRefused())
		}
		if err == nil && info.E2EE != 0 {
			salt, derr := base64.StdEncoding.DecodeString(info.KDFSalt)
			if derr != nil {
				err = fmt.Errorf("%s", a.bgm().StatusCorruptSalt())
			} else {
				env, derr := esync.UnmarshalEnvelope(info.WrappedKey)
				if derr != nil {
					err = fmt.Errorf("%s", a.bgm().StatusCorruptWrappedKey())
				} else {
					master, derr := esync.UnwrapKey(esync.DeriveKEK([]byte(passphrase), salt), env)
					switch {
					case derr != nil:
						err = fmt.Errorf("%s", a.bgm().StatusWrongPassphrase())
					case subtle.ConstantTimeCompare([]byte(esync.KeyCheck(master)), []byte(info.KeyCheck)) != 1:
						err = fmt.Errorf("%s", a.bgm().StatusPassphraseCheckFailed())
					default:
						key, _ = esync.NewKey(master)
					}
				}
			}
		} else if err == nil {
			master, derr := esync.GenerateMasterKey()
			if derr != nil {
				err = derr
			} else {
				salt := make([]byte, 16)
				if _, derr = rand.Read(salt); derr == nil {
					env, derr := esync.WrapKey(esync.DeriveKEK([]byte(passphrase), salt), master)
					if derr == nil {
						err = client.PutKey(a.ctx, esync.KeyInfo{
							E2EE:       1,
							KDFSalt:    base64.StdEncoding.EncodeToString(salt),
							WrappedKey: esync.MarshalEnvelope(env),
							KeyCheck:   esync.KeyCheck(master),
						})
						if err == nil {
							if serr := a.storage.EnqueueSnapshot(a.ctx); serr != nil {
								err = fmt.Errorf("%s", a.bgm().StatusSnapshotFailed(serr.Error()))
							} else {
								key, _ = esync.NewKey(master)
							}
						}
					}
				}
				if err == nil && derr != nil {
					err = derr
				}
			}
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusE2EESetupFailed(err.Error())
				return
			}
			a.setE2EEPinned()
			a.syncKey = key
			a.passphrase = ""
			a.e2eeChecked, a.e2eeEnabled = true, true
			a.startSync() // restart the loop with the key
			if existingKey {
				a.status = a.bgm().StatusE2EEUnlocked()
			} else {
				a.status = a.bgm().StatusE2EEActivated()
			}
		})
	}()
}

// loadSyncState restores persisted credentials at startup.
func (a *App) loadSyncState() {
	a.syncServer, _ = a.storage.Setting(a.ctx, "sync.base_url")
	a.account, _ = a.storage.Setting(a.ctx, "sync.account")
	a.accessToken, _ = a.storage.Setting(a.ctx, "sync.access_token")
	a.refreshToken, _ = a.storage.Setting(a.ctx, "sync.refresh_token")
	a.uploadBooks = true
	if v, err := a.storage.Setting(a.ctx, "sync.upload_books"); err == nil && v == "0" {
		a.uploadBooks = false
	}
	a.setLastSync()
	a.aiBase, _ = a.storage.Setting(a.ctx, "ai.base_url")
	a.aiModel, _ = a.storage.Setting(a.ctx, "ai.model")
	a.aiSummary, _ = a.storage.Setting(a.ctx, "ai.summary_model")
	a.aiEmbed, _ = a.storage.Setting(a.ctx, "ai.embed_model")
	a.aiKey, _ = a.storage.Setting(a.ctx, "ai.api_key")
	if a.syncServer != "" && a.accessToken != "" {
		a.prepareSync()
	}
}
