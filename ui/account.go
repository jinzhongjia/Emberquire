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
	"github.com/egoist/mygo/ui"
)

// accountView renders the sync account screen: server address, email login
// via one-time code, session status and a manual sync trigger.
func (a *App) accountView(c *ui.Context) {
	t := c.Theme()
	card := func(build func()) {
		ui.Column(c).Gap(12).Padding(18).Background(t.Surface).Border(1, t.Border).Radius(14).Children(build)
	}
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Gap(16).Padding(28).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, "返回书架").Key("back-shelf").Disabled(a.busy).Clicked() {
					a.screen = "shelf"
				}
				ui.Column(c).Gap(1).Children(func() {
					ui.Text(c, "同步账号").FontSize(24).Bold()
					ui.Text(c, "本地优先：所有数据先落本机，同步在后台进行。").FontSize(13).TextColor(t.TextMuted)
				})
				ui.Spacer(c)
				if a.account != "" {
					ui.Badge(c, "已登录").Background(t.Accent).TextColor(t.AccentText)
				}
			})

			card(func() {
				ui.Text(c, "账号与同步").FontSize(16).Bold()
				if a.account != "" {
					ui.Text(c, "已登录："+a.account).FontSize(15)
				}
				ui.Row(c).Gap(12).AlignItems(ui.End).Wrap().Children(func() {
					ui.TextInput(c, &a.syncServer).Placeholder("https://sync.example.com/v1").Label("服务器").Width(340)
					ui.TextInput(c, &a.syncEmail).Placeholder("you@example.com").Label("邮箱").Width(280)
					if a.codeSent {
						ui.TextInput(c, &a.syncCode).Placeholder("6 位验证码").Label("验证码").Width(150)
					}
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					if a.account == "" {
						if ui.Button(c, "发送验证码").Key("send-code").Disabled(a.busy || strings.TrimSpace(a.syncEmail) == "").Clicked() {
							a.sendCode()
						}
						if a.codeSent && ui.PrimaryButton(c, "登录").Key("login").Disabled(a.busy || len(strings.TrimSpace(a.syncCode)) != 6).Clicked() {
							a.verifyCode()
						}
					} else {
						if ui.PrimaryButton(c, "立即同步").Key("sync-now").Disabled(a.busy).Clicked() {
							a.syncNow()
						}
						if ui.Button(c, "退出登录").Key("logout").Disabled(a.busy).Clicked() {
							a.logout()
						}
					}
					if a.e2eeChecked && a.syncKey == nil {
						ui.TextInput(c, &a.passphrase).Placeholder("加密口令").Label("口令").Width(220)
						label := "启用端到端加密"
						if a.e2eeEnabled {
							label = "解锁端到端加密"
						}
						if ui.Button(c, label).Key("e2ee").Disabled(a.busy || a.passphrase == "").Clicked() {
							a.e2ee()
						}
					}
					if a.syncKey != nil {
						ui.Badge(c, "端到端加密已启用").Background(t.Success).TextColor(t.Background)
						ui.Text(c, "书籍文件不加密").FontSize(12).TextColor(t.TextMuted)
					}
				})
				if a.account != "" && a.e2eeChecked && a.syncKey == nil {
					ui.Text(c, "首次启用端到端加密会清空服务端旧明文日志并用本机当前数据重建加密快照；启用前请先在所有设备完成同步。").FontSize(12).TextColor(t.TextMuted)
				}
				if a.account != "" {
					ui.Divider(c)
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						ui.Text(c, "设备与文件").FontSize(14).Bold()
						ui.Spacer(c)
						if ui.Button(c, "刷新设备列表").Key("devices-refresh").Disabled(a.busy).FontSize(13).Clicked() {
							a.loadDevices()
						}
						uploadLabel := "上传书籍文件：开"
						if !a.uploadBooks {
							uploadLabel = "上传书籍文件：关"
						}
						if ui.Button(c, uploadLabel).Key("toggle-upload-books").Disabled(a.busy).FontSize(13).Clicked() {
							a.toggleBookUpload()
						}
					})
					if !a.uploadBooks {
						ui.Text(c, "关闭上传后仅同步元数据、进度和笔记，不传输本地书籍文件。").FontSize(12).TextColor(t.TextMuted)
					}
					if len(a.devices) == 0 {
						ui.Text(c, "还没有加载设备列表，可点击“刷新设备列表”。").FontSize(13).TextColor(t.TextMuted)
					}
					for _, device := range a.devices {
						d := device
						label := d.Name + " · " + d.Platform
						if d.LastSeenAt > 0 {
							label += " · 最近活跃 " + time.UnixMilli(d.LastSeenAt).Local().Format("2006-01-02 15:04")
						}
						if d.Current {
							label += "（当前设备）"
						}
						ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(6, 10).Background(t.SurfaceHover).Radius(8).Children(func() {
							ui.Text(c, label).FontSize(13).Grow(1).SingleLine()
							if !d.Current && ui.Button(c, "吊销").Key("revoke-"+d.ID).Disabled(a.busy).FontSize(12).Padding(3, 8).TextColor(t.Danger).Clicked() {
								a.revokeDevice(d.ID)
							}
						})
					}
				}
			})

			card(func() {
				ui.Text(c, "AI 阅读助手（可选，密钥只保存在本机，不参与同步）").FontSize(16).Bold()
				ui.Row(c).Gap(12).AlignItems(ui.End).Wrap().Children(func() {
					ui.TextInput(c, &a.aiBase).Placeholder("https://api.openai.com/v1").Label("接口地址").Width(320)
					ui.TextInput(c, &a.aiModel).Placeholder("gpt-4o-mini").Label("对话模型").Width(200)
					ui.TextInput(c, &a.aiSummary).Placeholder("留空使用对话模型").Label("摘要模型").Width(200)
				})
				ui.Row(c).Gap(12).AlignItems(ui.End).Wrap().Children(func() {
					ui.TextInput(c, &a.aiEmbed).Placeholder("text-embedding-3-small（留空仅用当前节）").Label("向量模型").Width(320)
					ui.TextInput(c, &a.aiKey).Placeholder("sk-…").Label("API 密钥").Width(280)
					if ui.PrimaryButton(c, "保存 AI 配置").Key("ai-save").Disabled(a.busy).Clicked() {
						a.saveAIConfig()
					}
				})
			})

			if a.lastSync != "" {
				ui.Text(c, "上次同步 "+a.lastSync).FontSize(13).TextColor(t.TextMuted)
			}
			if a.status != "" {
				ui.Text(c, a.status).FontSize(13).TextColor(t.Accent)
			}
		})
	})
}
func (a *App) accountClient() *esync.Client {
	base := strings.TrimSpace(strings.TrimSuffix(a.syncServer, "/"))
	return &esync.Client{BaseURL: base, Token: a.accessToken, RefreshToken: a.refreshToken, OnTokens: a.persistTokens}
}

