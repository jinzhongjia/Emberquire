package ui

import (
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
	p := paletteFor(c)
	bar := c.TitleBar()
	topBarH := max(float32(48), bar.Height)
	leftPad := max(float32(16), bar.Left+12)
	bg, fg, muted := readerPageColors(t, a.theme)
	barBg, chromeBorder, controlHover := readerChromeColors(t, a.theme)

	iconBtn := func(key string, icon *ui.SVG, label string, active, disabled bool) bool {
		btn := ui.ButtonBase(c).Key(key).Label(label).Tooltip(label).Disabled(disabled).Size(28, 28).Center().Radius(7)
		ic := muted
		switch {
		case active:
			btn.Background(t.Accent.Alpha(0.16))
			ic = t.Accent
		case btn.Pressed() && !disabled:
			btn.Background(controlHover)
			ic = fg
		case btn.Hovered() && !disabled:
			btn.Background(controlHover)
			ic = fg
		}
		btn.Children(func() {
			ui.Icon(c, icon).Size(15, 15).TextColor(ic)
		})
		return btn.Clicked()
	}

	textBtn := func(key string, icon *ui.SVG, text string, trailingIcon *ui.SVG, active, disabled bool) bool {
		btn := ui.ButtonBase(c).Key(key).Disabled(disabled).Row().AlignItems(ui.Center).Gap(4).Padding(4, 9).Radius(7)
		color := muted
		switch {
		case active:
			btn.Background(t.Accent.Alpha(0.16))
			color = t.Accent
		case btn.Pressed() && !disabled:
			btn.Background(controlHover)
			color = fg
		case btn.Hovered() && !disabled:
			btn.Background(controlHover)
			color = fg
		}
		btn.Children(func() {
			if icon != nil {
				ui.Icon(c, icon).Size(14, 14).TextColor(color)
			}
			if text != "" {
				ui.Text(c, text).FontSize(12.5).FontWeight(500).TextColor(color).SingleLine()
			}
			if trailingIcon != nil {
				ui.Icon(c, trailingIcon).Size(14, 14).TextColor(color)
			}
		})
		return btn.Clicked()
	}

	drawer := func(title string, width float32, rightBorder bool, headerExtra func(), build func()) {
		drawerBody := func() {
			ui.Column(c).Width(width).FillHeight().Shrink(0).Background(barBg).Children(func() {
				ui.Row(c).Padding(11, 14).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(fg).Grow(1).SingleLine()
					if headerExtra != nil {
						headerExtra()
					}
					if iconBtn("panel-close-"+a.panel, iconClose, "关闭面板", false, false) {
						a.panel = ""
					}
				})
				ui.Box(c).Height(1).FillWidth().Background(chromeBorder)
				ui.Scroll(c).Grow(1).Children(func() {
					ui.Column(c).Gap(6).Padding(12).Children(build)
				})
			})
		}
		if rightBorder {
			drawerBody()
			ui.Box(c).Width(1).FillHeight().Background(chromeBorder)
		} else {
			ui.Box(c).Width(1).FillHeight().Background(chromeBorder)
			drawerBody()
		}
	}

	reflowable := session.Book.Format != "pdf" && session.Book.Format != "cbz" && session.Book.Format != "cbr"

	ui.Column(c).Fill().Background(bg).Children(func() {
		// Minimalist unified top bar harmonized with the reading surface.
		var settingsAnchor ui.Element
		ui.Row(c).Height(topBarH).Shrink(0).DragWindow().Background(barBg).Padding(0, 14, 0, leftPad).Gap(6).AlignItems(ui.Center).Children(func() {
			if textBtn("back", iconBack, "书架", nil, false, a.busy) {
				a.closeBook()
			}
			ui.Box(c).Width(1).Height(16).Background(chromeBorder).Margin(0, 4)
			if len(session.TOC) > 0 {
				if iconBtn("toc", iconTOC, "目录", a.panel == "toc", false) {
					a.togglePanel("toc")
				}
			}
			if iconBtn("marks", iconBookmark, "书签", a.panel == "marks", false) {
				a.togglePanel("marks")
			}
			if iconBtn("notes", iconNote, "笔记", a.panel == "notes", false) {
				a.togglePanel("notes")
			}

			ui.Row(c).Grow(1).Center().Padding(0, 12).Children(func() {
				ui.Text(c, session.Book.Title).FontSize(13.5).FontWeight(600).TextColor(fg).SingleLine().Tooltip(session.Book.Title)
			})

			if iconBtn("find", iconSearch, "书内搜索", a.panel == "find", false) {
				a.togglePanel("find")
			}
			if textBtn("ai", iconAI, "AI", nil, a.panel == "ai", false) {
				a.togglePanel("ai")
			}
			settingsAnchor = ui.ButtonBase(c).Key("settings").Label("阅读设置").Tooltip("字号、主题与排版").Size(32, 28).Center().Radius(7)
			aaColor := muted
			switch {
			case a.settingsOpen:
				settingsAnchor.Background(t.Accent.Alpha(0.16))
				aaColor = t.Accent
			case settingsAnchor.Hovered():
				settingsAnchor.Background(controlHover)
				aaColor = fg
			}
			settingsAnchor.Children(func() {
				ui.Text(c, "Aa").FontSize(14).FontWeight(600).TextColor(aaColor)
			})
			if settingsAnchor.Clicked() {
				a.settingsOpen = !a.settingsOpen
			}
			moreBtn := ui.ButtonBase(c).Key("reader-more").Label("更多操作").Tooltip("更多操作").Size(28, 28).Center().Radius(7)
			if moreBtn.Hovered() {
				moreBtn.Background(controlHover)
			}
			moreBtn.Children(func() {
				ui.Icon(c, iconMore).Size(15, 15).TextColor(muted)
			})
			moreBtn.PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("书内搜索").Chosen() {
					a.togglePanel("find")
				}
				if m.Item("收藏本" + unit).Disabled(a.busy).Chosen() {
					a.addBookmark()
				}
				m.Separator()
				if m.Item("导出笔记").Disabled(a.busy).Chosen() {
					a.exportNotes()
				}
			}, appleMenuOpts(p))
		})
		ui.Box(c).Height(1).FillWidth().Background(chromeBorder)

		// Apple Books-style visual Aa typography popover.
		ui.PopoverBase(c, settingsAnchor, &a.settingsOpen, func(panel ui.Element) {
			styleApplePopover(panel, p)
			panel.AttachTo(settingsAnchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).MarginTop(8).Width(280).Gap(14)
			panel.Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, "字号").FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
					ui.Row(c).Background(t.Surface).Radius(10).Padding(3).AlignItems(ui.Center).Children(func() {
						dec := ui.ButtonBase(c).Key("font-down").Disabled(a.busy || a.scale <= 0.6).Grow(1).Center().Padding(6, 0).Radius(7)
						if dec.Hovered() && !a.busy && a.scale > 0.6 {
							dec.Background(t.SurfaceHover)
						}
						dec.Children(func() {
							ui.Text(c, "A−").FontSize(13).FontWeight(600).TextColor(t.Text)
						})
						if dec.Clicked() {
							a.changeStyle(a.scale-0.1, a.theme, a.font, a.leading, a.vertical)
						}
						ui.Textf(c, "%.0f%%", a.scale*100).FontSize(12).TextColor(t.TextMuted).Width(46).TextAlign(ui.Center)
						inc := ui.ButtonBase(c).Key("font-up").Disabled(a.busy || a.scale >= 2).Grow(1).Center().Padding(6, 0).Radius(7)
						if inc.Hovered() && !a.busy && a.scale < 2 {
							inc.Background(t.SurfaceHover)
						}
						inc.Children(func() {
							ui.Text(c, "A+").FontSize(15).FontWeight(600).TextColor(t.Text)
						})
						if inc.Clicked() {
							a.changeStyle(a.scale+0.1, a.theme, a.font, a.leading, a.vertical)
						}
					})
				})

				if reflowable {
					ui.Column(c).Gap(6).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "外观").FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
							ui.Spacer(c)
							ui.Text(c, "主题:"+themeName(a.theme)).FontSize(11.5).TextColor(t.TextMuted)
						})
						swatches := []struct {
							id, tip string
							bg, fg  ui.Color
						}{
							{"", "自动", t.Background, t.Text},
							{"light", "浅色", ui.Hex("#fcfcfb"), ui.Hex("#1d1d1f")},
							{"sepia", "沙色", ui.Hex("#f7f1e3"), ui.Hex("#3d3226")},
							{"dark", "深色", ui.Hex("#141416"), ui.Hex("#dcdce0")},
							{"eink", "墨水屏", ui.Hex("#ffffff"), ui.Hex("#000000")},
						}
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							for _, sw := range swatches {
								s := sw
								active := a.theme == s.id
								border := p.PopoverBorder
								bw := float32(1)
								if active {
									border = t.Accent
									bw = 2
								}
								el := ui.ButtonBase(c).Key("theme-"+s.id).Tooltip(s.tip).Label(s.tip).Grow(1).Height(34).Center().Background(s.bg).Border(bw, border).Radius(8)
								el.Children(func() {
									ui.Text(c, "Aa").FontSize(12.5).FontWeight(600).TextColor(s.fg)
								})
								if el.Clicked() {
									a.changeStyle(a.scale, s.id, a.font, a.leading, a.vertical)
								}
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, "字体").FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).Gap(6).Children(func() {
							for _, f := range []struct{ id, label string }{
								{"serif", "宋体"}, {"sans", "黑体"}, {"kai", "楷体"}, {"mono", "等宽"},
							} {
								item := f
								active := a.font == item.id || (a.font == "" && item.id == "serif")
								bgCol := t.Surface
								fgCol := t.Text
								borderCol := ui.Transparent
								if active {
									bgCol = t.Accent.Alpha(0.14)
									fgCol = t.Accent
									borderCol = t.Accent
								}
								el := ui.ButtonBase(c).Key("font-"+item.id).Grow(1).Center().Padding(6, 0).Background(bgCol).Border(1, borderCol).Radius(8)
								el.Children(func() {
									ui.Text(c, item.label).Font(nativeFontFamily(item.id)).FontSize(12.5).FontWeight(500).TextColor(fgCol)
								})
								if el.Clicked() {
									a.changeStyle(a.scale, a.theme, item.id, a.leading, a.vertical)
								}
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, "行距").FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).Background(t.Surface).Radius(8).Padding(3).Gap(2).Children(func() {
							for _, opt := range []struct {
								value float64
								label string
							}{
								{1.5, "紧凑"}, {0, "标准"}, {2.3, "宽松"},
							} {
								o := opt
								active := leadingName(a.leading) == o.label
								bgCol := ui.Transparent
								fgCol := t.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = t.Text
								}
								el := ui.ButtonBase(c).Key("leading-"+o.label).Grow(1).Center().Padding(5, 0).Background(bgCol).Radius(6)
								if active {
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(c, o.label).FontSize(12).FontWeight(500).TextColor(fgCol)
								})
								if el.Clicked() {
									a.changeStyle(a.scale, a.theme, a.font, o.value, a.vertical)
								}
							}
						})
					})
				}
			})
		})

		// Main reading workspace: left drawer | edge-to-edge page | right AI drawer.
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			switch a.panel {
			case "toc":
				if len(session.TOC) > 0 {
					drawer("目录", 268, true, nil, func() {
						for i, entry := range session.TOC {
							e := entry
							active := e.Index == position
							label := strings.Repeat("　", e.Depth) + e.Label
							btn := ui.ButtonBase(c).Key(fmt.Sprintf("toc-%d", i)).Disabled(a.busy).WidthPercent(100).Row().AlignItems(ui.Center).Padding(7, 10).Radius(7)
							color := fg
							weight := 400
							switch {
							case active:
								btn.Background(t.Accent.Alpha(0.14))
								color = t.Accent
								weight = 600
							case btn.Hovered():
								btn.Background(controlHover)
							}
							btn.Children(func() {
								ui.Text(c, label).FontSize(12.5).FontWeight(weight).TextColor(color).SingleLine()
							})
							if btn.Clicked() {
								a.moveReader(e.Index)
							}
						}
					})
				}
			case "marks":
				drawer("书签", 272, true, func() {
					if iconBtn("add-mark-drawer", iconPlus, "收藏本"+unit, false, a.busy) {
						a.addBookmark()
					}
				}, func() {
					if len(a.marks) == 0 {
						ui.Text(c, "还没有书签").FontSize(12.5).TextColor(muted).Padding(8, 2)
					}
					for _, mark := range a.marks {
						m := mark
						ui.Column(c).Gap(6).Padding(8, 10).Background(bg).Border(1, chromeBorder).Radius(9).Children(func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								jump := ui.ButtonBase(c).Key("mark-" + m.ID).Disabled(a.busy).Grow(1).Row().AlignItems(ui.Center).Gap(6)
								jump.Children(func() {
									ui.Icon(c, iconBookmark).Size(12, 12).TextColor(t.Accent)
									ui.Text(c, m.Label).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
								})
								if jump.Clicked() {
									a.moveReader(markIndex(m.Locator))
								}
								if iconBtn("rename-"+m.ID, iconEdit, "改名 "+m.Label, a.editMark == m.ID, a.busy) {
									a.editMark, a.markDraft = m.ID, m.Label
								}
								if iconBtn("unmark-"+m.ID, iconTrash, "删除 "+m.Label, false, a.busy) {
									a.deleteBookmark(m.ID)
								}
							})
							if a.editMark == m.ID {
								ui.TextInput(c, &a.markDraft).Placeholder("书签名称")
								ui.Row(c).Gap(6).Justify(ui.End).Children(func() {
									if ui.Button(c, "算了").Key("rencancel-" + m.ID).FontSize(12).Padding(3, 8).Clicked() {
										a.editMark = ""
									}
									if ui.PrimaryButton(c, "存名").Key("rensave-" + m.ID).Disabled(a.busy || a.markDraft == "").FontSize(12).Padding(3, 8).Clicked() {
										a.renameBookmark(m.ID)
									}
								})
							}
						})
					}
				})
			case "find":
				drawer("书内搜索", 296, true, nil, func() {
					el := ui.SearchField(c, &a.bookQuery).Placeholder("搜索本书内容").Label("书内搜索").WidthPercent(100)
					if el.Submitted() && !a.busy && !a.bookSearch && strings.TrimSpace(a.bookQuery) != "" {
						a.searchBook()
					}
					if ui.PrimaryButton(c, "搜索本书").Key("find-go").Disabled(a.busy || a.bookSearch || strings.TrimSpace(a.bookQuery) == "").WidthPercent(100).FontSize(12.5).Padding(5, 10).Clicked() {
						a.searchBook()
					}
					if a.bookSearch {
						ui.Text(c, "正在搜索…").FontSize(12.5).TextColor(muted)
					}
					for i, hit := range a.bookHits {
						h := hit
						btn := ui.ButtonBase(c).Key(fmt.Sprintf("find-%d", i)).Disabled(a.busy).WidthPercent(100).Padding(8, 10).Background(bg).Border(1, chromeBorder).Radius(8).Row().AlignItems(ui.Start)
						if btn.Hovered() {
							btn.Background(controlHover)
						}
						btn.Children(func() {
							ui.Text(c, h.Snippet).FontSize(12).TextColor(fg).LineHeight(1.45).MaxLines(3)
						})
						if btn.Clicked() {
							a.moveReader(h.Index())
						}
					}
				})
			case "notes":
				drawer("笔记", 304, true, nil, func() {
					// Composer card at top.
					ui.Column(c).Gap(8).Padding(10).Background(bg).Border(1, chromeBorder).Radius(10).Children(func() {
						ui.TextInput(c, &a.draftNote).Placeholder("写点想法…").Label("笔记").WidthPercent(100)
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							for _, col := range []string{"yellow", "green", "blue", "pink"} {
								cname := col
								selected := a.noteColor == cname || (a.noteColor == "" && cname == "yellow")
								ring := ui.Transparent
								if selected {
									ring = fg.Alpha(0.7)
								}
								dot := ui.ButtonBase(c).Key("note-color-"+cname).Label("颜色:"+noteColorName(cname)).Tooltip(noteColorName(cname)).Size(20, 20).Center().Radius(999).Border(1.5, ring)
								dot.Children(func() {
									ui.Box(c).Size(12, 12).Radius(999).Background(noteUIColor(cname))
								})
								if dot.Clicked() {
									a.noteColor = cname
								}
							}
							ui.Spacer(c)
							if a.editNoteID != "" && ui.Button(c, "取消").Key("note-cancel").FontSize(12).Padding(3, 8).Clicked() {
								a.editNoteID, a.draftNote, a.noteColor = "", "", ""
							}
							saveLabel := "保存"
							if a.editNoteID != "" {
								saveLabel = "更新"
							}
							if ui.PrimaryButton(c, saveLabel).Key("save-note").Disabled(a.busy).FontSize(12).Padding(4, 11).Clicked() {
								a.addNote()
							}
						})
					})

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
						if ui.Button(c, label).Key("toggle-ai-notes").FontSize(11.5).Padding(3, 8).WidthPercent(100).Clicked() {
							a.hideAINotes = !a.hideAINotes
						}
					}
					visible := 0
					for _, note := range a.notes {
						if note.Source == "ai" && a.hideAINotes {
							continue
						}
						visible++
					}
					if visible == 0 {
						if len(a.notes) > 0 && a.hideAINotes {
							ui.Text(c, "AI 笔记已隐藏").FontSize(12.5).TextColor(muted).Padding(6, 2)
						} else {
							ui.Text(c, "还没有笔记").FontSize(12.5).TextColor(muted).Padding(6, 2)
						}
					}
					for _, note := range a.notes {
						if note.Source == "ai" && a.hideAINotes {
							continue
						}
						n := note
						title := n.Note
						if title == "" {
							title = n.Text
						}
						title = noteSummaryTitle(title, 60)
						ui.Row(c).Gap(8).AlignItems(ui.Stretch).Padding(8, 10).Background(bg).Border(1, chromeBorder).Radius(9).Children(func() {
							ui.Box(c).Width(3).Background(noteUIColor(n.Color)).Radius(2)
							ui.Column(c).Grow(1).Gap(4).Children(func() {
								if n.Source == "ai" {
									ui.Text(c, "AI 摘要").FontSize(10).FontWeight(600).TextColor(t.Accent)
								}
								jump := ui.ButtonBase(c).Key("note-" + n.ID).Disabled(a.busy).WidthPercent(100).Row()
								jump.Children(func() {
									ui.Text(c, title).FontSize(12.5).TextColor(fg).LineHeight(1.45)
								})
								if jump.Clicked() {
									a.moveReader(markIndex(n.Locator))
								}
								ui.Row(c).Gap(2).Justify(ui.End).Children(func() {
									if iconBtn("ednote-"+n.ID, iconEdit, "编辑笔记", false, a.busy) {
										a.editNoteID, a.draftNote, a.noteColor = n.ID, n.Note, n.Color
									}
									if iconBtn("unnote-"+n.ID, iconTrash, "删除笔记", false, a.busy) {
										a.deleteNote(n.ID)
									}
								})
							})
						})
					}
				})
			}

			// Seamless edge-to-edge reading page canvas.
			a.nativePageView(c)

			// Right-hand AI reading assistant inspector.
			if a.panel == "ai" {
				ui.Box(c).Width(1).FillHeight().Background(chromeBorder)
				ui.Column(c).Width(340).FillHeight().Shrink(0).Background(barBg).Children(func() {
					ui.Row(c).Padding(11, 14).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconAI).Size(14, 14).TextColor(t.Accent)
						ui.Text(c, "AI 阅读助手").FontSize(13).FontWeight(600).TextColor(fg).Grow(1)
						if iconBtn("ai-new", iconPlus, "新会话", false, a.busy || a.aiBusy) {
							a.newChat()
						}
						if iconBtn("panel-close-ai", iconClose, "关闭助手", false, false) {
							a.panel = ""
						}
					})
					ui.Box(c).Height(1).FillWidth().Background(chromeBorder)

					if len(a.convos) > 1 {
						ui.ScrollHorizontal(c).Shrink(0).Children(func() {
							ui.Row(c).Gap(6).Padding(8, 12, 4, 12).Children(func() {
								for _, conv := range a.convos {
									cv := conv
									active := cv.ID == a.convID
									btn := ui.ButtonBase(c).Key("conv-"+cv.ID).Disabled(a.busy || a.aiBusy).Padding(3, 9).Radius(999)
									if active {
										btn.Background(t.Accent.Alpha(0.16))
									} else {
										btn.Background(controlHover)
									}
									btn.Children(func() {
										cCol := muted
										if active {
											cCol = t.Accent
										}
										ui.Text(c, truncateLabel(cv.Title, 10)).FontSize(11.5).FontWeight(500).TextColor(cCol).SingleLine()
									})
									if btn.Clicked() {
										a.selectChat(cv.ID)
									}
								}
							})
						})
					}

					ui.Row(c).Gap(6).Padding(10, 12, 6, 12).Children(func() {
						quickBtn := func(key, label string, onClick func()) {
							btn := ui.ButtonBase(c).Key(key).Disabled(a.busy || a.aiBusy).Grow(1).Center().Padding(5, 8).Background(bg).Border(1, chromeBorder).Radius(7)
							if btn.Hovered() && !a.busy && !a.aiBusy {
								btn.Background(controlHover)
							}
							btn.Children(func() {
								ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg)
							})
							if btn.Clicked() {
								onClick()
							}
						}
						quickBtn("ai-summary", "总结本"+unit, a.summarizeSection)
						quickBtn("ai-note", "摘要成笔记", a.summarizeToNote)
					})

					ui.Scroll(c).Grow(1).Children(func() {
						ui.Column(c).Gap(10).Padding(8, 12, 12, 12).Children(func() {
							if len(a.chat) == 0 && !a.aiBusy && a.aiLive == "" {
								ui.Column(c).Padding(16, 8).Gap(6).Center().Children(func() {
									ui.Icon(c, iconAI).Size(22, 22).TextColor(muted)
									ui.Text(c, "基于当前章节内容提问").FontSize(12.5).FontWeight(500).TextColor(fg)
									ui.Text(c, "对话会随云同步保存，支持章节引用跳转。").FontSize(11.5).TextColor(muted)
								})
							}
							for _, msg := range a.chat {
								m := msg
								if m.Role == "user" {
									ui.Row(c).Justify(ui.End).Children(func() {
										ui.Box(c).MaxWidth(260).Padding(8, 12).Background(t.Accent.Alpha(0.14)).Radius(12, 12, 3, 12).Children(func() {
											ui.Text(c, m.Content).FontSize(12.5).TextColor(fg).LineHeight(1.45)
										})
									})
									continue
								}
								ui.Column(c).Gap(6).Padding(10, 12).Background(bg).Border(1, chromeBorder).Radius(12, 12, 12, 3).Children(func() {
									ui.Text(c, m.Content).FontSize(12.5).TextColor(fg).LineHeight(1.5)
									if len(m.Citations) > 0 {
										ui.Row(c).Gap(5).Wrap().Children(func() {
											for i, cite := range m.Citations {
												ct := cite
												label := ct.Title
												if label == "" {
													label = "节选 " + ct.ChunkID
												}
												if ui.Button(c, "↗ "+truncateLabel(label, 14)).Key(fmt.Sprintf("cite-%s-%d", m.ID, i)).Disabled(a.busy).FontSize(11).Padding(2, 7).Radius(999).Clicked() {
													if index, convErr := strconv.Atoi(ct.ChunkID); convErr == nil {
														a.moveReader(index)
													}
												}
											}
										})
									}
								})
							}
							if a.aiLive != "" {
								ui.Box(c).Padding(10, 12).Background(bg).Border(1, t.Accent.Alpha(0.35)).Radius(12, 12, 12, 3).Children(func() {
									ui.Text(c, a.aiLive).FontSize(12.5).TextColor(fg).LineHeight(1.5)
								})
							} else if a.aiBusy {
								ui.Text(c, "AI 正在思考…").FontSize(12).TextColor(muted).Padding(4, 2)
							}
						})
					})

					// Pinned bottom prompt composer.
					ui.Box(c).Height(1).FillWidth().Background(chromeBorder)
					ui.Row(c).Gap(8).Padding(10, 12).AlignItems(ui.Center).Children(func() {
						qEl := ui.TextInput(c, &a.aiQuestion).Placeholder("对本" + unit + "提问…").Label("问题").Grow(1)
						if qEl.Submitted() && !a.busy && !a.aiBusy && strings.TrimSpace(a.aiQuestion) != "" {
							a.askAI()
						}
						if ui.PrimaryButton(c, "提问").Key("ai-ask").Disabled(a.busy || a.aiBusy || strings.TrimSpace(a.aiQuestion) == "").FontSize(12.5).Padding(5, 11).Radius(7).Clicked() {
							a.askAI()
						}
					})
				})
			}
		})

		// Ultra-minimal bottom scrubber bar.
		ui.Box(c).Height(1).FillWidth().Background(chromeBorder)
		ui.Row(c).Height(42).Shrink(0).Background(barBg).Padding(0, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			if textBtn("previous", iconChevronLeft, "上一"+unit, nil, false, a.busy || position == 0) {
				a.moveReader(position - 1)
			}
			ui.Row(c).Grow(1).Center().Gap(12).Children(func() {
				if a.sliderFor != position {
					a.sliderFor, a.sliderPos = position, float64(position)
				}
				if session.Count > 1 && ui.Slider(c, &a.sliderPos, 0, float64(session.Count-1)).Width(200).Changed() {
					a.moveReader(int(a.sliderPos + 0.5))
				}
				ui.Text(c, fmt.Sprintf("%d / %d %s", position+1, session.Count, unit)).FontSize(12).TextColor(muted)
			})
			if a.status != "" {
				ui.Text(c, a.status).FontSize(11.5).TextColor(muted).SingleLine()
			}
			if textBtn("next", nil, "下一"+unit, iconChevronRight, false, a.busy || position+1 == session.Count) {
				a.moveReader(position + 1)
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
		var page *render.NativePage
		if err == nil {
			page, err = session.NativePage(session.Position())
			if err != nil {
				_ = session.Close()
			}
		}
		var marks []core.Bookmark
		var notes []core.Annotation
		var convID string
		var chat []core.Message
		var convs []core.Conversation
		if err == nil {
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
			a.active.Store(session)
			img := page.Image
			page.Image = nil
			a.page = *page
			a.pageImage = nil
			if img != nil {
				a.pageImage = ui.NewBitmap(img)
			}
			a.reader = session
			a.marks = marks
			a.notes = notes
			a.convID, a.chat, a.convos = convID, chat, convs
			a.settingsOpen = false
			a.busy, a.status = false, "阅读视图已加载"
		})
	}()
}

