package ui

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"emberquire/internal/ai"
	"emberquire/internal/core"
	"emberquire/internal/export"
	"emberquire/internal/render"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var readerProbe func(context.Context, *mygo.WebView, *render.Session) error

func (a *App) readerView(c *ui.Context) {
	session := a.reader
	position := session.Position()
	unit := unitFor(session.Book.Format)
	if !c.FocusTakesText() {
		c.OnShortcut(0, ui.KeyLeft, func() {
			if !a.busy && position > 0 {
				a.moveReader(position - 1)
			}
		})
		c.OnShortcut(0, ui.KeyRight, func() {
			if !a.busy && position+1 < session.Count {
				a.moveReader(position + 1)
			}
		})
		c.OnShortcut(0, ui.KeyHome, func() {
			if !a.busy && position > 0 {
				a.moveReader(0)
			}
		})
		c.OnShortcut(0, ui.KeyEnd, func() {
			if !a.busy && position+1 < session.Count {
				a.moveReader(session.Count - 1)
			}
		})
	}
	c.OnShortcut(0, ui.KeyEscape, func() {
		if !a.busy {
			a.closeBook()
		}
	})
	t := c.Theme()
	panelBtn := func(label, key, panel string) {
		var el ui.Element
		if a.panel == panel {
			el = ui.PrimaryButton(c, label)
		} else {
			el = ui.Button(c, label)
		}
		el.Key(key).Radius(9).Padding(4, 11).FontSize(13)
		if el.Clicked() {
			a.togglePanel(panel)
		}
	}
	panel := func(title string, width float32, build func()) {
		ui.Column(c).Width(width).FillHeight().Gap(8).Padding(12).Background(t.Surface).Border(1, t.Border).Radius(12).Children(func() {
			ui.Text(c, title).FontSize(13).Bold().TextColor(t.TextMuted)
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).Gap(6).Children(build)
			})
		})
	}
	ui.Column(c).Fill().Gap(10).Padding(14).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "返回书架").Key("back").Disabled(a.busy).Clicked() {
				a.closeBook()
			}
			ui.Column(c).Gap(0).Children(func() {
				ui.Text(c, session.Book.Title).FontSize(18).Bold().SingleLine()
				ui.Text(c, fmt.Sprintf("%d / %d %s", position+1, session.Count, unit)).FontSize(12).TextColor(t.TextMuted)
			})
			ui.Spacer(c)
			if len(session.TOC) > 0 {
				panelBtn("目录", "toc", "toc")
			}
			panelBtn("书签", "marks", "marks")
			panelBtn("笔记", "notes", "notes")
			panelBtn("问 AI", "ai", "ai")
			more := ui.PopoverMenuButton(c, "更多", func(m *ui.Menu) {
				if m.Item("书内搜索").Chosen() {
					a.togglePanel("find")
				}
				if m.Item("收藏本" + unit).Disabled(a.busy).Chosen() {
					a.addBookmark()
				}
				if m.Item("导出笔记").Disabled(a.busy).Chosen() {
					a.exportNotes()
				}
			})
			more.FontSize(13)
		})
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Gap(12).Children(func() {
			switch a.panel {
			case "toc":
				if len(session.TOC) > 0 {
					panel("目录", 260, func() {
						for i, entry := range session.TOC {
							label := strings.Repeat("　", entry.Depth) + entry.Label
							if ui.Button(c, label).Key(fmt.Sprintf("toc-%d", i)).Disabled(a.busy).WidthPercent(100).Justify(ui.Start).Clicked() {
								a.moveReader(entry.Index)
							}
						}
					})
				}
			case "marks":
				panel("书签", 260, func() {
					if len(a.marks) == 0 {
						ui.Text(c, "还没有书签").TextColor(t.TextMuted)
					}
					for _, mark := range a.marks {
						if ui.Button(c, mark.Label).Key("mark-" + mark.ID).Disabled(a.busy).WidthPercent(100).Justify(ui.Start).Clicked() {
							a.moveReader(markIndex(mark.Locator))
						}
						if a.editMark == mark.ID {
							ui.TextInput(c, &a.markDraft).Placeholder("书签名称")
							ui.Row(c).Gap(4).Children(func() {
								if ui.PrimaryButton(c, "存名").Key("rensave-" + mark.ID).Disabled(a.busy || a.markDraft == "").Clicked() {
									a.renameBookmark(mark.ID)
								}
								if ui.Button(c, "算了").Key("rencancel-" + mark.ID).Clicked() {
									a.editMark = ""
								}
							})
						} else if ui.Button(c, "改名 "+mark.Label).Key("rename-"+mark.ID).Disabled(a.busy).FontSize(12).Padding(3, 8).Clicked() {
							a.editMark, a.markDraft = mark.ID, mark.Label
						}
						if ui.Button(c, "删除 "+mark.Label).Key("unmark-"+mark.ID).Disabled(a.busy).FontSize(12).Padding(3, 8).Clicked() {
							a.deleteBookmark(mark.ID)
						}
					}
				})
			case "find":
				panel("书内搜索", 300, func() {
					ui.TextInput(c, &a.bookQuery).Placeholder("搜索本书内容").Label("书内搜索")
					if ui.PrimaryButton(c, "搜索本书").Key("find-go").Disabled(a.busy || a.bookSearch || strings.TrimSpace(a.bookQuery) == "").Clicked() {
						a.searchBook()
					}
					if a.bookSearch {
						ui.Text(c, "正在搜索…").TextColor(t.TextMuted)
					}
					for i, hit := range a.bookHits {
						if ui.Button(c, hit.Snippet).Key(fmt.Sprintf("find-%d", i)).Disabled(a.busy).WidthPercent(100).Justify(ui.Start).Clicked() {
							a.moveReader(hit.Index())
						}
					}
				})
			case "ai":
				panel("AI 阅读助手", 340, func() {
					if len(a.convos) > 1 {
						for _, conv := range a.convos {
							label := conv.Title
							if conv.ID == a.convID {
								label = "▸ " + label
							}
							if ui.Button(c, label).Key("conv-" + conv.ID).Disabled(a.busy || a.aiBusy).WidthPercent(100).Justify(ui.Start).Clicked() {
								a.selectChat(conv.ID)
							}
						}
					}
					ui.TextInput(c, &a.aiQuestion).Placeholder("对本" + unit + "提问…").Label("问题")
					ui.Row(c).Gap(6).Children(func() {
						if ui.PrimaryButton(c, "提问").Key("ai-ask").Disabled(a.busy || a.aiBusy || strings.TrimSpace(a.aiQuestion) == "").Clicked() {
							a.askAI()
						}
						if ui.Button(c, "总结本"+unit).Key("ai-summary").Disabled(a.busy || a.aiBusy).Clicked() {
							a.summarizeSection()
						}
					})
					ui.Row(c).Gap(6).Children(func() {
						if ui.Button(c, "摘要成笔记").Key("ai-note").Disabled(a.busy || a.aiBusy).Clicked() {
							a.summarizeToNote()
						}
						if ui.Button(c, "新会话").Key("ai-new").Disabled(a.busy || a.aiBusy).Clicked() {
							a.newChat()
						}
					})
					if a.aiBusy {
						ui.Text(c, "AI 正在思考…").TextColor(t.TextMuted)
					}
					for _, msg := range a.chat {
						name := "我"
						if msg.Role == "assistant" {
							name = "AI"
						}
						ui.Text(c, name+"："+msg.Content).FontSize(13)
						if msg.Role == "assistant" && len(msg.Citations) > 0 {
							for i, cite := range msg.Citations {
								label := cite.Title
								if label == "" {
									label = "节选 " + cite.ChunkID
								}
								if ui.Button(c, "引用："+label).Key(fmt.Sprintf("cite-%s-%d", msg.ID, i)).Disabled(a.busy).FontSize(12).Padding(3, 8).Clicked() {
									if index, convErr := strconv.Atoi(cite.ChunkID); convErr == nil {
										a.moveReader(index)
									}
								}
							}
						}
					}
					if a.aiLive != "" {
						ui.Text(c, "AI："+a.aiLive).TextColor(t.Accent).FontSize(13)
					}
					if len(a.chat) == 0 && !a.aiBusy {
						ui.Text(c, "基于当前章节内容提问，对话会随同步保存。").TextColor(t.TextMuted).FontSize(13)
					}
				})
			case "notes":
				panel("笔记", 300, func() {
					aiNotes := 0
					for _, note := range a.notes {
						if note.Source == "ai" {
							aiNotes++
						}
					}
					if aiNotes > 0 {
						label := "隐藏 AI 笔记"
						if a.hideAINotes {
							label = "显示 AI 笔记（已隐藏 " + strconv.Itoa(aiNotes) + "）"
						}
						if ui.Button(c, label).Key("toggle-ai-notes").FontSize(12).Padding(3, 8).Clicked() {
							a.hideAINotes = !a.hideAINotes
						}
					}
					ui.TextInput(c, &a.draftNote).Placeholder("写点什么…").Label("笔记")
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						if ui.Button(c, "颜色:"+noteColorName(a.noteColor)).Key("note-color").FontSize(13).Padding(4, 8).Clicked() {
							a.noteColor = nextNoteColor(a.noteColor)
						}
						saveLabel := "保存到本" + unit
						if a.editNoteID != "" {
							saveLabel = "更新笔记"
						}
						if ui.PrimaryButton(c, saveLabel).Key("save-note").Disabled(a.busy).Clicked() {
							a.addNote()
						}
						if a.editNoteID != "" && ui.Button(c, "取消").Key("note-cancel").Clicked() {
							a.editNoteID, a.draftNote, a.noteColor = "", "", ""
						}
					})
					visible := 0
					for _, note := range a.notes {
						if note.Source == "ai" && a.hideAINotes {
							continue
						}
						visible++
					}
					if visible == 0 {
						if len(a.notes) > 0 && a.hideAINotes {
							ui.Text(c, "AI 笔记已隐藏").TextColor(t.TextMuted)
						} else {
							ui.Text(c, "还没有笔记").TextColor(t.TextMuted)
						}
					}
					for _, note := range a.notes {
						if note.Source == "ai" && a.hideAINotes {
							continue
						}
						title := note.Note
						if title == "" {
							title = note.Text
						}
						title = noteSummaryTitle(title, 36)
						if note.Source == "ai" {
							title = "AI · " + title
						}
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "●").TextColor(noteUIColor(note.Color)).Width(16)
							if ui.Button(c, title).Key("note-"+note.ID).Disabled(a.busy).Grow(1).FontSize(12).Padding(3, 8).Justify(ui.Start).Clicked() {
								a.moveReader(markIndex(note.Locator))
							}
							if ui.Button(c, "改").Key("ednote-"+note.ID).Disabled(a.busy).FontSize(12).Padding(3, 8).Clicked() {
								a.editNoteID, a.draftNote, a.noteColor = note.ID, note.Note, note.Color
							}
							if ui.Button(c, "删").Key("unnote-"+note.ID).Disabled(a.busy).FontSize(12).Padding(3, 8).Clicked() {
								a.deleteNote(note.ID)
							}
						})
					}
				})
			}
			if a.webview != nil {
				ui.Column(c).Grow(1).Clip().Radius(12).Children(func() {
					ui.WebView(c, a.webview).Grow(1)
				})
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 12).Background(t.Surface).Border(1, t.Border).Radius(12).Children(func() {
			if a.sliderFor != position {
				a.sliderFor, a.sliderPos = position, float64(position)
			}
			if session.Count > 1 && ui.Slider(c, &a.sliderPos, 0, float64(session.Count-1)).Width(130).Changed() {
				a.moveReader(int(a.sliderPos + 0.5))
			}
			if ui.Button(c, "上一"+unit).Key("previous").Disabled(a.busy || position == 0).FontSize(13).Padding(4, 10).Clicked() {
				a.moveReader(position - 1)
			}
			if ui.PrimaryButton(c, "下一"+unit).Key("next").Disabled(a.busy || position+1 == session.Count).FontSize(13).Padding(4, 12).Clicked() {
				a.moveReader(position + 1)
			}
			ui.Spacer(c)
			settings := ui.Button(c, "Aa 阅读设置").Key("settings").FontSize(13).Padding(4, 10).Radius(9).Tooltip("字号、主题与排版")
			if settings.Clicked() {
				a.settingsOpen = !a.settingsOpen
			}
			ui.PopoverBase(c, settings, &a.settingsOpen, func(panel ui.Element) {
				panel.Gap(10).Padding(14).Background(t.Surface).Border(1, t.Border).Radius(12).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.18))
				panel.Children(func() {
					ui.Text(c, "阅读设置").FontSize(12).Bold().TextColor(t.TextMuted)
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "字号").FontSize(12).TextColor(t.TextMuted)
						if ui.Button(c, "A−").Key("font-down").Disabled(a.busy || a.scale <= 0.6).FontSize(13).Padding(4, 9).Clicked() {
							a.changeStyle(a.scale-0.1, a.theme, a.font, a.leading, a.vertical)
						}
						if ui.Button(c, "A+").Key("font-up").Disabled(a.busy || a.scale >= 2).FontSize(13).Padding(4, 9).Clicked() {
							a.changeStyle(a.scale+0.1, a.theme, a.font, a.leading, a.vertical)
						}
					})
					if session.Book.Format != "pdf" && session.Book.Format != "cbz" && session.Book.Format != "cbr" {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
							if ui.Button(c, "主题:"+themeName(a.theme)).Key("theme").FontSize(13).Padding(4, 9).Clicked() {
								a.changeStyle(a.scale, nextTheme(a.theme), a.font, a.leading, a.vertical)
							}
							if ui.Button(c, "字体:"+fontName(a.font)).Key("font").FontSize(13).Padding(4, 9).Clicked() {
								a.changeStyle(a.scale, a.theme, nextFont(a.font), a.leading, a.vertical)
							}
							if ui.Button(c, "行距:"+leadingName(a.leading)).Key("leading").FontSize(13).Padding(4, 9).Clicked() {
								a.changeStyle(a.scale, a.theme, a.font, nextLeading(a.leading), a.vertical)
							}
							if ui.Button(c, "排向:"+vertName(a.vertical)).Key("vertical").FontSize(13).Padding(4, 9).Clicked() {
								a.changeStyle(a.scale, a.theme, a.font, a.leading, !a.vertical)
							}
						})
					}
				})
			})
			if a.status != "" {
				ui.Text(c, a.status).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		})
	})
}

