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
	"github.com/egoist/mygo/ui"
)

// accountView renders the sync account, language, and AI configuration screen
// in a calm macOS System Settings-inspired grouped layout.
func (a *App) accountView(c *ui.Context) {
	t := c.Theme()
	p := paletteFor(c)
	m := a.m(c)
	bar := c.TitleBar()
	topBarH := max(float32(52), bar.Height)
	leftPad := max(float32(16), bar.Left+12)

	sectionLabel := func(label string) {
		ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(0, 0, 0, 4)
	}
	group := func(build func()) {
		ui.Column(c).FillWidth().Background(p.Elevated).Border(1, p.Hairline).Radius(12).Shadow(0, 1, 3, 0, p.ShadowSubtle).Children(build)
	}
	footnote := func(text string) {
		ui.Text(c, text).FontSize(11.5).TextColor(p.TextTertiary).LineHeight(1.45).Padding(0, 4)
	}
	formRow := func(label string, build func()) {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(11, 16).Children(func() {
			ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(t.Text).Width(104).Shrink(0)
			ui.Row(c).Grow(1).AlignItems(ui.Center).Gap(8).Children(build)
		})
	}

	successText := t.Success
	if !p.Dark {
		successText = ui.Hex("#1e8e3e")
	}

	ui.Column(c).Fill().Background(p.SettingsBg).Children(func() {
		// Unified macOS toolbar header.
		ui.Row(c).Height(topBarH).Shrink(0).DragWindow().Padding(0, 20, 0, leftPad).Gap(10).AlignItems(ui.Center).Background(p.ElevatedSubtle).Children(func() {
			if ghostTextButton(c, "back-shelf", iconBack, m.CommonBackToShelf(), false, a.busy) {
				a.screen = "shelf"
			}
			ui.Box(c).Width(1).Height(16).Background(p.Hairline).Margin(0, 2)
			ui.Text(c, m.SettingsTitle()).FontSize(15).FontWeight(600).TextColor(t.Text).LetterSpacing(-0.2)
			ui.Spacer(c)
			if a.account != "" {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(3, 10).Radius(999).Background(t.Success.Alpha(0.14)).Children(func() {
					ui.Box(c).Size(6, 6).Radius(999).Background(t.Success)
					ui.Text(c, m.SettingsSignedIn()).FontSize(11.5).FontWeight(500).TextColor(successText)
				})
			}
		})
		ui.Box(c).Height(1).FillWidth().Background(p.Hairline)

		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(24, 24, 40, 24).Children(func() {
				ui.Column(c).WidthPercent(100).MaxWidth(680).Gap(20).Children(func() {
					// Section 0: Appearance & Language.
					ui.Column(c).Gap(7).Children(func() {
						sectionLabel(m.SettingsSectionAppearance())
						group(func() {
							// Row 1: Appearance mode segmented control.
							ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(11, 16).Children(func() {
								ui.Text(c, m.SettingsAppearance()).FontSize(13).FontWeight(500).TextColor(t.Text).Grow(1)
								ui.Row(c).Background(t.Surface).Radius(8).Padding(3).Gap(2).Children(func() {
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
										btn := ui.ButtonBase(c).Key(key).Padding(4, 11).Radius(6).Center()
										fgCol := t.TextMuted
										if active {
											btn.Background(p.Elevated).Shadow(0, 1, 3, 0, p.ShadowSubtle)
											fgCol = t.Text
										} else if btn.Hovered() {
											fgCol = t.Text
										}
										btn.Children(func() {
											ui.Text(c, o.label).FontSize(12).FontWeight(500).TextColor(fgCol).SingleLine()
										})
										if btn.Clicked() {
											a.setAppTheme(o.id)
										}
									}
								})
							})
							ui.Box(c).FillWidth().Padding(0, 16).Children(func() {
								ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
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
							ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(11, 16).Children(func() {
								ui.Text(c, m.SettingsAccentColor()).FontSize(13).FontWeight(500).TextColor(t.Text).Grow(1)
								ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
									// System default auto swatch.
									autoActive := a.appAccent == ""
									autoRing := ui.Transparent
									if autoActive {
										autoRing = t.Text.Alpha(0.5)
									}
									autoDot := ui.ButtonBase(c).Key("app-accent-auto").Label(m.SettingsAccentAuto()).Tooltip(m.SettingsAccentAuto()).Size(24, 24).Center().Radius(999).Border(1.5, autoRing)
									autoDot.Children(func() {
										ui.Box(c).Size(16, 16).Radius(999).Border(1, p.PopoverBorder).LinearGradient(ui.LinearGradient{
											Angle: 135,
											From:  ui.Hex("#007aff"),
											To:    ui.Hex("#34c759"),
										}).Center().Children(func() {
											if autoActive {
												ui.Box(c).Size(6, 6).Radius(999).Background(ui.Hex("#ffffff"))
											}
										})
									})
									if autoDot.Clicked() {
										a.setAppAccent("")
									}
									for _, sw := range accentSwatches {
										s := sw
										col := s.lightColor
										if p.Dark {
											col = s.darkColor
										}
										active := a.appAccent == s.id
										ring := ui.Transparent
										if active {
											ring = col.Alpha(0.65)
										}
										tip := accentName(s.id)
										dot := ui.ButtonBase(c).Key("app-accent-"+s.id).Label(tip).Tooltip(tip).Size(24, 24).Center().Radius(999).Border(1.5, ring)
										dot.Children(func() {
											ui.Box(c).Size(16, 16).Radius(999).Background(col).Center().Children(func() {
												if active {
													ui.Box(c).Size(6, 6).Radius(999).Background(ui.Hex("#ffffff"))
												}
											})
										})
										if dot.Clicked() {
											a.setAppAccent(s.id)
										}
									}
								})
							})
							ui.Box(c).FillWidth().Padding(0, 16).Children(func() {
								ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
							})

							// Row 3: Language selector.
							ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(11, 16).Children(func() {
								ui.Text(c, m.SettingsLanguage()).FontSize(13).FontWeight(500).TextColor(t.Text).Grow(1)
								langBtn := ui.PopoverMenuButton(c.Key("language-picker"), languageDisplayName(a.lang, m), func(menu *ui.Menu) {
									if menu.Item(m.SettingsLangAuto()).Radio(a.lang == "").Chosen() {
										a.setLanguage("")
									}
									menu.Separator()
									for _, tag := range locales.Catalog.Languages() {
										lang := tag
										if menu.Item(languageDisplayName(lang, m)).Radio(a.lang == lang).Chosen() {
											a.setLanguage(lang)
										}
									}
								}, appleMenuOpts(p))
								langBtn.FontSize(12.5).Padding(4, 10).Radius(7)
							})
						})
						footnote(m.SettingsAppearanceFootnote())
					})

					// Section 1: Cloud Sync Account & E2EE.
					ui.Column(c).Gap(7).Children(func() {
						sectionLabel(m.SettingsSectionAccount())
						group(func() {
							if a.account != "" {
								initial := m.CommonUnknown()
								runes := []rune(strings.TrimSpace(a.account))
								if len(runes) > 0 {
									initial = strings.ToUpper(string(runes[0]))
								}
								ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(14, 16).Children(func() {
									ui.Column(c).Size(36, 36).Center().Radius(999).Background(t.Accent.Alpha(0.14)).Children(func() {
										ui.Text(c, initial).FontSize(15).FontWeight(700).TextColor(t.Accent)
									})
									ui.Column(c).Gap(1).Grow(1).Children(func() {
										ui.Text(c, a.account).FontSize(14).FontWeight(600).TextColor(t.Text).SingleLine()
										if a.syncServer != "" {
											ui.Text(c, a.syncServer).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
										}
									})
									if ui.PrimaryButton(c, m.ShelfSyncNow()).Key("sync-now").Disabled(a.busy).FontSize(12.5).Padding(5, 12).Radius(7).Clicked() {
										a.syncNow()
									}
									if ui.Button(c, m.SettingsSignOut()).Key("logout").Disabled(a.busy).FontSize(12.5).Padding(5, 11).Radius(7).Clicked() {
										a.logout()
									}
								})
							} else {
								formRow(m.SettingsServer(), func() {
									ui.TextInput(c, &a.syncServer).Placeholder("https://sync.example.com/v1").Label(m.SettingsServer()).Grow(1)
								})
								ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
								formRow(m.SettingsEmail(), func() {
									ui.TextInput(c, &a.syncEmail).Placeholder("you@example.com").Label(m.SettingsEmail()).Grow(1)
								})
								if a.codeSent {
									ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
									formRow(m.SettingsCode(), func() {
										ui.TextInput(c, &a.syncCode).Placeholder(m.SettingsCodePlaceholder()).Label(m.SettingsCode()).Width(160)
									})
								}
								ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
								ui.Row(c).Gap(8).Padding(11, 16).Justify(ui.End).AlignItems(ui.Center).Children(func() {
									if ui.Button(c, m.SettingsSendCode()).Key("send-code").Disabled(a.busy || strings.TrimSpace(a.syncEmail) == "").FontSize(12.5).Padding(5, 12).Radius(7).Clicked() {
										a.sendCode()
									}
									if a.codeSent && ui.PrimaryButton(c, m.SettingsSignIn()).Key("login").Disabled(a.busy || len(strings.TrimSpace(a.syncCode)) != 6).FontSize(12.5).Padding(5, 14).Radius(7).Clicked() {
										a.verifyCode()
									}
								})
							}

							if a.syncKey != nil || (a.e2eeChecked && a.syncKey == nil) {
								ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
								ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(12, 16).Children(func() {
									ui.Icon(c, iconLock).Size(15, 15).TextColor(t.TextMuted)
									if a.syncKey != nil {
										ui.Column(c).Gap(1).Grow(1).Children(func() {
											ui.Text(c, m.SettingsE2EEEnabled()).FontSize(13).FontWeight(500).TextColor(t.Text)
											ui.Text(c, m.SettingsE2EEEnabledSub()).FontSize(11.5).TextColor(t.TextMuted)
										})
										ui.Row(c).Gap(5).AlignItems(ui.Center).Padding(3, 9).Radius(999).Background(t.Success.Alpha(0.14)).Children(func() {
											ui.Icon(c, iconCheck).Size(11, 11).TextColor(successText)
											ui.Text(c, m.SettingsE2EEUnlocked()).FontSize(11.5).FontWeight(500).TextColor(successText)
										})
									} else {
										label := m.SettingsE2EEEnable()
										if a.e2eeEnabled {
											label = m.SettingsE2EEUnlock()
										}
										ui.TextInput(c, &a.passphrase).Placeholder(m.SettingsPassphrasePlaceholder()).Label(m.SettingsPassphraseLabel()).Grow(1)
										if ui.Button(c, label).Key("e2ee").Disabled(a.busy || a.passphrase == "").FontSize(12.5).Padding(5, 11).Radius(7).Clicked() {
											a.e2ee()
										}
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
					if a.account != "" {
						ui.Column(c).Gap(7).Children(func() {
							sectionLabel(m.SettingsSectionDevices())
							group(func() {
								uploadOn := a.uploadBooks
								ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(12, 16).Children(func() {
									ui.Column(c).Gap(1).Grow(1).Children(func() {
										ui.Text(c, m.SettingsUploadBooks()).FontSize(13).FontWeight(500).TextColor(t.Text)
										ui.Text(c, m.SettingsUploadBooksSub()).FontSize(11.5).TextColor(t.TextMuted)
									})
									if ui.Switch(c.Key("toggle-upload-books"), &uploadOn).Disabled(a.busy).Changed() {
										a.toggleBookUpload()
									}
								})
								ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
								ui.Row(c).Padding(11, 16, 8, 16).AlignItems(ui.Center).Children(func() {
									ui.Text(c, m.SettingsDevicesTitle()).FontSize(12.5).FontWeight(600).TextColor(t.TextMuted)
									ui.Spacer(c)
									if ghostTextButton(c, "devices-refresh", iconSync, m.CommonRefresh(), false, a.busy) {
										a.loadDevices()
									}
								})
								if len(a.devices) == 0 {
									ui.Text(c, m.SettingsDevicesEmpty()).FontSize(12.5).TextColor(t.TextMuted).Padding(0, 16, 14, 16)
								}
								for i, device := range a.devices {
									d := device
									if i > 0 {
										ui.Box(c).FillWidth().Padding(0, 16).Children(func() {
											ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
										})
									}
									sub := d.Platform
									if d.LastSeenAt > 0 {
										sub += " · " + m.SettingsDeviceLastSeen(time.UnixMilli(d.LastSeenAt).Local().Format("2006-01-02 15:04"))
									}
									ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(10, 16).Children(func() {
										ui.Icon(c, iconLaptop).Size(15, 15).TextColor(t.TextMuted)
										ui.Column(c).Gap(1).Grow(1).Children(func() {
											ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
												ui.Text(c, d.Name).FontSize(13).FontWeight(500).TextColor(t.Text).SingleLine()
												if d.Current {
													ui.Text(c, m.SettingsDeviceCurrent()).FontSize(10.5).FontWeight(500).TextColor(t.Accent).Padding(1, 6).Radius(999).Background(t.Accent.Alpha(0.12))
												}
											})
											ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
										})
										if !d.Current {
											if ui.Button(c, m.SettingsDeviceRevoke()).Key("revoke-"+d.ID).Disabled(a.busy).FontSize(12).Padding(3, 10).TextColor(t.Danger).Radius(6).Clicked() {
												a.revokeDevice(d.ID)
											}
										}
									})
								}
							})
						})
					}

					// Section 3: AI Reading Assistant.
					ui.Column(c).Gap(7).Children(func() {
						sectionLabel(m.SettingsSectionAI())
						group(func() {
							formRow(m.SettingsAIBaseURL(), func() {
								ui.TextInput(c, &a.aiBase).Placeholder("https://api.openai.com/v1").Label(m.SettingsAIBaseURL()).Grow(1)
							})
							ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
							formRow(m.SettingsAIModel(), func() {
								ui.TextInput(c, &a.aiModel).Placeholder("gpt-4o-mini").Label(m.SettingsAIModel()).Grow(1)
							})
							ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
							formRow(m.SettingsAISummaryModel(), func() {
								ui.TextInput(c, &a.aiSummary).Placeholder(m.SettingsAISummaryPlaceholder()).Label(m.SettingsAISummaryModel()).Grow(1)
							})
							ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
							formRow(m.SettingsAIEmbedModel(), func() {
								ui.TextInput(c, &a.aiEmbed).Placeholder(m.SettingsAIEmbedPlaceholder()).Label(m.SettingsAIEmbedModel()).Grow(1)
							})
							ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
							formRow(m.SettingsAIKey(), func() {
								ui.TextInput(c, &a.aiKey).Placeholder("sk-…").Label(m.SettingsAIKey()).Grow(1)
							})
							ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
							ui.Row(c).Padding(11, 16).Justify(ui.End).Children(func() {
								if ui.PrimaryButton(c, m.SettingsAISave()).Key("ai-save").Disabled(a.busy).FontSize(12.5).Padding(5, 14).Radius(7).Clicked() {
									a.saveAIConfig()
								}
							})
						})
						footnote(m.SettingsAIFootnote())
					})

					if a.lastSync != "" || a.status != "" {
						ui.Row(c).AlignItems(ui.Center).Padding(0, 4).Children(func() {
							if a.status != "" {
								ui.Text(c, a.status).FontSize(12).TextColor(t.TextMuted).SingleLine()
							}
							ui.Spacer(c)
							if a.lastSync != "" {
								ui.Text(c, m.ShelfLastSynced(a.lastSync)).FontSize(11.5).TextColor(p.TextTertiary)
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
