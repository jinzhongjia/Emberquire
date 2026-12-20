package ui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"runtime"
	"strings"

	esync "emberquire/internal/sync"
	"github.com/egoist/mygo/ui"
)

// accountView renders the sync account screen: server address, email login
// via one-time code, session status and a manual sync trigger.
func (a *App) accountView(c *ui.Context) {
	ui.Column(c).Fill().Gap(16).Padding(32).Children(func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "返回书架").Key("back-shelf").Disabled(a.busy).Clicked() {
				a.screen = "shelf"
			}
			ui.Text(c, "同步账号").FontSize(24).Bold()
		})
		ui.Text(c, "本地优先：所有数据先落本机，同步在后台进行。").TextColor(c.Theme().TextMuted)

		if a.account != "" {
			ui.Text(c, "已登录："+a.account).FontSize(18)
		}
		ui.TextInput(c, &a.syncServer).Placeholder("https://sync.example.com/v1").Label("服务器")
		ui.TextInput(c, &a.syncEmail).Placeholder("you@example.com").Label("邮箱")
		if a.codeSent {
			ui.TextInput(c, &a.syncCode).Placeholder("6 位验证码").Label("验证码")
		}
		ui.Row(c).Gap(12).Children(func() {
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
				label := "启用端到端加密"
				if a.e2eeEnabled {
					label = "解锁端到端加密"
				}
				ui.TextInput(c, &a.passphrase).Placeholder("加密口令").Label("口令")
				if ui.Button(c, label).Key("e2ee").Disabled(a.busy || a.passphrase == "").Clicked() {
					a.e2ee()
				}
			}
			if a.syncKey != nil {
				ui.Text(c, "端到端加密已启用").TextColor(c.Theme().Accent)
			}
		})
		ui.Text(c, "AI 阅读助手（可选，密钥只保存在本机，不参与同步）").Bold()
		ui.TextInput(c, &a.aiBase).Placeholder("https://api.openai.com/v1").Label("接口地址")
		ui.TextInput(c, &a.aiModel).Placeholder("gpt-4o-mini").Label("模型")
		ui.TextInput(c, &a.aiEmbed).Placeholder("text-embedding-3-small（留空仅用当前节）").Label("向量模型")
		ui.TextInput(c, &a.aiKey).Placeholder("sk-…").Label("API 密钥")
		if ui.Button(c, "保存 AI 配置").Key("ai-save").Disabled(a.busy).Clicked() {
			a.saveAIConfig()
		}
		if a.lastSync != "" {
			ui.Text(c, "上次同步 "+a.lastSync).TextColor(c.Theme().TextMuted)
		}
		if a.status != "" {
			ui.Text(c, a.status)
		}
	})
}

func (a *App) accountClient() *esync.Client {
	base := strings.TrimSpace(strings.TrimSuffix(a.syncServer, "/"))
	return &esync.Client{BaseURL: base, Token: a.accessToken}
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
				a.checkE2EE()
				a.startSync()
				a.status = "已登录，同步已在后台启动。"
			}
		})
	}()
}

// startSync (re)creates the engine and runs it in the background.
func (a *App) startSync() {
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
		a.status = "尚未登录同步账号。"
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
			a.syncKey, a.e2eeChecked, a.e2eeEnabled, a.passphrase = nil, false, false, ""
			a.status = "已退出登录。"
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
			"ai.base_url":    strings.TrimSuffix(strings.TrimSpace(a.aiBase), "/"),
			"ai.model":       strings.TrimSpace(a.aiModel),
			"ai.embed_model": strings.TrimSpace(a.aiEmbed),
			"ai.api_key":     strings.TrimSpace(a.aiKey),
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

// checkE2EE fetches the wrapped-key record to learn whether the account
// has E2EE enabled. Runs in the background.
func (a *App) checkE2EE() {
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
				a.status = "读取加密状态失败：" + err.Error()
				return
			}
			a.e2eeEnabled = info.E2EE != 0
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
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		info, err := client.GetKey(a.ctx)
		var key *esync.Key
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
					case esync.KeyCheck(master) != info.KeyCheck:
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
							key, _ = esync.NewKey(master)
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
			a.syncKey = key
			a.passphrase = ""
			a.e2eeEnabled = true
			a.startSync() // restart the loop with the key
			a.status = "端到端加密已就绪，后续同步内容对服务器不可读。"
		})
	}()
}

// loadSyncState restores persisted credentials at startup.
func (a *App) loadSyncState() {
	a.syncServer, _ = a.storage.Setting(a.ctx, "sync.base_url")
	a.account, _ = a.storage.Setting(a.ctx, "sync.account")
	a.accessToken, _ = a.storage.Setting(a.ctx, "sync.access_token")
	a.refreshToken, _ = a.storage.Setting(a.ctx, "sync.refresh_token")
	a.setLastSync()
	a.aiBase, _ = a.storage.Setting(a.ctx, "ai.base_url")
	a.aiModel, _ = a.storage.Setting(a.ctx, "ai.model")
	a.aiEmbed, _ = a.storage.Setting(a.ctx, "ai.embed_model")
	a.aiKey, _ = a.storage.Setting(a.ctx, "ai.api_key")
	if a.syncServer != "" && a.accessToken != "" {
		a.startSync()
		a.checkE2EE()
	}
}