func (a *App) openBook(id string) { a.openBookAt(id, -1) }

func (a *App) openBookAt(id string, index int) {
	if a.busy {
		return
	}
	a.busy, a.status = true, "正在打开书籍…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		if book, bookErr := a.storage.Book(a.ctx, id); bookErr == nil && book.Path == "" {
			a.window.Update(func() {
				if a.ctx.Err() == nil {
					a.status = "正在从云端下载《" + book.Title + "》…"
				}
			})
			if err := a.library.Download(a.ctx, a.syncClient(), id); err != nil {
				a.window.Update(func() {
					if a.ctx.Err() == nil {
						a.busy = false
						a.status = "下载失败：" + err.Error()
					}
				})
				return
			}
			a.markBookUploaded(book.Hash)
		}
		session, err := render.Open(a.ctx, a.library, a.storage, id)
		if err == nil && index >= 0 {
			err = session.Move(a.ctx, min(index, session.Count-1))
		}
		var marks []core.Bookmark
		var notes []core.Annotation
		var convID string
		var chat []core.Message
		var convs []core.Conversation
		if err == nil {
			a.active.Store(session)
			if list, markErr := a.storage.Bookmarks(a.ctx, id); markErr == nil {
				marks = list
			}
			if list, noteErr := a.storage.Annotations(a.ctx, id); noteErr == nil {
				notes = list
			}
			if list, convErr := a.storage.Conversations(a.ctx, id); convErr == nil {
				convs = list
				if len(convs) > 0 {
					convID = convs[0].ID
					if list, msgErr := a.storage.Messages(a.ctx, convID); msgErr == nil {
						chat = list
					}
				}
			}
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
			a.marks = marks
			a.notes = notes
			a.convID, a.chat, a.convos = convID, chat, convs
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
		if err == nil {
			a.kickSync()
		}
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

func (a *App) togglePanel(name string) {
	if a.panel == name {
		a.panel = ""
	} else {
		a.panel = name
	}
}

func markIndex(loc core.Locator) int {
	if loc.Kind == "pdf" {
		return loc.Page
	}
	return loc.SpineIndex
}

func unitFor(format string) string {
	switch format {
	case "pdf", "cbz", "cbr":
		return "页"
	case "txt", "mobi":
		return "节"
	}
	return "章"
}

func (a *App) addBookmark() {
	session := a.reader
	if a.busy || session == nil {
		return
	}
	position := session.Position()
	unit := unitFor(session.Book.Format)
	label := fmt.Sprintf("第 %d %s", position+1, unit)
	loc := session.Locator()
	a.busy, a.status = true, "正在保存书签…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		_, err := a.storage.AddBookmark(a.ctx, session.Book.ID, loc, label)
		if err == nil {
			a.kickSync()
		}
		marks, loadErr := a.storage.Bookmarks(a.ctx, session.Book.ID)
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if err != nil {
				a.status = "书签保存失败：" + err.Error()
				return
			}
			if loadErr == nil {
				a.marks = marks
			}
			a.panel = "marks"
			a.status = "已收藏" + label
		})
	}()
}