func (a *App) sendCode() {
	a.busy, a.status = true, "正在发送验证码…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		resp, err := a.accountClient().AuthCode(a.ctx, strings.TrimSpace(a.syncEmail))
		a.window.Update(func() {
			a.busy = false
			switch {
			case err != nil:
				a.status = "发送失败：" + err.Error()
			default:
				a.codeSent = true
				a.status = "验证码已发送，10 分钟内有效。"
				if resp.DevCode != "" {
					a.status = "开发模式验证码：" + resp.DevCode
				}
			}
		})
	}()
}

func (a *App) verifyCode() {
	a.busy, a.status = true, "正在登录…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		device, err := a.storage.DeviceID(a.ctx)
		var resp esync.VerifyResponse
		if err == nil {
			name := "桌面"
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
				a.status = "登录失败：" + err.Error()
			case tokErr != nil:
				a.status = "保存凭据失败：" + tokErr.Error()
			default:
				a.account = strings.TrimSpace(a.syncEmail)
				a.accessToken, a.refreshToken = resp.AccessToken, resp.RefreshToken
				a.codeSent, a.syncCode = false, ""
				a.client = nil
				a.devices = nil
				a.e2eeChecked, a.e2eeEnabled, a.syncKey = false, false, nil
				a.prepareSync()
				a.status = "已登录，正在准备同步…"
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
		a.status = "端到端加密已启用，请先在账号页输入口令解锁。"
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
		a.status = "读取设备标识失败：" + err.Error()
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
			a.status = "端到端加密已启用，请先在账号页输入口令解锁再同步。"
		} else {
			a.status = "尚未登录同步账号。"
		}
		return
	}
	a.busy, a.status = true, "正在同步…"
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
				a.status = "同步失败：" + err.Error()
			case uploadErr != nil:
				a.status = "书籍上传失败：" + uploadErr.Error()
			default:
				a.status = "同步完成。"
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
				return fmt.Errorf("%s：云端空间配额已满，可关闭“上传书籍文件”仅同步笔记与进度", book.Title)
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
			a.status = "已退出登录。"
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
				a.status = "读取设备列表失败：" + err.Error()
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
	a.busy, a.status = true, "正在吊销设备…"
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
				a.status = "吊销失败：" + err.Error()
				return
			}
			if devices != nil {
				a.devices = devices
			}
			a.status = "已吊销该设备的登录会话。"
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
				a.status = "保存上传设置失败：" + err.Error()
				return
			}
			a.uploadBooks = next
			if next {
				a.status = "已开启书籍文件上传。"
			} else {
				a.status = "已关闭书籍文件上传，仅同步元数据、进度与笔记。"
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
				a.status = "保存失败：" + err.Error()
				return
			}
			a.status = "AI 配置已保存。"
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
				a.status = "读取加密状态失败，暂不同步：" + err.Error()
				return
			}
			if info.E2EE == 0 && a.e2eePinned() {
				a.e2eeEnabled = false
				a.stopSync()
				a.status = "检测到服务端缺少端到端加密记录，已拒绝明文同步。"
				return
			}
			a.e2eeEnabled = info.E2EE != 0
			if a.e2eeEnabled {
				a.setE2EEPinned()
				if a.syncKey == nil {
					a.stopSync()
					a.status = "端到端加密已启用，请在账号页输入口令解锁后同步。"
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
			err = fmt.Errorf("服务端加密记录丢失或出现降级，已拒绝重新生成密钥")
		}
		if err == nil && info.E2EE != 0 {
			salt, derr := base64.StdEncoding.DecodeString(info.KDFSalt)
			if derr != nil {
				err = fmt.Errorf("损坏的密钥盐")
			} else {
				env, derr := esync.UnmarshalEnvelope(info.WrappedKey)
				if derr != nil {
					err = fmt.Errorf("损坏的密钥包")
				} else {
					master, derr := esync.UnwrapKey(esync.DeriveKEK([]byte(passphrase), salt), env)
					switch {
					case derr != nil:
						err = fmt.Errorf("口令错误或密钥包损坏")
					case subtle.ConstantTimeCompare([]byte(esync.KeyCheck(master)), []byte(info.KeyCheck)) != 1:
						err = fmt.Errorf("口令校验失败")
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
								err = fmt.Errorf("重建加密同步快照失败：%w", serr)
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
				a.status = "加密设置失败：" + err.Error()
				return
			}
			a.setE2EEPinned()
			a.syncKey = key
			a.passphrase = ""
			a.e2eeChecked, a.e2eeEnabled = true, true
			a.startSync() // restart the loop with the key
			if existingKey {
				a.status = "端到端加密已解锁，同步已恢复（仅元数据与笔记加密，书籍文件不加密）。"
			} else {
				a.status = "端到端加密已启用：此后同步的元数据与笔记加密，书籍文件不加密。"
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