func (a *App) moveReader(index int) {
	if a.busy || a.reader == nil {
		return
	}
	session := a.reader
	a.busy, a.status = true, "正在保存进度…"
	if index < 0 || index >= session.Count {
		a.busy = false
		return
	}
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		moveErr := session.Move(a.ctx, index)
		if moveErr == nil {
			a.kickSync()
		}
		var page *render.NativePage
		var pageErr error
		if moveErr == nil {
			page, pageErr = session.NativePage(index)
		}
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if moveErr != nil {
				a.status = "进度保存失败：" + moveErr.Error()
				return
			}
			if pageErr != nil {
				a.status = "页面载入失败：" + pageErr.Error()
				return
			}
			img := page.Image
			page.Image = nil
			a.page = *page
			a.pageImage = nil
			if img != nil {
				a.pageImage = ui.NewBitmap(img)
			}
			a.status = "阅读视图已加载"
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
		return ui.Hex("#34c759")
	case "blue":
		return ui.Hex("#0a84ff")
	case "pink":
		return ui.Hex("#ff375f")
	}
	return ui.Hex("#f5b82e")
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
	}
	a.reloadNativePage()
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
	a.page = render.NativePage{}
	a.pageImage = nil
	a.settingsOpen = false
	a.refreshShelfData()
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
	a.reloadNativePage()
}

// reloadNativePage re-renders bitmap formats after a style/zoom change.
func (a *App) reloadNativePage() {
	session := a.reader
	if session == nil || session.Book.Format != "pdf" || a.busy {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		page, err := session.NativePage(session.Position())
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if err != nil {
				a.status = "页面载入失败：" + err.Error()
				return
			}
			img := page.Image
			page.Image = nil
			a.page = *page
			a.pageImage = nil
			if img != nil {
				a.pageImage = ui.NewBitmap(img)
			}
		})
	}()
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