func (a *App) deleteBookmark(id string) {
	session := a.reader
	if a.busy || session == nil {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.DeleteBookmark(a.ctx, id)
		if err == nil {
			a.kickSync()
		}
		marks, loadErr := a.storage.Bookmarks(a.ctx, session.Book.ID)
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if err != nil {
				a.status = "书签删除失败：" + err.Error()
				return
			}
			if loadErr == nil {
				a.marks = marks
			}
		})
	}()
}

func (a *App) searchBook() {
	session := a.reader
	query := strings.TrimSpace(a.bookQuery)
	if a.bookSearch || session == nil || query == "" {
		return
	}
	a.busy, a.bookSearch = true, true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		hits, err := a.storage.Search(a.ctx, query)
		filtered := make([]core.SearchHit, 0, len(hits))
		for _, hit := range hits {
			if hit.Book.ID == session.Book.ID {
				filtered = append(filtered, hit)
			}
		}
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy, a.bookSearch = false, false
			if err != nil {
				a.status = "搜索失败：" + err.Error()
				return
			}
			a.bookHits = filtered
			a.status = fmt.Sprintf("本书内 %d 处命中", len(filtered))
		})
	}()
}

func (a *App) askAI() {
	question := strings.TrimSpace(a.aiQuestion)
	if question == "" {
		return
	}
	title := question
	if len([]rune(title)) > 24 {
		title = string([]rune(title)[:24]) + "…"
	}
	a.askAIWith(question, title, false, true)
}

