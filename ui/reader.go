package ui

import (
	"context"
	"fmt"
	"strings"

	"emberquire/internal/render"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var readerProbe func(context.Context, *mygo.WebView, *render.Session) error

func (a *App) readerView(c *ui.Context) {
	session := a.reader
	position := session.Position()
	unit := "页"
	if session.Book.Format == "epub" {
		unit = "章"
	}
	ui.Column(c).Fill().Gap(12).Padding(16).Children(func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "返回书架").Key("back").Disabled(a.busy).Clicked() {
				a.closeBook()
			}
			if len(session.TOC) > 0 {
				if ui.Button(c, "目录").Key("toc").Clicked() {
					a.toc = !a.toc
				}
			}
			ui.Text(c, session.Book.Title).FontSize(20).Bold()
			ui.Text(c, fmt.Sprintf("%d / %d %s", position+1, session.Count, unit)).TextColor(c.Theme().TextMuted)
		})
		ui.Row(c).Grow(1).Gap(12).Children(func() {
			if a.toc && len(session.TOC) > 0 {
				ui.Scroll(c).Width(240).Children(func() {
					ui.Column(c).Gap(4).Children(func() {
						for i, entry := range session.TOC {
							label := strings.Repeat("　", entry.Depth) + entry.Label
							if ui.Button(c, label).Key(fmt.Sprintf("toc-%d", i)).Disabled(a.busy).Clicked() {
								a.moveReader(entry.Index)
							}
						}
					})
				})
			}
			if a.webview != nil {
				ui.WebView(c, a.webview).Grow(1)
			}
		})
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "上一"+unit).Key("previous").Disabled(a.busy || position == 0).Clicked() {
				a.moveReader(position - 1)
			}
			if ui.PrimaryButton(c, "下一"+unit).Key("next").Disabled(a.busy || position+1 == session.Count).Clicked() {
				a.moveReader(position + 1)
			}
			ui.Text(c, a.status).TextColor(c.Theme().TextMuted)
		})
	})
}

func (a *App) openBook(id string) {
	if a.busy {
		return
	}
	a.busy, a.status = true, "正在打开书籍…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		session, err := render.Open(a.ctx, a.library, a.storage, id)
		if err == nil {
			a.active.Store(session)
		}
		a.window.Update(func() {
			if a.ctx.Err() != nil {
				return
			}
			a.busy = false
			if err != nil {
				a.status = "打开失败：" + err.Error()
				return
			}
			webview, err := a.window.NewWebView(mygo.WebViewOptions{URL: session.URL(session.Position()), Page: mygo.PageOptions{Untrusted: true}})
			if err != nil {
				a.active.Store(nil)
				a.releaseSession(session)
				a.status = "无法创建阅读视图：" + err.Error()
				return
			}
			webview.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
			webview.Page().OnDidFinishLoad(func() {
				a.jobs.Add(1)
				go func() {
					defer a.jobs.Done()
					var err error
					if readerProbe != nil {
						err = readerProbe(a.ctx, webview, session)
					}
					a.window.Update(func() {
						if a.reader != session {
							return
						}
						a.busy, a.status = false, "阅读视图已加载"
						if err != nil {
							a.status = "阅读验证失败：" + err.Error()
						}
					})
				}()
			})
			webview.Page().OnDidFailLoad(func(failure *mygo.LoadError) {
				a.window.Update(func() {
					if a.reader == session {
						a.busy = false
						a.status = fmt.Sprintf("阅读视图加载失败：%v", failure)
					}
				})
			})
			a.reader, a.webview = session, webview
			a.busy, a.status = true, "正在载入阅读视图…"
		})
	}()
}

func (a *App) moveReader(index int) {
	if a.busy || a.reader == nil {
		return
	}
	session := a.reader
	a.busy, a.status = true, "正在保存进度…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := session.Move(a.ctx, index)
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if err != nil {
				a.status = "进度保存失败：" + err.Error()
				return
			}
			if err := a.webview.Page().LoadURL(session.URL(index)); err != nil {
				a.status = "翻页失败：" + err.Error()
				return
			}
			a.busy, a.status = true, "进度已保存，正在载入…"
		})
	}()
}

func (a *App) closeBook() {
	session := a.active.Swap(nil)
	a.reader = nil
	a.toc = false
	if a.webview != nil {
		a.webview.Destroy()
		a.webview = nil
	}
	a.status = ""
	if session != nil {
		a.releaseSession(session)
	}
}

func (a *App) releaseSession(session *render.Session) {
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := session.Close()
		a.window.Update(func() {
			a.busy = false
			if a.status == "" {
				a.status = "已返回书架"
			}
			if err != nil {
				a.status = "关闭阅读视图失败：" + err.Error()
			}
		})
	}()
}
