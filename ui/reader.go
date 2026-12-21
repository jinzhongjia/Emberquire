package ui

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"emberquire/internal/ai"
	"emberquire/internal/core"
	"emberquire/internal/export"
	"emberquire/internal/render"
	"emberquire/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) readerView(c *ui.Context) {
	session := a.reader
	a.tickReadAloud(c)
	m := a.m(c)
	position := session.Position()
	unit := unitFor(session.Book.Format, m)
	unitLong := unitLongFor(session.Book.Format, m)
	reflowable := !isBitmapFormat(session.Book.Format)
	fixed := a.page.Fixed != nil
	flowable := reflowable && !fixed
	viewW, viewH := a.readerCanvasSize(c)
	effCols := effectiveColumns(a.columns, viewW)
	_, _, _, _, _, layoutBase, layoutFamily, layoutLeading := a.readerStyleParams(c)
	a.layoutChangePreservesAnchor(
		makeLayoutKey(effCols, viewW, viewH, layoutBase, layoutLeading, layoutFamily, flowable && a.effectiveVertical(), fixed, a.fixedFitMode()),
		flowable,
	)
	if fixed {
		a.fixedLandscape = viewW >= viewH
		a.fixedPlan = a.computeFixedPlan(viewW, viewH)
	} else {
		a.fixedPlan = newFixedSpreadPlan()
	}
	if flowable && a.lastEffCols >= 2 && effCols >= 2 && a.lastEffCols != effCols {
		a.spreadIdx = (a.spreadIdx * a.lastEffCols) / effCols
	}
	a.lastEffCols = effCols
	if flowable && a.effectiveVertical() {
		layout := a.ensureVertical(c, viewW, viewH, effCols)
		block, off := a.anchorFromVertical(layout, effCols)
		a.setAnchor(block, off)
		a.scheduleProgress(false)
	} else if flowable && effCols >= 2 {
		cols := a.ensurePagination(c, viewW, viewH, effCols)
		block, off := a.anchorFromPagination(cols, effCols)
		a.setAnchor(block, off)
		a.scheduleProgress(false)
	} else {
		a.spreadTotal = 1
		a.spreadIdx = 0
	}
	var canPrev, canNext bool
	if fixed {
		landscape := viewW >= viewH
		canPrev = a.fixedPrevIndex(session, position, a.pageRTL(), landscape) >= 0
		canNext = a.fixedNextIndex(session, position, a.fixedPlan) >= 0
	} else {
		canPrev = a.canStepPrev(session, effCols, reflowable)
		canNext = a.canStepNext(session, effCols, reflowable)
	}
	prevKey, nextKey := ui.KeyLeft, ui.KeyRight
	if a.pageRTL() {
		// Right-to-left page progression: the left key advances to the next
		// page and the right key goes back.
		prevKey, nextKey = ui.KeyRight, ui.KeyLeft
	}
	if !c.FocusTakesText() {
		c.OnShortcut(0, prevKey, func() {
			if !a.busy && canPrev {
				a.stepPrev(effCols)
			}
		})
		c.OnShortcut(0, nextKey, func() {
			if !a.busy && canNext {
				a.stepNext(effCols)
			}
		})
		c.OnShortcut(ui.Alt, ui.KeyLeft, func() {
			if !a.busy && len(a.readerHistory) > 0 {
				a.readerBack()
			}
		})
		c.OnShortcut(0, ui.KeyHome, func() {
			if !a.busy && canPrev {
				a.spreadIdx = 0
				first := 0
				if v, ok := session.FirstLinear(); ok {
					first = v
				}
				if position != first {
					a.moveReader(first)
				}
			}
		})
		c.OnShortcut(0, ui.KeyEnd, func() {
			if !a.busy && canNext {
				last := session.Count - 1
				if v, ok := session.LastLinear(); ok {
					last = v
				}
				if !reflowable && effCols >= 2 {
					last = max(0, session.Count-effCols)
				}
				if fixed {
					if v := a.fixedLastIndex(session, a.pageRTL(), viewW >= viewH); v >= 0 {
						last = v
					}
				}
				if position != last {
					a.moveReaderAt(last, flowable && a.usesSpreads(effCols))
				} else if flowable && a.usesSpreads(effCols) && a.spreadTotal > 1 {
					a.spreadIdx = a.spreadTotal - 1
				}
			}
		})
	}
	c.OnShortcut(0, ui.KeyEscape, func() {
		if a.footnoteOpen {
			a.footnoteOpen = false
			return
		}
		if !a.busy && !a.confirm.open {
			a.closeBook()
		}
	})
	t := c.Theme()
	p := paletteFor(c)
	bar := c.TitleBar()
	topBarH := max(float32(48), bar.Height)
	leftPad := max(float32(16), bar.Left+12)
	bg, fg, muted := readerPageColors(t, a.theme)
	bgHex, fgHex := colorToHex(bg), colorToHex(fg)
	if bgHex != a.lastReaderBg || fgHex != a.lastReaderFg {
		a.lastReaderBg, a.lastReaderFg = bgHex, fgHex
		if a.reader != nil {
			a.reader.SetReaderColors(a.theme, bgHex, fgHex, a.publisherStyles)
			if a.publisherStyles && !isBitmapFormat(a.reader.Book.Format) && a.reader != nil && !a.busy {
				a.reloadFlowablePage()
			}
		}
	}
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
					if iconBtn("panel-close-"+a.panel, iconClose, m.ReaderClosePanel(), false, false) {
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

	ui.Column(c).Fill().Background(bg).Children(func() {
		// Minimalist unified top bar harmonized with the reading surface.
		var settingsAnchor ui.Element
		ui.Row(c).Height(topBarH).Shrink(0).DragWindow().Background(barBg).Padding(0, 14, 0, leftPad).Gap(6).AlignItems(ui.Center).Children(func() {
			if textBtn("back", iconBack, m.CommonBackToShelf(), nil, false, a.busy) {
				a.closeBook()
			}
			if len(a.readerHistory) > 0 {
				if textBtn("reader-history-back", iconChevronLeft, m.ReaderBack(), nil, false, a.busy) {
					a.readerBack()
				}
			}
			ui.Box(c).Width(1).Height(16).Background(chromeBorder).Margin(0, 4)
			if len(session.TOC) > 0 {
				if iconBtn("toc", iconTOC, m.ReaderTOC(), a.panel == "toc", false) {
					a.togglePanel("toc")
				}
			}
			if iconBtn("marks", iconBookmark, m.ReaderBookmarks(), a.panel == "marks", false) {
				a.togglePanel("marks")
			}
			if iconBtn("notes", iconNote, m.ReaderNotes(), a.panel == "notes", false) {
				a.togglePanel("notes")
			}

			ui.Row(c).Grow(1).Center().Padding(0, 12).Children(func() {
				ui.Text(c, session.Book.Title).FontSize(13.5).FontWeight(600).TextColor(fg).SingleLine().Tooltip(session.Book.Title)
			})

			if iconBtn("find", iconSearch, m.ReaderFindInBook(), a.panel == "find", false) {
				a.togglePanel("find")
			}
			if textBtn("ai", iconAI, m.ReaderAI(), nil, a.panel == "ai", false) {
				a.togglePanel("ai")
			}
			settingsAnchor = ui.ButtonBase(c).Key("settings").Label(m.ReaderSettings()).Tooltip(m.ReaderSettingsTooltip()).Size(32, 28).Center().Radius(7)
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
			moreBtn := ui.ButtonBase(c).Key("reader-more").Label(m.CommonMoreActions()).Tooltip(m.CommonMoreActions()).Size(28, 28).Center().Radius(7)
			if moreBtn.Hovered() {
				moreBtn.Background(controlHover)
			}
			moreBtn.Children(func() {
				ui.Icon(c, iconMore).Size(15, 15).TextColor(muted)
			})
			moreBtn.PopoverMenuButton(func(menu *ui.Menu) {
				if menu.Item(m.ReaderFindInBook()).Chosen() {
					a.togglePanel("find")
				}
				if menu.Item(m.ReaderBookmarkThis(unitLong)).Disabled(a.busy).Chosen() {
					a.addBookmark()
				}
				menu.Separator()
				readAloudLabel := m.ReaderReadAloud()
				if a.readAloud != nil {
					readAloudLabel = m.ReaderStopReadAloud()
				}
				if menu.Item(readAloudLabel).Disabled(a.busy).Chosen() {
					a.toggleReadAloud()
				}
				if menu.Item(m.BookInfoEllipsis()).Chosen() {
					a.openBookInfo(session.Book.ID)
				}
				menu.Separator()
				if menu.Item(m.ReaderExportNotes()).Disabled(a.busy).Chosen() {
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
				if fixed {
					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, m.ReaderFixedFit()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).Background(t.Surface).Radius(8).Padding(3).Gap(2).Children(func() {
							for _, opt := range []struct {
								id, label, key string
							}{
								{"page", m.ReaderFitPage(), "fit-page"},
								{"width", m.ReaderFitWidth(), "fit-width"},
							} {
								o := opt
								active := a.fixedFitMode() == o.id
								bgCol := ui.Transparent
								fgCol := t.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = t.Text
								}
								el := ui.ButtonBase(c).Key(o.key).Grow(1).Center().Padding(5, 0).Background(bgCol).Radius(6)
								if active {
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(c, o.label).FontSize(12).FontWeight(500).TextColor(fgCol)
								})
								if el.Clicked() {
									a.setFixedFit(o.id)
								}
							}
						})
					})
				} else if flowable {
					curSize := a.resolvedFontSize()
					if a.fontSizeDraftFor != curSize {
						a.fontSizeDraft = formatFontSize(curSize)
						a.fontSizeDraftFor = curSize
						a.fontSlider = curSize
					}
					applyDraft := func() {
						raw := strings.TrimSpace(a.fontSizeDraft)
						raw = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(raw), "px"))
						if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) && v > 0 {
							a.setFontSize(v)
							return
						}
						a.fontSizeDraft = formatFontSize(curSize)
						a.fontSizeDraftFor = curSize
					}
					ui.Column(c).Gap(6).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Children(func() {
							ui.Text(c, m.ReaderFontSize()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
							ui.Spacer(c)
							ui.Text(c, formatFontSize(curSize)+" px").FontSize(11.5).TextColor(t.TextMuted)
						})
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							dec := ui.ButtonBase(c).Key("font-down").Disabled(a.busy || curSize <= 12).Width(44).Height(30).Center().Background(t.Surface).Radius(8)
							if dec.Hovered() && !a.busy && curSize > 12 {
								dec.Background(t.SurfaceHover)
							}
							dec.Children(func() {
								ui.Text(c, "A−").FontSize(13).FontWeight(600).TextColor(t.Text)
							})
							if dec.Clicked() {
								a.setFontSize(math.Floor(curSize - 0.01))
							}
							ui.Row(c).Grow(1).Height(30).Gap(5).AlignItems(ui.Center).Children(func() {
								in := ui.TextInput(c.Key("font-size-input"), &a.fontSizeDraft).Label(m.ReaderFontSize()).Grow(1).Height(30).FontSize(12.5).TextAlign(ui.Center)
								if in.Submitted() || in.FocusLeft() {
									applyDraft()
								}
								ui.Text(c, "px").FontSize(11.5).TextColor(t.TextMuted).Shrink(0)
							})
							inc := ui.ButtonBase(c).Key("font-up").Disabled(a.busy || curSize >= 36).Width(44).Height(30).Center().Background(t.Surface).Radius(8)
							if inc.Hovered() && !a.busy && curSize < 36 {
								inc.Background(t.SurfaceHover)
							}
							inc.Children(func() {
								ui.Text(c, "A+").FontSize(15).FontWeight(600).TextColor(t.Text)
							})
							if inc.Clicked() {
								a.setFontSize(math.Ceil(curSize + 0.01))
							}
						})
						if ui.Slider(c, &a.fontSlider, 12, 36).FillWidth().Changed() {
							a.setFontSize(math.Round(a.fontSlider))
						}
					})
				} else {
					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, m.ReaderZoom()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).Background(t.Surface).Radius(10).Padding(3).AlignItems(ui.Center).Children(func() {
							dec := ui.ButtonBase(c).Key("font-down").Disabled(a.busy || a.scale <= 0.6).Grow(1).Center().Padding(6, 0).Radius(7)
							if dec.Hovered() && !a.busy && a.scale > 0.6 {
								dec.Background(t.SurfaceHover)
							}
							dec.Children(func() {
								ui.Text(c, "A−").FontSize(13).FontWeight(600).TextColor(t.Text)
							})
							if dec.Clicked() {
								a.changeStyle(a.scale-0.1, a.theme, a.font, a.leading)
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
								a.changeStyle(a.scale+0.1, a.theme, a.font, a.leading)
							}
						})
					})
				}

				if !fixed {
					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, m.ReaderPageLayout()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).Background(t.Surface).Radius(8).Padding(3).Gap(2).Children(func() {
							for _, opt := range []struct {
								cols  int
								label string
							}{
								{1, m.ReaderCols1()},
								{2, m.ReaderCols2()},
								{3, m.ReaderCols3()},
							} {
								o := opt
								active := clampColumns(a.columns) == o.cols
								bgCol := ui.Transparent
								fgCol := t.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = t.Text
								}
								el := ui.ButtonBase(c).Key(fmt.Sprintf("cols-%d", o.cols)).Grow(1).Center().Padding(5, 0).Background(bgCol).Radius(6)
								if active {
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(c, o.label).FontSize(12).FontWeight(500).TextColor(fgCol)
								})
								if el.Clicked() {
									a.setColumns(o.cols)
								}
							}
						})
					})
				}

				if flowable {
					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, m.ReaderWritingMode()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).Background(t.Surface).Radius(8).Padding(3).Gap(2).Children(func() {
							for _, opt := range []struct {
								id    string
								label string
							}{
								{"auto", m.ReaderWritingModeAuto()},
								{"horizontal", m.ReaderWritingModeHorizontal()},
								{"vertical", m.ReaderWritingModeVertical()},
							} {
								o := opt
								active := normalizeWritingModePref(a.writingMode) == o.id
								bgCol := ui.Transparent
								fgCol := t.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = t.Text
								}
								el := ui.ButtonBase(c).Key("writing-"+o.id).Grow(1).Center().Padding(5, 0).Background(bgCol).Radius(6)
								if active {
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(c, o.label).FontSize(12).FontWeight(500).TextColor(fgCol)
								})
								if el.Clicked() {
									a.setWritingMode(o.id)
								}
							}
						})
					})
				}

				if flowable {
					ui.Column(c).Gap(6).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Children(func() {
							ui.Text(c, m.ReaderAppearance()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
							ui.Spacer(c)
							ui.Text(c, m.ReaderThemeLabel(themeName(a.theme, m))).FontSize(11.5).TextColor(t.TextMuted)
						})
						swatches := []struct {
							id, tip string
							bg, fg  ui.Color
						}{
							{"", m.ReaderThemeAuto(), t.Background, t.Text},
							{"light", m.ReaderThemeLight(), ui.Hex("#fcfcfb"), ui.Hex("#1d1d1f")},
							{"sepia", m.ReaderThemeSepia(), ui.Hex("#f7f1e3"), ui.Hex("#3d3226")},
							{"dark", m.ReaderThemeDark(), ui.Hex("#141416"), ui.Hex("#dcdce0")},
							{"eink", m.ReaderThemeEink(), ui.Hex("#ffffff"), ui.Hex("#000000")},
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
									a.changeStyle(a.scale, s.id, a.font, a.leading)
								}
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, m.ReaderFont()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).Gap(6).Children(func() {
							for _, f := range []struct{ id, label string }{
								{"serif", m.ReaderFontSerif()},
								{"sans", m.ReaderFontSans()},
								{"kai", m.ReaderFontKai()},
								{"mono", m.ReaderFontMono()},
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
									a.changeStyle(a.scale, a.theme, item.id, a.leading)
								}
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, m.ReaderLineHeight()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).Background(t.Surface).Radius(8).Padding(3).Gap(2).Children(func() {
							for _, opt := range []struct {
								key   string
								value float64
								label string
							}{
								{"tight", 1.5, m.ReaderLeadingTight()},
								{"normal", 0, m.ReaderLeadingNormal()},
								{"relaxed", 2.3, m.ReaderLeadingRelaxed()},
							} {
								o := opt
								active := leadingKey(a.leading) == o.key
								bgCol := ui.Transparent
								fgCol := t.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = t.Text
								}
								el := ui.ButtonBase(c).Key("leading-"+o.key).Grow(1).Center().Padding(5, 0).Background(bgCol).Radius(6)
								if active {
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(c, o.label).FontSize(12).FontWeight(500).TextColor(fgCol)
								})
								if el.Clicked() {
									a.changeStyle(a.scale, a.theme, a.font, o.value)
								}
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Gap(1).Grow(1).Children(func() {
								ui.Text(c, m.ReaderPublisherStyles()).FontSize(12.5).FontWeight(500).TextColor(t.Text)
								ui.Text(c, m.ReaderPublisherStylesSub()).FontSize(11).TextColor(t.TextMuted)
							})
							on := a.publisherStyles
							if ui.Switch(c.Key("toggle-publisher-styles"), &on).Label(m.ReaderPublisherStyles()).Changed() {
								a.setPublisherStyles(on)
							}
						})
					})

					ui.Column(c).Gap(6).Children(func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Gap(1).Grow(1).Children(func() {
								ui.Text(c, m.ReaderPublisherFonts()).FontSize(12.5).FontWeight(500).TextColor(t.Text)
								ui.Text(c, m.ReaderPublisherFontsSub()).FontSize(11).TextColor(t.TextMuted)
							})
							on := a.publisherFonts
							if ui.Switch(c.Key("toggle-publisher-fonts"), &on).Label(m.ReaderPublisherFonts()).Changed() {
								a.setPublisherFonts(on)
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
					drawer(m.ReaderTOC(), 268, true, nil, func() {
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
								a.jumpReader(e.Index, e.Fragment)
							}
						}
					})
				}
			case "marks":
				drawer(m.ReaderBookmarks(), 272, true, func() {
					if iconBtn("add-mark-drawer", iconPlus, m.ReaderBookmarkThis(unitLong), false, a.busy) {
						a.addBookmark()
					}
				}, func() {
					if len(a.marks) == 0 {
						ui.Text(c, m.ReaderNoBookmarks()).FontSize(12.5).TextColor(muted).Padding(8, 2)
					}
					for _, mark := range a.marks {
						mk := mark
						ui.Column(c).Gap(6).Padding(8, 10).Background(bg).Border(1, chromeBorder).Radius(9).Children(func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								jump := ui.ButtonBase(c).Key("mark-" + mk.ID).Disabled(a.busy).Grow(1).Row().AlignItems(ui.Center).Gap(6)
								jump.Children(func() {
									ui.Icon(c, iconBookmark).Size(12, 12).TextColor(t.Accent)
									ui.Text(c, mk.Label).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
								})
								if jump.Clicked() {
									a.jumpLocator(mk.Locator, "")
								}
								if iconBtn("rename-"+mk.ID, iconEdit, m.ReaderRenameItem(mk.Label), a.editMark == mk.ID, a.busy) {
									a.editMark, a.markDraft = mk.ID, mk.Label
								}
								if iconBtn("unmark-"+mk.ID, iconTrash, m.ReaderDeleteItem(mk.Label), false, a.busy) {
									a.deleteBookmark(mk.ID)
								}
							})
							if a.editMark == mk.ID {
								ui.TextInput(c, &a.markDraft).Placeholder(m.ReaderBookmarkNamePlaceholder())
								ui.Row(c).Gap(6).Justify(ui.End).Children(func() {
									if ui.Button(c, m.CommonCancel()).Key("rencancel-"+mk.ID).FontSize(12).Padding(3, 8).Clicked() {
										a.editMark = ""
									}
									if ui.PrimaryButton(c, m.CommonSave()).Key("rensave-"+mk.ID).Disabled(a.busy || a.markDraft == "").FontSize(12).Padding(3, 8).Clicked() {
										a.renameBookmark(mk.ID)
									}
								})
							}
						})
					}
				})
			case "find":
				drawer(m.ReaderFindInBook(), 296, true, nil, func() {
					el := ui.SearchField(c, &a.bookQuery).Placeholder(m.ReaderFindPlaceholder()).Label(m.ReaderFindInBook()).WidthPercent(100)
					if el.Submitted() && !a.busy && !a.bookSearch && strings.TrimSpace(a.bookQuery) != "" {
						a.searchBook()
					}
					if ui.PrimaryButton(c, m.ReaderFindGo()).Key("find-go").Disabled(a.busy || a.bookSearch || strings.TrimSpace(a.bookQuery) == "").WidthPercent(100).FontSize(12.5).Padding(5, 10).Clicked() {
						a.searchBook()
					}
					if a.bookSearch {
						ui.Text(c, m.ReaderFinding()).FontSize(12.5).TextColor(muted)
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
							if h.CFI != "" {
								a.jumpLocator(core.Locator{Kind: session.Book.Format, CFI: h.CFI, SpineIndex: h.Index()}, a.bookSearchQuery)
							} else {
								a.moveReaderSearch(h.Index(), a.bookSearchQuery)
							}
						}
					}
				})
			case "notes":
				drawer(m.ReaderNotes(), 304, true, nil, func() {
					// Composer card at top.
					ui.Column(c).Gap(8).Padding(10).Background(bg).Border(1, chromeBorder).Radius(10).Children(func() {
						ui.TextInput(c, &a.draftNote).Placeholder(m.ReaderNotePlaceholder()).Label(m.ReaderNoteLabel()).WidthPercent(100)
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							for _, col := range []string{"yellow", "green", "blue", "pink"} {
								cname := col
								selected := a.noteColor == cname || (a.noteColor == "" && cname == "yellow")
								ring := ui.Transparent
								if selected {
									ring = fg.Alpha(0.7)
								}
								colorLabel := noteColorName(cname, m)
								dot := ui.ButtonBase(c).Key("note-color-"+cname).Label(m.ReaderNoteColorLabel(colorLabel)).Tooltip(colorLabel).Size(20, 20).Center().Radius(999).Border(1.5, ring)
								dot.Children(func() {
									ui.Box(c).Size(12, 12).Radius(999).Background(noteUIColor(cname))
								})
								if dot.Clicked() {
									a.noteColor = cname
								}
							}
							ui.Spacer(c)
							if a.editNoteID != "" && ui.Button(c, m.CommonCancel()).Key("note-cancel").FontSize(12).Padding(3, 8).Clicked() {
								a.editNoteID, a.draftNote, a.noteColor = "", "", ""
							}
							saveLabel := m.CommonSave()
							if a.editNoteID != "" {
								saveLabel = m.CommonUpdate()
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
						label := m.ReaderNoteHideAI()
						if a.hideAINotes {
							label = m.ReaderNoteShowAI(aiNotes)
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
							ui.Text(c, m.ReaderNoteAIHidden()).FontSize(12.5).TextColor(muted).Padding(6, 2)
						} else {
							ui.Text(c, m.ReaderNoNotes()).FontSize(12.5).TextColor(muted).Padding(6, 2)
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
						title = noteSummaryTitle(title, 60, m)
						ui.Row(c).Gap(8).AlignItems(ui.Stretch).Padding(8, 10).Background(bg).Border(1, chromeBorder).Radius(9).Children(func() {
							ui.Box(c).Width(3).Background(noteUIColor(n.Color)).Radius(2)
							ui.Column(c).Grow(1).Gap(4).Children(func() {
								if n.Source == "ai" {
									ui.Text(c, m.ReaderNoteAIBadge()).FontSize(10).FontWeight(600).TextColor(t.Accent)
								}
								jump := ui.ButtonBase(c).Key("note-" + n.ID).Disabled(a.busy).WidthPercent(100).Row()
								jump.Children(func() {
									ui.Text(c, title).FontSize(12.5).TextColor(fg).LineHeight(1.45)
								})
								if jump.Clicked() {
									a.jumpLocator(n.Locator, "")
								}
								ui.Row(c).Gap(2).Justify(ui.End).Children(func() {
									if iconBtn("ednote-"+n.ID, iconEdit, m.ReaderNoteEdit(), false, a.busy) {
										a.editNoteID, a.draftNote, a.noteColor = n.ID, n.Note, n.Color
									}
									if iconBtn("unnote-"+n.ID, iconTrash, m.ReaderNoteDelete(), false, a.busy) {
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
						ui.Text(c, m.ReaderAITitle()).FontSize(13).FontWeight(600).TextColor(fg).Grow(1)
						if iconBtn("ai-new", iconPlus, m.ReaderAINewChat(), false, a.busy || a.aiBusy) {
							a.newChat()
						}
						if iconBtn("panel-close-ai", iconClose, m.ReaderAIClose(), false, false) {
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
						quickBtn("ai-summary", m.ReaderAISummarize(unitLong), a.summarizeSection)
						quickBtn("ai-note", m.ReaderAISaveAsNote(), a.summarizeToNote)
					})

					ui.Scroll(c).Grow(1).Children(func() {
						ui.Column(c).Gap(10).Padding(8, 12, 12, 12).Children(func() {
							if len(a.chat) == 0 && !a.aiBusy && a.aiLive == "" {
								ui.Column(c).Padding(16, 8).Gap(6).Center().Children(func() {
									ui.Icon(c, iconAI).Size(22, 22).TextColor(muted)
									ui.Text(c, m.ReaderAIEmptyTitle()).FontSize(12.5).FontWeight(500).TextColor(fg)
									ui.Text(c, m.ReaderAIEmptySub()).FontSize(11.5).TextColor(muted)
								})
							}
							for _, msg := range a.chat {
								chatMsg := msg
								if chatMsg.Role == "user" {
									ui.Row(c).Justify(ui.End).Children(func() {
										ui.Box(c).MaxWidth(260).Padding(8, 12).Background(t.Accent.Alpha(0.14)).Radius(12, 12, 3, 12).Children(func() {
											ui.Text(c, chatMsg.Content).FontSize(12.5).TextColor(fg).LineHeight(1.45)
										})
									})
									continue
								}
								ui.Column(c).Gap(6).Padding(10, 12).Background(bg).Border(1, chromeBorder).Radius(12, 12, 12, 3).Children(func() {
									ui.Text(c, chatMsg.Content).FontSize(12.5).TextColor(fg).LineHeight(1.5)
									if len(chatMsg.Citations) > 0 {
										ui.Row(c).Gap(5).Wrap().Children(func() {
											for i, cite := range chatMsg.Citations {
												ct := cite
												label := ct.Title
												if label == "" {
													label = m.ReaderAIExcerpt(ct.ChunkID)
												}
												if ui.Button(c, "↗ "+truncateLabel(label, 14)).Key(fmt.Sprintf("cite-%s-%d", chatMsg.ID, i)).Disabled(a.busy).FontSize(11).Padding(2, 7).Radius(999).Clicked() {
													if index, convErr := strconv.Atoi(ct.ChunkID); convErr == nil {
														if ct.CFI != "" {
															a.jumpLocator(core.Locator{Kind: "epub", CFI: ct.CFI, SpineIndex: index}, "")
														} else {
															a.moveReader(index)
														}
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
								ui.Text(c, m.ReaderAIThinking()).FontSize(12).TextColor(muted).Padding(4, 2)
							}
						})
					})

					// Pinned bottom prompt composer.
					ui.Box(c).Height(1).FillWidth().Background(chromeBorder)
					ui.Row(c).Gap(8).Padding(10, 12).AlignItems(ui.Center).Children(func() {
						qEl := ui.TextInput(c, &a.aiQuestion).Placeholder(m.ReaderAIPlaceholder(unitLong)).Label(m.ReaderAIAskLabel()).Grow(1)
						if qEl.Submitted() && !a.busy && !a.aiBusy && strings.TrimSpace(a.aiQuestion) != "" {
							a.askAI()
						}
						if ui.PrimaryButton(c, m.ReaderAIAsk()).Key("ai-ask").Disabled(a.busy || a.aiBusy || strings.TrimSpace(a.aiQuestion) == "").FontSize(12.5).Padding(5, 11).Radius(7).Clicked() {
							a.askAI()
						}
					})
				})
			}
		})

		// Read-aloud media overlay transport.
		if ra := a.readAloud; ra != nil {
			ui.Box(c).Height(1).FillWidth().Background(chromeBorder)
			cur, _ := ra.Current()
			progress := m.ReaderReadAloudProgress(ra.Index()+1, ra.Len())
			ui.Row(c).Height(40).Shrink(0).Background(barBg).Padding(0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				prevBtn := ui.ButtonBase(c).Key("readaloud-prev").Label(m.ReaderReadAloudPrev()).Tooltip(m.ReaderReadAloudPrev()).Size(28, 28).Center().Radius(7)
				if prevBtn.Hovered() {
					prevBtn.Background(controlHover)
				}
				prevBtn.Children(func() { ui.Icon(c, iconChevronLeft).Size(14, 14).TextColor(fg) })
				if prevBtn.Clicked() {
					ra.Prev()
					if ra.Err() != nil {
						a.status = m.ReaderReadAloudFailed(ra.Err().Error())
					}
				}
				playLabel := m.MediaPlay()
				if ra.IsPlaying() {
					playLabel = m.MediaPause()
				}
				playBtn := ui.ButtonBase(c).Key("readaloud-toggle").Label(playLabel).Tooltip(playLabel).Size(30, 28).Center().Radius(7).Background(t.Accent.Alpha(0.14))
				playBtn.Children(func() {
					glyph := "▶"
					if ra.IsPlaying() {
						glyph = "⏸"
					}
					ui.Text(c, glyph).FontSize(12.5).FontWeight(600).TextColor(t.Accent)
				})
				if playBtn.Clicked() {
					if err := ra.Toggle(); err != nil {
						a.status = m.ReaderReadAloudFailed(err.Error())
					}
				}
				nextBtn := ui.ButtonBase(c).Key("readaloud-next").Label(m.ReaderReadAloudNext()).Tooltip(m.ReaderReadAloudNext()).Size(28, 28).Center().Radius(7)
				if nextBtn.Hovered() {
					nextBtn.Background(controlHover)
				}
				nextBtn.Children(func() { ui.Icon(c, iconChevronRight).Size(14, 14).TextColor(fg) })
				if nextBtn.Clicked() {
					ra.Next()
				}
				ui.Text(c, progress).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
				if cur.Segment.Fragment != "" {
					ui.Text(c, cur.Segment.Fragment).FontSize(11.5).TextColor(muted).SingleLine()
				}
				ui.Spacer(c)
				exitBtn := ui.ButtonBase(c).Key("readaloud-close").Label(m.ReaderReadAloudExit()).Tooltip(m.ReaderReadAloudExit()).Padding(4, 9).Radius(7)
				if exitBtn.Hovered() {
					exitBtn.Background(controlHover)
				}
				exitBtn.Children(func() {
					ui.Text(c, m.ReaderReadAloudExit()).FontSize(12).TextColor(muted)
				})
				if exitBtn.Clicked() {
					a.stopReadAloud()
				}
			})
		}

		// Ultra-minimal bottom scrubber bar.
		ui.Box(c).Height(1).FillWidth().Background(chromeBorder)
		posLabel := m.ReaderPosition(position+1, session.Count, unit)
		if fixed {
			if a.fixedPlan.Count > 1 {
				endPage := min(position+a.fixedPlan.Count, session.Count)
				posLabel = m.ReaderSpreadRange(position+1, endPage, session.Count, unit)
			}
		} else if effCols >= 2 {
			if !reflowable {
				endPage := min(position+effCols, session.Count)
				if endPage > position+1 {
					posLabel = m.ReaderSpreadRange(position+1, endPage, session.Count, unit)
				}
			} else if a.usesSpreads(effCols) && a.spreadTotal > 1 {
				posLabel += fmt.Sprintf(" · %d/%d", a.spreadIdx+1, a.spreadTotal)
			}
		}
		rtlPages := a.pageRTL()
		ui.Row(c).Height(42).Shrink(0).Background(barBg).Padding(0, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			leftKey, leftLabel, leftIcon, leftPrev := "previous", m.ReaderPrevious(unit), iconChevronLeft, true
			rightKey, rightLabel, rightIcon, rightPrev := "next", m.ReaderNext(unit), iconChevronRight, false
			if rtlPages {
				// Mirror the paging controls for right-to-left progress.
				leftKey, leftLabel, leftIcon, leftPrev = "next", m.ReaderNext(unit), iconChevronLeft, false
				rightKey, rightLabel, rightIcon, rightPrev = "previous", m.ReaderPrevious(unit), iconChevronRight, true
			}
			leftDisabled := a.busy || (!leftPrev && !canNext) || (leftPrev && !canPrev)
			if textBtn(leftKey, leftIcon, leftLabel, nil, false, leftDisabled) {
				if leftPrev {
					a.stepPrev(effCols)
				} else {
					a.stepNext(effCols)
				}
			}
			ui.Row(c).Grow(1).Center().Gap(12).Children(func() {
				displayPos := position
				if rtlPages {
					displayPos = session.Count - 1 - position
				}
				if a.sliderFor != position || a.sliderRTL != rtlPages {
					a.sliderFor, a.sliderPos, a.sliderRTL = position, float64(displayPos), rtlPages
				}
				if session.Count > 1 && ui.Slider(c, &a.sliderPos, 0, float64(session.Count-1)).Width(200).Changed() {
					target := int(a.sliderPos + 0.5)
					if rtlPages {
						target = session.Count - 1 - target
					}
					target = linearTarget(session, target, position)
					a.moveReader(target)
				}
				ui.Text(c, posLabel).FontSize(12).TextColor(muted)
			})
			if a.status != "" {
				ui.Text(c, a.status).FontSize(11.5).TextColor(muted).SingleLine()
			}
			rightDisabled := a.busy || (!rightPrev && !canNext) || (rightPrev && !canPrev)
			if textBtn(rightKey, nil, rightLabel, rightIcon, false, rightDisabled) {
				if rightPrev {
					a.stepPrev(effCols)
				} else {
					a.stepNext(effCols)
				}
			}
		})
	})
}

func (a *App) openBook(id string) { a.openBookAt(id, -1) }

func (a *App) openBookAt(id string, index int) {
	if a.busy {
		return
	}
	a.busy, a.status = true, a.bgm().StatusOpeningBook()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		if book, bookErr := a.storage.Book(a.ctx, id); bookErr == nil && book.Path == "" {
			a.window.Update(func() {
				if a.ctx.Err() == nil {
					a.status = a.bgm().StatusDownloadingBook(book.Title)
				}
			})
			if err := a.library.Download(a.ctx, a.syncClient(), id); err != nil {
				a.window.Update(func() {
					if a.ctx.Err() == nil {
						a.busy = false
						a.status = a.bgm().StatusDownloadFailed(err.Error())
					}
				})
				return
			}
			a.markBookUploaded(book.Hash)
		}
		session, err := render.Open(a.ctx, a.library, a.storage, id)
		if err == nil {
			session.SetFontBackend(mygoFontBackend{})
			session.SetPublisherFonts(a.publisherFonts)
			session.SetReaderColors(a.theme, "", "", a.publisherStyles)
		}
		if err == nil && index >= 0 {
			err = session.Move(a.ctx, min(index, session.Count-1))
		}
		var pages []*render.NativePage
		if err == nil {
			pages, err = loadSpreadPages(session, session.Position(), a.columns)
			if err != nil {
				_ = session.Close()
			}
		}
		var restoreBlock, restoreOffset int
		var hasRestore bool
		if err == nil && index < 0 {
			if b, off, ok := session.RestoreTarget(); ok {
				restoreBlock, restoreOffset, hasRestore = b, off, true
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
				a.status = a.bgm().StatusOpenFailed(err.Error())
				return
			}
			a.active.Store(session)
			a.landAtEnd = false
			a.readerScroll = ui.ScrollState{}
			a.readerHistory = nil
			a.pendingNav = nil
			a.hasLandBlock = false
			a.pendingLandOffset = 0
			a.retryLandBlock = 0
			a.retryLandOffset = 0
			a.hasPendingSpread = false
			a.hasPendingScroll = false
			a.footnoteOpen = false
			a.footnoteBlocks = nil
			a.bookSearchQuery = ""
			a.setNativePages(pages, session.Position())
			a.reader = session
			if hasRestore {
				a.pendingLandBlock, a.pendingLandOffset = restoreBlock, restoreOffset
				a.hasLandBlock = true
				a.hasPendingScroll = false
				a.readerScroll.Y = 0
				a.setAnchor(restoreBlock, restoreOffset)
			} else {
				a.setAnchor(0, 0)
			}
			a.hasLayoutKey = false
			a.lastLayoutKey = layoutKey{}
			a.flowCache = flowLayoutCache{}
			a.hasLastScrollAnchor = false
			a.preserveLandAnchor = false
			a.lastScrollAnchor = 0
			a.hasSavedAnchor = true
			a.savedAnchorBlock, a.savedAnchorOffset = a.readerBlock, a.readerOffset
			a.progressDirty = false
			a.lastProgressWrite = time.Time{}
			a.marks = marks
			a.notes = notes
			a.convID, a.chat, a.convos = convID, chat, convs
			a.settingsOpen = false
			a.busy, a.status = false, a.bgm().StatusReaderLoaded()
		})
	}()
}

func (a *App) stepPrev(effCols int) {
	session := a.reader
	if a.busy || session == nil {
		return
	}
	position := session.Position()
	if a.page.Fixed != nil {
		if prev := a.fixedPrevIndex(session, position, a.pageRTL(), a.fixedLandscape); prev >= 0 {
			a.moveReaderAt(prev, false)
		}
		return
	}
	if !isBitmapFormat(session.Book.Format) {
		if a.usesSpreads(effCols) && a.spreadIdx > 0 {
			a.spreadIdx--
			return
		}
		if target, ok := session.NextLinear(position, -1); ok {
			a.moveReaderAt(target, a.usesSpreads(effCols))
		}
		return
	}
	if position <= 0 {
		return
	}
	step := max(1, effCols)
	a.moveReaderAt(max(0, position-step), false)
}

func (a *App) stepNext(effCols int) {
	session := a.reader
	if a.busy || session == nil {
		return
	}
	position := session.Position()
	if a.page.Fixed != nil {
		next := a.fixedNextIndex(session, position, a.fixedPlan)
		if next >= 0 {
			a.moveReaderAt(next, false)
		}
		return
	}
	if !isBitmapFormat(session.Book.Format) {
		if a.usesSpreads(effCols) && a.spreadIdx+1 < a.spreadTotal {
			a.spreadIdx++
			return
		}
		if target, ok := session.NextLinear(position, 1); ok {
			a.moveReaderAt(target, false)
		}
		return
	}
	step := max(1, effCols)
	if position+step < session.Count {
		a.moveReaderAt(position+step, false)
	}
}

func loadSpreadPages(session *render.Session, start, cols int) ([]*render.NativePage, error) {
	first, err := session.NativePage(start)
	if err != nil {
		return nil, err
	}
	pages := []*render.NativePage{first}
	if first.Fixed != nil {
		// Fixed-layout pages may form a two-page spread with the next fixed
		// spine item; the view decides pairing from rendition:spread and the
		// current window orientation.
		if start+1 < session.Count && session.Linear(start+1) {
			if meta, ok := session.FixedPageMeta(start + 1); ok && meta.Fixed {
				if next, nerr := session.NativePage(start + 1); nerr == nil {
					pages = append(pages, next)
				}
			}
		}
		return pages, nil
	}
	if !isBitmapFormat(session.Book.Format) || clampColumns(cols) <= 1 {
		return pages, nil
	}
	limit := min(start+clampColumns(cols), session.Count)
	for i := start + 1; i < limit; i++ {
		next, nerr := session.NativePage(i)
		if nerr != nil {
			break
		}
		pages = append(pages, next)
	}
	return pages, nil
}

func (a *App) moveReader(index int) { a.moveReaderTarget(index, 0, 0, false, false, "") }

func (a *App) moveReaderAt(index int, landAtEnd bool) {
	a.moveReaderTarget(index, 0, 0, false, landAtEnd, "")
}

func (a *App) moveReaderSearch(index int, query string) {
	a.moveReaderTarget(index, 0, 0, false, false, query)
}

func (a *App) moveReaderTarget(index, block, offset int, hasBlock, landAtEnd bool, query string) {
	if a.busy || a.reader == nil {
		return
	}
	session := a.reader
	if index < 0 || index >= session.Count {
		return
	}
	if a.window == nil {
		a.landAtEnd = landAtEnd
		a.pendingNav = &pendingNavigation{index: index, block: block, offset: offset, hasBlock: hasBlock, query: query}
		a.status = a.bgm().StatusSavingProgress()
		return
	}
	a.busy, a.status = true, a.bgm().StatusSavingProgress()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		moveErr := session.Move(a.ctx, index)
		if moveErr == nil {
			a.kickSync()
		}
		var pages []*render.NativePage
		var pageErr error
		if moveErr == nil {
			pages, pageErr = loadSpreadPages(session, index, a.columns)
		}
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if moveErr != nil {
				a.status = a.bgm().StatusProgressFailed(moveErr.Error())
				return
			}
			if pageErr != nil {
				a.status = a.bgm().StatusPageLoadFailed(pageErr.Error())
				return
			}
			if hasBlock || query != "" {
				a.applyNavigationTarget(pages, index, "", nil, block, offset, hasBlock, query)
				if landAtEnd {
					a.landAtEnd = true
				}
			} else {
				a.landAtEnd = landAtEnd
				a.readerScroll = ui.ScrollState{}
				a.hasLandBlock = false
				a.retryLandBlock = 0
				a.hasPendingSpread = false
				a.hasPendingScroll = false
				a.setNativePages(pages, index)
			}
			a.status = a.bgm().StatusReaderLoaded()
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

func (a *App) jumpLocator(loc core.Locator, query string) {
	if a.busy || a.reader == nil {
		return
	}
	index, block, off, hasBlock := a.locatorTarget(loc)
	a.pushReaderHistory()
	a.navigateReaderTarget(index, "", block, off, hasBlock, query, nil)
}

func (a *App) locatorTarget(loc core.Locator) (index, block, offset int, hasBlock bool) {
	session := a.reader
	if session == nil {
		return 0, 0, 0, false
	}
	index = markIndex(loc)
	if strings.TrimSpace(loc.CFI) != "" {
		if spine, b, off, err := session.Resolve(loc.CFI); err == nil {
			return spine, b, off, true
		}
	}
	return index, 0, 0, false
}

func (a *App) jumpReaderLocator(loc core.Locator, fragment string) {
	if a.busy || a.reader == nil {
		return
	}
	index, block, off, hasBlock := a.locatorTarget(loc)
	a.pushReaderHistory()
	if strings.TrimSpace(fragment) != "" {
		a.navigateReaderTarget(index, fragment, 0, 0, false, "", nil)
		return
	}
	a.navigateReaderTarget(index, "", block, off, hasBlock, "", nil)
}

func markIndex(loc core.Locator) int {
	if loc.Kind == "pdf" || loc.Kind == "cbz" || loc.Kind == "cbr" {
		return loc.Page
	}
	return loc.SpineIndex
}

func unitFor(format string, m locales.Messages) string {
	switch format {
	case "pdf", "cbz", "cbr":
		return m.ReaderUnitPage()
	case "txt", "mobi":
		return m.ReaderUnitSection()
	}
	return m.ReaderUnitChapter()
}

func unitLongFor(format string, m locales.Messages) string {
	switch format {
	case "pdf", "cbz", "cbr":
		return m.ReaderUnitPageLong()
	case "txt", "mobi":
		return m.ReaderUnitSectionLong()
	}
	return m.ReaderUnitChapterLong()
}

func (a *App) addBookmark() {
	session := a.reader
	if a.busy || session == nil {
		return
	}
	m := a.bgm()
	position := session.Position()
	unit := unitFor(session.Book.Format, m)
	label := m.ReaderBookmarkDefaultLabel(unit, position+1)
	loc := a.currentLocator()
	a.busy, a.status = true, m.StatusSavingBookmark()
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
				a.status = a.bgm().StatusBookmarkSaveFailed(err.Error())
				return
			}
			if loadErr == nil {
				a.marks = marks
			}
			a.panel = "marks"
			a.status = a.bgm().StatusBookmarkSaved(label)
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
				a.status = a.bgm().StatusBookmarkDeleteFailed(err.Error())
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
				a.status = a.bgm().StatusSearchFailed(err.Error())
				return
			}
			a.bookHits = filtered
			a.bookSearchQuery = query
			a.status = a.bgm().StatusBookSearchCount(len(filtered))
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
	m := a.bgm()
	unit := unitLongFor(session.Book.Format, m)
	a.askAIWith(m.ReaderAISummaryPrompt(unit), m.ReaderAISummaryTitle(unit), true, false)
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
	loc := a.currentLocator()
	a.busy, a.aiBusy = true, true
	a.status = a.bgm().StatusAISummarizing()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		contextText, _ := a.currentSectionContext(session.Book.ID, chunkID)
		var err error
		var summary ai.SectionSummary
		if strings.TrimSpace(contextText) == "" {
			err = fmt.Errorf("%s", a.bgm().StatusAINoText())
		} else {
			summary, err = cfg.Summarize(a.ctx, contextText)
		}
		var notes []core.Annotation
		if err == nil {
			ann := core.Annotation{
				BookID:  session.Book.ID,
				Locator: loc,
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
				a.status = a.bgm().StatusAISummaryFailed(err.Error())
				return
			}
			if notes != nil {
				a.notes = notes
			}
			a.panel = "notes"
			a.status = a.bgm().StatusAISummarySaved()
		})
	}()
}

// noteSummaryTitle flattens a note into a short single-line label.
func noteSummaryTitle(text string, limit int, m locales.Messages) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return m.ReaderNoteEmpty()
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
	position := session.Position()
	chunkID := strconv.Itoa(position)
	baseLocation := a.currentLocator()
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
		if baseLocation.CFI != "" {
			for i := range citations {
				if citations[i].ChunkID == chunkID {
					citations[i].CFI = baseLocation.CFI
				}
			}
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
				a.status = a.bgm().StatusAIFailed(err.Error())
				return
			}
			a.convID, a.chat = convID, chat
			if len(a.convos) == 0 {
				a.convos = []core.Conversation{{ID: convID}}
			}
			if clearDraft {
				a.aiQuestion = ""
			}
			a.status = a.bgm().StatusAIAnswered()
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
				a.status = a.bgm().StatusEmbeddingIndex(len(missing))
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
		label := a.bgm().ReaderAIExcerpt(strconv.Itoa(len(citations) + 1))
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
		Locator: a.currentLocator(),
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
	a.busy, a.status = true, a.bgm().StatusSavingNote()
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
				a.status = a.bgm().StatusNoteSaveFailed(err.Error())
				return
			}
			if loadErr == nil {
				a.notes = notes
			}
			a.draftNote, a.editNoteID = "", ""
			a.status = a.bgm().StatusNoteSaved()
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
				a.status = a.bgm().StatusNoteDeleteFailed(err.Error())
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
				a.status = a.bgm().StatusExportFailed(err.Error())
				return
			}
			a.status = a.bgm().StatusExportedTo(path)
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

func noteColorName(color string, m locales.Messages) string {
	switch color {
	case "green":
		return m.ReaderNoteColorGreen()
	case "blue":
		return m.ReaderNoteColorBlue()
	case "pink":
		return m.ReaderNoteColorPink()
	}
	return m.ReaderNoteColorYellow()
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

func themeName(theme string, m locales.Messages) string {
	switch theme {
	case "light":
		return m.ReaderThemeLight()
	case "dark":
		return m.ReaderThemeDark()
	case "sepia":
		return m.ReaderThemeSepia()
	case "eink":
		return m.ReaderThemeEink()
	}
	return m.ReaderThemeAuto()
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

func fontName(font string, m locales.Messages) string {
	switch font {
	case "sans":
		return m.ReaderFontSans()
	case "kai":
		return m.ReaderFontKai()
	case "mono":
		return m.ReaderFontMono()
	}
	return m.ReaderFontSerif()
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

func leadingKey(leading float64) string {
	switch {
	case leading <= 1.6 && leading > 0:
		return "tight"
	case leading >= 2.2:
		return "relaxed"
	}
	return "normal"
}

func nextLeading(leading float64) float64 {
	for i, value := range leadingOrder {
		if leadingKey(value) == leadingKey(leading) {
			return leadingOrder[(i+1)%len(leadingOrder)]
		}
	}
	return 0
}

func (a *App) setFontSize(px float64) {
	px = clampFontSize(px)
	a.fontSize = px
	a.scale = clampFontScale(px / 18.0)
	a.fontSizeDraft = formatFontSize(px)
	a.fontSizeDraftFor = px
	a.fontSlider = px
	a.styleN++
	css := render.ReaderCSS(a.scale, a.theme, a.font, a.leading, a.writingMode == "vertical")
	if a.reader != nil {
		a.reader.SetCSS(css)
		a.reader.SetZoom(a.scale)
		a.reader.SetReaderColors(a.theme, a.lastReaderBg, a.lastReaderFg, a.publisherStyles)
	}
	if a.storage != nil {
		scale := a.scale
		a.jobs.Add(1)
		go func() {
			defer a.jobs.Done()
			_ = a.storage.SetSyncedSetting(a.ctx, "reader.font_size", formatFontSize(px))
			_ = a.storage.SetSyncedSetting(a.ctx, "reader.font_scale", strconv.FormatFloat(scale, 'g', -1, 64))
			a.kickSync()
		}()
	}
}

func (a *App) changeStyle(scale float64, theme, font string, leading float64) {
	prevTheme := a.theme
	prevScale := a.scale
	a.scale = clampFontScale(scale)
	if a.scale != prevScale && a.reader != nil && isBitmapFormat(a.reader.Book.Format) {
		// PDF/comic zoom changes should not overwrite custom reflowable font size.
	} else if a.scale != prevScale {
		a.fontSize = clampFontSize(math.Round(a.scale * 18))
		a.fontSizeDraft = formatFontSize(a.fontSize)
		a.fontSizeDraftFor = a.fontSize
		a.fontSlider = a.fontSize
	}
	a.theme = theme
	a.font = font
	a.leading = leading
	a.styleN++
	css := render.ReaderCSS(a.scale, a.theme, a.font, a.leading, a.writingMode == "vertical")
	if a.reader != nil {
		a.reader.SetCSS(css)
		a.reader.SetZoom(a.scale)
		if theme != prevTheme {
			a.reader.SetReaderColors(a.theme, "", "", a.publisherStyles)
		} else {
			a.reader.SetReaderColors(a.theme, a.lastReaderBg, a.lastReaderFg, a.publisherStyles)
		}
	}
	a.reloadNativePage()
	if theme != prevTheme {
		a.reloadFlowablePage()
	}
	scale, theme, font, leading = a.scale, a.theme, a.font, a.leading
	if a.storage == nil {
		return
	}
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.font_scale", strconv.FormatFloat(scale, 'g', -1, 64))
		if a.fontSize >= 12 && a.fontSize <= 36 {
			_ = a.storage.SetSyncedSetting(a.ctx, "reader.font_size", formatFontSize(a.fontSize))
		}
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.theme", theme)
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.font", font)
		_ = a.storage.SetSyncedSetting(a.ctx, "reader.line_height", strconv.FormatFloat(leading, 'g', -1, 64))
		a.kickSync()
	}()
}

// setPublisherStyles toggles book foreground/background colors locally. The
// preference is stored with SetSetting (not synced) and immediately rebuilds
// the current reflowable page so contrast-filtered colors take effect.
func (a *App) setPublisherStyles(on bool) {
	if a.publisherStyles == on {
		return
	}
	a.publisherStyles = on
	if a.storage != nil {
		v := "0"
		if on {
			v = "1"
		}
		_ = a.storage.SetSetting(a.ctx, "reader.publisher_styles", v)
	}
	if a.reader != nil {
		a.reader.SetReaderColors(a.theme, a.lastReaderBg, a.lastReaderFg, on)
		a.styleN++
		a.reloadFlowablePage()
	}
}

// setPublisherFonts toggles embedded/book font usage locally. The
// preference is stored with SetSetting (not synced) and rebuilds the
// current reflowable page so NativeBlock/NativeSpan families are resolved
// again.
func (a *App) setPublisherFonts(on bool) {
	if a.publisherFonts == on {
		return
	}
	a.publisherFonts = on
	if a.storage != nil {
		v := "0"
		if on {
			v = "1"
		}
		_ = a.storage.SetSetting(a.ctx, "reader.publisher_fonts", v)
	}
	if a.reader != nil {
		a.reader.SetPublisherFonts(on)
		a.styleN++
		a.reloadFlowablePage()
	}
}

// reloadFlowablePage rebuilds the current text-format page synchronously after
// color policy or theme changes. Bitmap pages are handled by reloadNativePage.
func (a *App) reloadFlowablePage() {
	session := a.reader
	if session == nil || isBitmapFormat(session.Book.Format) || a.busy {
		return
	}
	pos := session.Position()
	pages, err := loadSpreadPages(session, pos, a.columns)
	if err != nil {
		return
	}
	savedSpread := a.spreadIdx
	a.setNativePages(pages, pos)
	a.spreadIdx = savedSpread
}

func (a *App) setColumns(n int) {
	cols := clampColumns(n)
	if clampColumns(a.columns) == cols {
		return
	}
	a.columns = cols
	if cols == 1 {
		a.spreadIdx = 0
		a.spreadTotal = 1
		a.landAtEnd = false
	}
	if a.reader != nil && isBitmapFormat(a.reader.Book.Format) {
		a.reloadNativePage()
	}
	if a.storage != nil {
		a.jobs.Add(1)
		go func() {
			defer a.jobs.Done()
			_ = a.storage.SetSyncedSetting(a.ctx, "reader.columns", strconv.Itoa(cols))
			a.kickSync()
		}()
	}
}

func (a *App) closeBook() {
	a.stopReadAloud()
	a.stopAllMedia()
	a.flushProgress()
	readerSession := a.reader
	session := a.active.Swap(nil)
	if session == nil {
		session = readerSession
	}
	a.reader = nil
	a.panel = ""
	a.sliderFor, a.sliderPos = -1, 0
	a.marks = nil
	a.notes = nil
	a.draftNote, a.noteColor, a.editNoteID = "", "", ""
	a.bookQuery, a.bookHits, a.bookSearch = "", nil, false
	a.bookSearchQuery = ""
	a.convID, a.chat, a.aiQuestion, a.aiBusy = "", nil, "", false
	a.page = render.NativePage{}
	a.pageImage = nil
	a.spreadPages = nil
	a.spreadStart = 0
	a.spreadIdx = 0
	a.spreadTotal = 1
	a.lastEffCols = 0
	a.landAtEnd = false
	a.pageCache = pagePaginationCache{}
	a.blockImages = nil
	a.readerScroll = ui.ScrollState{}
	a.readerHistory = nil
	a.pendingNav = nil
	a.hasLandBlock = false
	a.pendingLandOffset = 0
	a.retryLandBlock = 0
	a.retryLandOffset = 0
	a.hasPendingSpread = false
	a.hasPendingScroll = false
	a.hasReaderAnchor = false
	a.readerBlock, a.readerOffset = 0, 0
	a.hasLayoutKey = false
	a.lastLayoutKey = layoutKey{}
	a.flowCache = flowLayoutCache{}
	a.hasLastScrollAnchor = false
	a.preserveLandAnchor = false
	a.lastScrollAnchor = 0
	a.hasSavedAnchor = false
	a.progressDirty = false
	a.lastProgressWrite = time.Time{}
	a.footnoteOpen = false
	a.footnoteBlocks = nil
	a.footnoteTitle = ""
	a.settingsOpen = false
	a.lastReaderBg = ""
	a.lastReaderFg = ""
	a.refreshShelfData()
	a.status = ""
	if session != nil {
		a.releaseSession(session)
	}
}

func (a *App) releaseSession(session *render.Session) {
	a.busy = true
	if a.window == nil {
		err := session.Close()
		a.busy = false
		if a.status == "" {
			a.status = a.bgm().StatusReturnedToShelf()
		}
		if err != nil {
			a.status = a.bgm().StatusCloseReaderFailed(err.Error())
		}
		return
	}
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := session.Close()
		a.window.Update(func() {
			a.busy = false
			if a.status == "" {
				a.status = a.bgm().StatusReturnedToShelf()
			}
			if err != nil {
				a.status = a.bgm().StatusCloseReaderFailed(err.Error())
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
				a.status = a.bgm().StatusShelfRenameFailed(err.Error())
				return
			}
			for i := range a.marks {
				if a.marks[i].ID == id {
					a.marks[i].Label = label
				}
			}
			a.editMark = ""
			a.status = a.bgm().StatusBookmarkRenamed()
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
		title := a.bgm().ReaderAINewChatTitle(time.Now().Format("15:04"))
		conv, err := a.storage.CreateConversation(a.ctx, session.Book.ID, title)
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusChatCreateFailed(err.Error())
				return
			}
			a.convID, a.chat, a.aiLive = conv.ID, nil, ""
			a.convos = append([]core.Conversation{conv}, a.convos...)
			a.streamMu.Lock()
			a.streamText = ""
			a.streamMu.Unlock()
			a.status = a.bgm().StatusChatCreated()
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
				a.status = a.bgm().StatusChatLoadFailed(err.Error())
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
	prevTheme := a.theme
	prevWritingMode := normalizeWritingModePref(a.writingMode)
	prevFixedFit := a.fixedFitMode()
	scale, fontSize, theme, font, leading, columns := a.scale, a.resolvedFontSize(), a.theme, a.font, a.leading, clampColumns(a.columns)
	writingMode := prevWritingMode
	fixedFit := prevFixedFit
	if v, err := a.storage.Setting(a.ctx, "reader.font_size"); err == nil {
		if px, perr := strconv.ParseFloat(v, 64); perr == nil && px >= 12 && px <= 36 {
			fontSize = clampFontSize(px)
			scale = clampFontScale(fontSize / 18.0)
		}
	} else if v, err := a.storage.Setting(a.ctx, "reader.font_scale"); err == nil {
		if f, perr := strconv.ParseFloat(v, 64); perr == nil {
			scale = clampFontScale(f)
			fontSize = clampFontSize(math.Round(scale * 18))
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
	if v, ok := loadWritingModePref(a.ctx, a.storage); ok {
		writingMode = v
	}
	if v, err := a.storage.Setting(a.ctx, "reader.columns"); err == nil {
		if c, perr := strconv.Atoi(v); perr == nil {
			columns = clampColumns(c)
		}
	}
	if v, err := a.storage.Setting(a.ctx, "reader.fixed_fit"); err == nil {
		fixedFit = normalizeFixedFit(v)
	}
	if scale == a.scale && fontSize == a.resolvedFontSize() && theme == a.theme && font == a.font && leading == a.leading && writingMode == prevWritingMode && columns == clampColumns(a.columns) && fixedFit == prevFixedFit {
		return
	}
	a.scale, a.fontSize, a.theme, a.font, a.leading, a.writingMode, a.columns = scale, fontSize, theme, font, leading, writingMode, columns
	a.fixedFit = fixedFit
	a.fontSizeDraft = formatFontSize(fontSize)
	a.fontSizeDraftFor = fontSize
	a.fontSlider = fontSize
	a.styleN++
	css := render.ReaderCSS(scale, theme, font, leading, writingMode == "vertical")
	a.reader.SetCSS(css)
	a.reader.SetZoom(scale)
	if theme != prevTheme {
		a.reader.SetReaderColors(theme, "", "", a.publisherStyles)
	} else {
		a.reader.SetReaderColors(theme, a.lastReaderBg, a.lastReaderFg, a.publisherStyles)
	}
	a.reloadNativePage()
	if theme != prevTheme || writingMode != prevWritingMode || (fixedFit != prevFixedFit && a.page.Fixed != nil) {
		a.reloadFlowablePage()
	}
}

// reloadNativePage re-renders bitmap formats after a style, zoom, or spread change.
func (a *App) reloadNativePage() {
	session := a.reader
	if session == nil || !isBitmapFormat(session.Book.Format) || a.busy {
		return
	}
	start := session.Position()
	cols := a.columns
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		pages, err := loadSpreadPages(session, start, cols)
		a.window.Update(func() {
			if a.ctx.Err() != nil || a.reader != session {
				return
			}
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusPageLoadFailed(err.Error())
				return
			}
			a.setNativePages(pages, start)
		})
	}()
}

// setNativePage binds a single decoded page into MyGo image sources.
func (a *App) setNativePage(page *render.NativePage) {
	pos := 0
	if a.reader != nil {
		pos = a.reader.Position()
	}
	a.setNativePages([]*render.NativePage{page}, pos)
}

// setNativePages binds decoded page-level (1..3 bitmap spread) and inline
// block images into MyGo GPU/SVG image sources so frames never re-decode.
func (a *App) setNativePages(pages []*render.NativePage, start int) {
	a.pageImage = nil
	a.spreadPages = nil
	a.fixedPages = nil
	a.fixedPlan = newFixedSpreadPlan()
	a.spreadStart = start
	a.pageGen++
	a.pageCache.valid = false
	if !a.landAtEnd {
		a.spreadIdx = 0
	}
	if len(pages) == 0 || pages[0] == nil {
		a.page = render.NativePage{}
		a.blockImages = nil
		return
	}
	if pages[0].Fixed != nil {
		for offset, p := range pages {
			if p == nil || p.Fixed == nil {
				continue
			}
			model := fixedPageModel{index: start + offset, page: p}
			if p.Image != nil {
				model.image = ui.NewBitmap(p.Image)
				p.Image = nil
			}
			model.blockImages = bindBlockImageSources(&p.Blocks)
			if p.Fixed.Background != nil {
				model.background = fixedImageSourceFromBlock(p.Fixed.Background)
			}
			a.fixedPages = append(a.fixedPages, model)
			if offset == 0 {
				a.page = *p
				a.blockImages = model.blockImages
				a.pageImage = model.image
				if model.image != nil {
					a.spreadPages = []ui.ImageSource{model.image}
				}
			}
		}
		if len(a.fixedPages) > 0 {
			return
		}
	}
	for _, p := range pages {
		if p == nil || p.Image == nil {
			continue
		}
		src := ui.NewBitmap(p.Image)
		p.Image = nil
		if a.pageImage == nil {
			a.pageImage = src
		}
		a.spreadPages = append(a.spreadPages, src)
	}
	page := pages[0]
	a.blockImages = bindBlockImageSources(&page.Blocks)
	a.page = *page
}

// bindBlockImageSources turns decoded block images and SVG blocks into MyGo
// image sources, clearing the raw payloads on the page blocks.
func bindBlockImageSources(blocks *[]render.NativeBlock) map[int]ui.ImageSource {
	var blockImgs map[int]ui.ImageSource
	if blocks == nil {
		return nil
	}
	for i := range *blocks {
		b := &(*blocks)[i]
		if b.Kind != "image" {
			continue
		}
		var src ui.ImageSource
		switch {
		case b.Image != nil:
			src = ui.NewBitmap(b.Image)
			b.Image = nil
		case len(b.SVG) > 0:
			if parsed, err := ui.ParseSVG(b.SVG); err == nil {
				src = parsed
			}
			b.SVG = nil
		}
		if src != nil {
			if blockImgs == nil {
				blockImgs = make(map[int]ui.ImageSource)
			}
			blockImgs[i] = src
		}
	}
	return blockImgs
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
				a.status = a.bgm().StatusChatDeleteFailed(err.Error())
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
			a.status = a.bgm().StatusChatDeleted()
		})
	}()
}