// summarizeSection asks the assistant to summarize the current section.
func (a *App) summarizeSection() {
	session := a.reader
	if session == nil {
		return
	}
	unit := unitFor(session.Book.Format)
	a.askAIWith("请总结本"+unit+"的主要内容，列出要点和关键术语。", "总结本"+unit, true, false)
}

// summarizeToNote asks the model for a structured section summary and
// saves it as an AI-sourced note anchored to the current section.
func (a *App) summarizeToNote() {
	session := a.reader
	if session == nil || a.aiBusy {
		return
	}
	cfg := ai.Config{BaseURL: a.aiBase, Model: a.aiModel, SummaryModel: a.aiSummary, APIKey: a.aiKey, EmbedModel: a.aiEmbed}
	chunkID := strconv.Itoa(session.Position())
	a.busy, a.aiBusy = true, true
	a.status = "AI 正在生成摘要笔记…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		contextText, _ := a.currentSectionContext(session.Book.ID, chunkID)
		var err error
		var summary ai.SectionSummary
		if strings.TrimSpace(contextText) == "" {
			err = fmt.Errorf("当前节没有可总结的文本")
		} else {
			summary, err = cfg.Summarize(a.ctx, contextText)
		}
		var notes []core.Annotation
		if err == nil {
			ann := core.Annotation{
				BookID:  session.Book.ID,
				Locator: session.Locator(),
				Color:   "blue",
				Note:    summary.Markdown(),
				Source:  "ai",
			}
			_, err = a.storage.UpsertAnnotation(a.ctx, ann)
			if err == nil {
				a.kickSync()
				notes, err = a.storage.Annotations(a.ctx, session.Book.ID)
			}
		}
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy, a.aiBusy = false, false
			if err != nil {
				a.status = "AI 摘要失败：" + err.Error()
				return
			}
			if notes != nil {
				a.notes = notes
			}
			a.panel = "notes"
			a.status = "AI 摘要已保存为笔记"
		})
	}()
}

// noteSummaryTitle flattens a note into a short single-line label.
func noteSummaryTitle(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "（无内容）"
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

func (a *App) askAIWith(question, title string, currentOnly, clearDraft bool) {
	session := a.reader
	if session == nil || question == "" || a.aiBusy {
		return
	}
	cfg := ai.Config{BaseURL: a.aiBase, Model: a.aiModel, APIKey: a.aiKey, EmbedModel: a.aiEmbed}
	if currentOnly && strings.TrimSpace(a.aiSummary) != "" {
		cfg.Model = strings.TrimSpace(a.aiSummary)
	}
	chunkID := strconv.Itoa(session.Position())
	a.busy, a.aiBusy = true, true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		var contextText string
		var citations []core.Citation
		if currentOnly {
			contextText, citations = a.currentSectionContext(session.Book.ID, chunkID)
		} else {
			contextText, citations = a.retrieveContext(session.Book.ID, chunkID, question, cfg)
		}
		var err error
		convID := a.convID
		if convID == "" {
			var conv core.Conversation
			if conv, err = a.storage.CreateConversation(a.ctx, session.Book.ID, title); err == nil {
				convID = conv.ID
			}
		}
		var history []ai.Turn
		if err == nil {
			msgs, _ := a.storage.Messages(a.ctx, convID)
			for _, msg := range msgs {
				history = append(history, ai.Turn{Role: msg.Role, Content: msg.Content})
			}
			_, err = a.storage.AddMessage(a.ctx, core.Message{ConversationID: convID, Role: "user", Content: question})
		}
		var answer string
		if err == nil {
			if len(history) > 0 {
				contextText = "" // only the first turn carries book context
			}
			history = append(history, ai.Turn{Role: "user", Content: question})
			var lastPush time.Time
			answer, err = cfg.ChatStream(a.ctx, contextText, history, func(token string) {
				if time.Since(lastPush) < 80*time.Millisecond {
					a.streamMu.Lock()
					a.streamText += token
					a.streamMu.Unlock()
					return
				}
				lastPush = time.Now()
				a.streamMu.Lock()
				a.streamText += token
				text := a.streamText
				a.streamMu.Unlock()
				a.window.Update(func() {
					if a.ctx.Err() != nil || a.reader != session {
						return
					}
					a.aiLive = text
				})
			})
		}
		if err == nil {
			_, err = a.storage.AddMessage(a.ctx, core.Message{ConversationID: convID, Role: "assistant", Content: answer, Citations: citations})
		}
		if err == nil {
			a.kickSync()
		}
		chat, _ := a.storage.Messages(a.ctx, convID)
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy, a.aiBusy = false, false
			a.aiLive = ""
			a.streamMu.Lock()
			a.streamText = ""
			a.streamMu.Unlock()
			if err != nil {
				a.status = "AI 提问失败：" + err.Error()
				return
			}
			a.convID, a.chat = convID, chat
			if len(a.convos) == 0 {
				a.convos = []core.Conversation{{ID: convID}}
			}
			if clearDraft {
				a.aiQuestion = ""
			}
			a.status = "AI 已回答"
		})
	}()
}

// retrieveContext picks the book context for an AI question and the
// sections it came from: with an embedding model it indexes every section
// once, then returns the top-4 sections similar to the question; otherwise
// the current section.
func (a *App) currentSectionContext(bookID, chunkID string) (string, []core.Citation) {
	paths, _ := a.storage.SectionPaths(a.ctx, bookID)
	current, _ := a.storage.SectionText(a.ctx, bookID, chunkID)
	if strings.TrimSpace(current) == "" {
		return current, nil
	}
	return current, []core.Citation{{ChunkID: chunkID, Title: strings.TrimSpace(paths[chunkID])}}
}

func (a *App) retrieveContext(bookID, chunkID, question string, cfg ai.Config) (string, []core.Citation) {
	paths, _ := a.storage.SectionPaths(a.ctx, bookID)
	current, _ := a.storage.SectionText(a.ctx, bookID, chunkID)
	currentCitation := func() []core.Citation {
		if strings.TrimSpace(current) == "" {
			return nil
		}
		return []core.Citation{{ChunkID: chunkID, Title: strings.TrimSpace(paths[chunkID])}}
	}
	if cfg.EmbedModel == "" {
		return current, currentCitation()
	}
	vectors, err := a.storage.EmbeddingsFor(a.ctx, bookID, cfg.EmbedModel)
	if err != nil {
		return current, currentCitation()
	}
	chunks, _ := a.storage.ChunkIDs(a.ctx, bookID)
	var missing []string
	for _, id := range chunks {
		if _, ok := vectors[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		a.window.Update(func() {
			if a.ctx.Err() == nil {
				a.status = fmt.Sprintf("正在建立向量索引（%d 节）…", len(missing))
			}
		})
		for start := 0; start < len(missing); start += 32 {
			batch := missing[start:min(start+32, len(missing))]
			texts := make([]string, 0, len(batch))
			for _, id := range batch {
				text, terr := a.storage.SectionText(a.ctx, bookID, id)
				if terr != nil || text == "" {
					continue
				}
				texts = append(texts, text[:min(len(text), 4000)])
			}
			if len(texts) == 0 {
				break
			}
			vecs, verr := cfg.Embed(a.ctx, texts)
			if verr != nil {
				return current, currentCitation()
			}
			j := 0
			for _, id := range batch {
				text, terr := a.storage.SectionText(a.ctx, bookID, id)
				if terr != nil || text == "" {
					continue
				}
				if j < len(vecs) && len(vecs[j]) > 0 {
					_ = a.storage.SaveEmbedding(a.ctx, bookID, id, cfg.EmbedModel, vecs[j])
				}
				j++
			}
		}
		vectors, _ = a.storage.EmbeddingsFor(a.ctx, bookID, cfg.EmbedModel)
	}
	qvec, err := cfg.Embed(a.ctx, []string{question})
	if err != nil || len(qvec) == 0 {
		return current, currentCitation()
	}
	var b strings.Builder
	var citations []core.Citation
	for _, id := range ai.TopK(qvec[0], vectors, 4) {
		text, terr := a.storage.SectionText(a.ctx, bookID, id)
		if terr != nil || text == "" {
			continue
		}
		title := strings.TrimSpace(paths[id])
		label := fmt.Sprintf("节选 %d", len(citations)+1)
		if title != "" {
			label += " · " + title
		}
		fmt.Fprintf(&b, "—— %s ——\n%s\n\n", label, text)
		citations = append(citations, core.Citation{ChunkID: id, Title: title})
	}
	if b.Len() == 0 {
		return current, currentCitation()
	}
	return b.String(), citations
}

func (a *App) addNote() {
	session := a.reader
	if a.busy || session == nil {
		return
	}
	ann := core.Annotation{
		BookID:  session.Book.ID,
		Locator: session.Locator(),
		Color:   a.noteColor,
		Note:    strings.TrimSpace(a.draftNote),
	}
	if a.editNoteID != "" {
		for _, existing := range a.notes {
			if existing.ID == a.editNoteID {
				ann = existing
				ann.Color, ann.Note = a.noteColor, strings.TrimSpace(a.draftNote)
				break
			}
		}
	}
	a.busy, a.status = true, "正在保存笔记…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		_, err := a.storage.UpsertAnnotation(a.ctx, ann)
		if err == nil {
			a.kickSync()
		}
		notes, loadErr := a.storage.Annotations(a.ctx, session.Book.ID)
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if err != nil {
				a.status = "笔记保存失败：" + err.Error()
				return
			}
			if loadErr == nil {
				a.notes = notes
			}
			a.draftNote, a.editNoteID = "", ""
			a.status = "笔记已保存"
		})
	}()
}

func (a *App) deleteNote(id string) {
	session := a.reader
	if a.busy || session == nil {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.DeleteAnnotation(a.ctx, id)
		if err == nil {
			a.kickSync()
		}
		notes, loadErr := a.storage.Annotations(a.ctx, session.Book.ID)
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if err != nil {
				a.status = "笔记删除失败：" + err.Error()
				return
			}
			if loadErr == nil {
				a.notes = notes
			}
		})
	}()
}

func (a *App) exportNotes() {
	session := a.reader
	if session == nil {
		return
	}
	name := session.Book.Title + ".md"
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{DefaultPath: name})
	if err != nil || path == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		data, err := export.Notes(a.ctx, a.storage, session.Book)
		if err == nil {
			err = os.WriteFile(path, []byte(data), 0o600)
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = "导出失败：" + err.Error()
				return
			}
			a.status = "已导出到 " + path
		})
	}()
}

var noteColors = []string{"", "yellow", "green", "blue", "pink"}

func nextNoteColor(color string) string {
	for i, name := range noteColors {
		if name == color {
			return noteColors[(i+1)%len(noteColors)]
		}
	}
	return "yellow"
}

func noteColorName(color string) string {
	switch color {
	case "green":
		return "绿"
	case "blue":
		return "蓝"
	case "pink":
		return "粉"
	}
	return "黄"
}

func noteUIColor(color string) ui.Color {
	switch color {
	case "green":
		return ui.Hex("#4caf50")
	case "blue":
		return ui.Hex("#42a5f5")
	case "pink":
		return ui.Hex("#ec407a")
	}
	return ui.Hex("#ffb300")
}

var themeOrder = []string{"", "light", "dark", "sepia", "eink"}

func themeName(theme string) string {
	switch theme {
	case "light":
		return "浅色"
	case "dark":
		return "深色"
	case "sepia":
		return "沙色"
	case "eink":
		return "墨水屏"
	}
	return "自动"
}

func nextTheme(theme string) string {
	for i, name := range themeOrder {
		if name == theme {
			return themeOrder[(i+1)%len(themeOrder)]
		}
	}
	return ""
}

var fontOrder = []string{"serif", "sans", "kai", "mono"}

func fontName(font string) string {
	switch font {
	case "sans":
		return "黑体"
	case "kai":
		return "楷体"
	case "mono":
		return "等宽"
	}
	return "宋体"
}

func nextFont(font string) string {
	for i, name := range fontOrder {
		if name == font {
			return fontOrder[(i+1)%len(fontOrder)]
		}
	}
	return "serif"
}

var leadingOrder = []float64{0, 1.5, 2.3}

func leadingName(leading float64) string {
	switch {
	case leading <= 1.6 && leading > 0:
		return "紧凑"
	case leading >= 2.2:
		return "宽松"
	}
	return "标准"
}

func nextLeading(leading float64) float64 {
	for i, value := range leadingOrder {
		if leadingName(value) == leadingName(leading) {
			return leadingOrder[(i+1)%len(leadingOrder)]
		}
	}
	return 0
}

func (a *App) changeStyle(scale float64, theme, font string, leading float64, vertical bool) {
	a.scale = max(0.6, min(scale, 2))
	a.theme = theme
	a.font = font
	a.leading = leading
	a.vertical = vertical
	a.styleN++
	css := render.ReaderCSS(a.scale, a.theme, a.font, a.leading, a.vertical)
	if a.reader != nil {
		a.reader.SetCSS(css)
		a.reader.SetZoom(a.scale)
		if a.webview != nil {
			url := fmt.Sprintf("%s?v=%d", a.reader.URL(a.reader.Position()), a.styleN)
			_ = a.webview.Page().LoadURL(url)
		}
	}
	scale, theme, font, leading = a.scale, a.theme, a.font, a.leading
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.font_scale", strconv.FormatFloat(scale, 'g', -1, 64))
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.theme", theme)
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.font", font)
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.line_height", strconv.FormatFloat(leading, 'g', -1, 64))
		v := "0"
		if a.vertical {
			v = "1"
		}
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.vertical", v)
		a.kickSync()
	}()
}

func (a *App) closeBook() {
	session := a.active.Swap(nil)
	a.reader = nil
	a.panel = ""
	a.sliderFor, a.sliderPos = -1, 0
	a.marks = nil
	a.notes = nil
	a.draftNote, a.noteColor, a.editNoteID = "", "", ""
	a.bookQuery, a.bookHits, a.bookSearch = "", nil, false
	a.convID, a.chat, a.aiQuestion, a.aiBusy = "", nil, "", false
	a.refreshShelfData()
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

// renameBookmark persists a custom bookmark label.
func (a *App) renameBookmark(id string) {
	label := strings.TrimSpace(a.markDraft)
	if label == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.RenameBookmark(a.ctx, id, label)
		if err == nil {
			a.kickSync()
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = "改名失败：" + err.Error()
				return
			}
			for i := range a.marks {
				if a.marks[i].ID == id {
					a.marks[i].Label = label
				}
			}
			a.editMark = ""
			a.status = "书签已改名。"
		})
	}()
}

// newChat abandons the current thread and starts a fresh conversation.
func (a *App) newChat() {
	session := a.reader
	if session == nil {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		title := "新会话 " + time.Now().Format("15:04")
		conv, err := a.storage.CreateConversation(a.ctx, session.Book.ID, title)
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = "新会话失败：" + err.Error()
				return
			}
			a.convID, a.chat, a.aiLive = conv.ID, nil, ""
			a.convos = append([]core.Conversation{conv}, a.convos...)
			a.streamMu.Lock()
			a.streamText = ""
			a.streamMu.Unlock()
			a.status = "已开始新会话。"
		})
	}()
}

func vertName(v bool) string {
	if v {
		return "竖排"
	}
	return "横排"
}

// selectChat loads a different conversation thread for this book.
func (a *App) selectChat(id string) {
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		msgs, err := a.storage.Messages(a.ctx, id)
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = "载入会话失败：" + err.Error()
				return
			}
			a.convID, a.chat, a.aiLive = id, msgs, ""
			a.streamMu.Lock()
			a.streamText = ""
			a.streamMu.Unlock()
		})
	}()
}

// applySyncedStyle reloads synced reader.* settings and restyles an
// open book when another device changed them.
func (a *App) applySyncedStyle() {
	if a.reader == nil {
		return
	}
	scale, theme, font, leading, vertical := a.scale, a.theme, a.font, a.leading, a.vertical
	if v, err := a.storage.Setting(a.ctx, "reader.font_scale"); err == nil {
		if f, perr := strconv.ParseFloat(v, 64); perr == nil {
			scale = f
		}
	}
	if v, err := a.storage.Setting(a.ctx, "reader.theme"); err == nil {
		theme = v
	}
	if v, err := a.storage.Setting(a.ctx, "reader.font"); err == nil {
		font = v
	}
	if v, err := a.storage.Setting(a.ctx, "reader.line_height"); err == nil {
		if f, perr := strconv.ParseFloat(v, 64); perr == nil {
			leading = f
		}
	}
	if v, err := a.storage.Setting(a.ctx, "reader.vertical"); err == nil {
		vertical = v == "1"
	}
	if scale == a.scale && theme == a.theme && font == a.font && leading == a.leading && vertical == a.vertical {
		return
	}
	a.scale, a.theme, a.font, a.leading, a.vertical = scale, theme, font, leading, vertical
	a.styleN++
	css := render.ReaderCSS(scale, theme, font, leading, vertical)
	a.reader.SetCSS(css)
	a.reader.SetZoom(scale)
	if a.webview != nil {
		url := fmt.Sprintf("%s?v=%d", a.reader.URL(a.reader.Position()), a.styleN)
		_ = a.webview.Page().LoadURL(url)
	}
}

// deleteChat removes a conversation thread locally and via sync.
func (a *App) deleteChat(id string) {
	session := a.reader
	if session == nil {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.DeleteConversation(a.ctx, id)
		var convs []core.Conversation
		if err == nil {
			a.kickSync()
			convs, _ = a.storage.Conversations(a.ctx, session.Book.ID)
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = "删除会话失败：" + err.Error()
				return
			}
			a.convos = convs
			if a.convID == id {
				a.convID, a.chat = "", nil
				if len(convs) > 0 {
					a.convID = convs[0].ID
					a.chat, _ = a.storage.Messages(a.ctx, a.convID)
				}
			}
			a.status = "会话已删除。"
		})
	}()
}
