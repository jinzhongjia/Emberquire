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
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) readerView() {
	c := ui.Current()
	session := a.reader
	a.tickReadAloud()
	m := a.m()
	position := session.Position()
	unit := unitFor(session.Book.Format, m)
	unitLong := unitLongFor(session.Book.Format, m)
	reflowable := !isBitmapFormat(session.Book.Format)
	fixed := a.page.Fixed != nil
	flowable := reflowable && !fixed
	viewW, viewH := a.readerCanvasSize()
	effCols := effectiveColumns(a.columns, viewW)
	_, _, _, _, _, layoutBase, layoutFamily, layoutLeading := a.readerStyleParams()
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
		layout := a.ensureVertical(viewW, viewH, effCols)
		block, off := a.anchorFromVertical(layout, effCols)
		a.setAnchor(block, off)
		a.scheduleProgress(false)
	} else if flowable && effCols >= 2 {
		cols := a.ensurePagination(viewW, viewH, effCols)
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
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(0, prevKey, func() {
			defer touch()
			if !a.busy && canPrev {
				a.stepPrev(effCols)
			}
		})
		c.OnShortcut(0, nextKey, func() {
			defer touch()
			if !a.busy && canNext {
				a.stepNext(effCols)
			}
		})
		c.OnShortcut(ui.Alt, ui.KeyLeft, func() {
			defer touch()
			if !a.busy && len(a.readerHistory) > 0 {
				a.readerBack()
			}
		})
		c.OnShortcut(0, ui.KeyHome, func() {
			defer touch()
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
			defer touch()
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
		defer touch()
		if a.footnoteOpen {
			a.footnoteOpen = false
			return
		}
		if !a.busy && !a.confirm.open {
			a.closeBook()
		}
	})
	t := c.Theme()
	p := paletteFor()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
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
		btn := ui.ButtonBase().Key(key).Label(label).Tooltip(label).Disabled(disabled).Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(7))
		ic := muted
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		switch {
		case active:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			btn.Background(style.Palette.Accent.Alpha(0.16))
			ic = style.Palette.Accent
		case btn.Pressed() && !disabled:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			btn.Background(controlHover)
			ic = fg
		case btn.Hovered() && !disabled:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			btn.Background(controlHover)
			ic = fg
		}
		btn.Children(func() {
			// TODO(mygo 1.0): .TextColor(ic) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon).Style(style.Width(15), style.Height(15), style.TextColor(ic))
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		return btn.Clicked()
	}

	textBtn := func(key string, icon *ui.SVG, text string, trailingIcon *ui.SVG, active, disabled bool) bool {
		btn := ui.ButtonBase().Key(key).Disabled(disabled).Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(4), style.Padding(4, 9), style.Radius(7))
		color := muted
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		switch {
		case active:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			btn.Background(style.Palette.Accent.Alpha(0.16))
			color = style.Palette.Accent
		case btn.Pressed() && !disabled:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			btn.Background(controlHover)
			color = fg
		case btn.Hovered() && !disabled:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			btn.Background(controlHover)
			color = fg
		}
		btn.Children(func() {
			if icon != nil {
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(icon).Style(style.Width(14), style.Height(14), style.TextColor(color))
			}
			if text != "" {
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(text).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(color), style.SingleLine(true))
			}
			if trailingIcon != nil {
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(trailingIcon).Style(style.Width(14), style.Height(14), style.TextColor(color))
			}
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		return btn.Clicked()
	}

	drawer := func(title string, width float32, rightBorder bool, headerExtra func(), build func()) {
		drawerBody := func() {
			// TODO(mygo 1.0): .Background(barBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(width), style.Height(style.Fill), style.NoShrink(true), style.Background(barBg)).Children(func() {
				ui.Row().Style(style.Padding(11, 14), style.Gap(6), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(fg), style.Grow(1), style.SingleLine(true))
					if headerExtra != nil {
						headerExtra()
					}
					if iconBtn("panel-close-"+a.panel, iconClose, m.ReaderClosePanel(), false, false) {
						a.panel = ""
					}
				})
				// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(chromeBorder))
				ui.ScrollView().Style(style.Grow(1)).Children(func() {
					ui.Column().Style(style.Gap(6), style.Padding(12)).Children(build)
				})
			})
		}
		if rightBorder {
			drawerBody()
			// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(chromeBorder))
		} else {
			// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(chromeBorder))
			drawerBody()
		}
	}

	// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(bg)).Children(func() {
		// Minimalist unified top bar harmonized with the reading surface.
		var settingsAnchor ui.Element
		// TODO(mygo 1.0): .Height(topBarH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(barBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(leftPad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(topBarH), style.NoShrink(true), style.Background(barBg), style.Padding(0, 14, 0, leftPad), style.Gap(6), style.Align(style.Center)).DragWindow().Children(func() {
			if textBtn("back", iconBack, m.CommonBackToShelf(), nil, false, a.busy) {
				a.closeBook()
			}
			if len(a.readerHistory) > 0 {
				if textBtn("reader-history-back", iconChevronLeft, m.ReaderBack(), nil, false, a.busy) {
					a.readerBack()
				}
			}
			// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(1), style.Height(16), style.Background(chromeBorder), style.Margin(0, 4))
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

			ui.Row().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(0, 12)).Children(func() {
				// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(session.Book.Title).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true)).Tooltip(session.Book.Title)
			})

			if iconBtn("find", iconSearch, m.ReaderFindInBook(), a.panel == "find", false) {
				a.togglePanel("find")
			}
			if textBtn("ai", iconAI, m.ReaderAI(), nil, a.panel == "ai", false) {
				a.togglePanel("ai")
			}
			settingsAnchor = ui.ButtonBase().Key("settings").Label(m.ReaderSettings()).Tooltip(m.ReaderSettingsTooltip()).Style(style.Width(32), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(7))
			aaColor := muted
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			switch {
			case a.settingsOpen:
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				settingsAnchor.Background(style.Palette.Accent.Alpha(0.16))
				aaColor = style.Palette.Accent
			case settingsAnchor.Hovered():
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				settingsAnchor.Background(controlHover)
				aaColor = fg
			}
			settingsAnchor.Children(func() {
				// TODO(mygo 1.0): .TextColor(aaColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Aa").Style(style.FontSize(14), style.FontWeight(600), style.TextColor(aaColor))
			})
			// TODO(mygo 1.0): this handler changes a.settingsOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			settingsAnchor.OnClick(func() {
				defer touch()
				a.settingsOpen = !a.settingsOpen
			})
			moreBtn := ui.ButtonBase().Key("reader-more").Label(m.CommonMoreActions()).Tooltip(m.CommonMoreActions()).Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(7))
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if moreBtn.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				moreBtn.Background(controlHover)
			}
			moreBtn.Children(func() {
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(iconMore).Style(style.Width(15), style.Height(15), style.TextColor(muted))
			})
			moreBtn.PopoverMenuButton(func(menu *ui.Menu) {
				menu.Item(m.ReaderFindInBook()).OnClick(func() {
					defer touch()
					a.togglePanel("find")
				})
				menu.Item(m.ReaderBookmarkThis(unitLong)).Disabled(a.busy).OnClick(func() {
					defer touch()
					a.addBookmark()
				})
				menu.Separator()
				readAloudLabel := m.ReaderReadAloud()
				if a.readAloud != nil {
					readAloudLabel = m.ReaderStopReadAloud()
				}
				menu.Item(readAloudLabel).Disabled(a.busy).OnClick(func() {
					defer touch()
					a.toggleReadAloud()
				})
				menu.Item(m.BookInfoEllipsis()).OnClick(func() {
					defer touch()
					a.openBookInfo(session.Book.ID)
				})
				menu.Separator()
				menu.Item(m.ReaderExportNotes()).Disabled(a.busy).OnClick(func() {
					defer touch()
					a.exportNotes()
				})
			}, appleMenuOpts(p))
		})
		// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(chromeBorder))

		// Apple Books-style visual Aa typography popover.
		// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.settingsOpen in a *ui.Signal and pass it
		ui.PopoverBase(settingsAnchor, &a.settingsOpen, func(panel ui.Element) {
			styleApplePopover(panel, p)
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .MarginTop is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
			panel.AttachTo(settingsAnchor, style.AnchorBottomEnd, style.AnchorTopEnd).MarginTop(8).Width(280).Gap(14)
			panel.Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if fixed {
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(m.ReaderFixedFit()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Background(style.Palette.Surface), style.Radius(8), style.Padding(3), style.Gap(2)).Children(func() {
							for _, opt := range []struct {
								id, label, key string
							}{
								{"page", m.ReaderFitPage(), "fit-page"},
								{"width", m.ReaderFitWidth(), "fit-width"},
							} {
								o := opt
								active := a.fixedFitMode() == o.id
								bgCol := style.Transparent
								fgCol := style.Palette.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = style.Palette.Text
								}
								el := ui.ButtonBase().Key(o.key).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(5, 0), style.Background(bgCol), style.Radius(6))
								if active {
									// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(o.label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fgCol))
								})
								el.OnClick(func() {
									defer touch()
									a.setFixedFit(o.id)
								})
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
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Row().Style(style.Align(style.Center)).Children(func() {
							ui.Text(m.ReaderFontSize()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
							ui.Spacer()
							ui.Text(formatFontSize(curSize)+" px").Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						})
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							dec := ui.ButtonBase().Key("font-down").Disabled(a.busy || curSize <= 12).Style(style.Width(44), style.Height(30), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Palette.Surface), style.Radius(8))
							// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
							if dec.Hovered() && !a.busy && curSize > 12 {
								// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
								dec.Background(style.Palette.SurfaceHover)
							}
							dec.Children(func() {
								ui.Text("A−").Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text))
							})
							dec.OnClick(func() {
								defer touch()
								a.setFontSize(math.Floor(curSize - 0.01))
							})
							ui.Row().Style(style.Grow(1), style.Height(30), style.Gap(5), style.Align(style.Center)).Children(func() {
								// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.fontSizeDraft in a *ui.Signal and pass it
								in := ui.TextInput(&a.fontSizeDraft).Key("font-size-input").Label(m.ReaderFontSize()).Style(style.Grow(1), style.Height(30), style.FontSize(12.5), style.TextAlign(style.Center))
								// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
								// TODO(mygo 1.0): FocusLeft() is gone: run the code in .OnFocusLeave(func() { … })
								if in.Submitted() || in.FocusLeft() {
									applyDraft()
								}
								ui.Text("px").Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
							})
							inc := ui.ButtonBase().Key("font-up").Disabled(a.busy || curSize >= 36).Style(style.Width(44), style.Height(30), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Palette.Surface), style.Radius(8))
							// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
							if inc.Hovered() && !a.busy && curSize < 36 {
								// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
								inc.Background(style.Palette.SurfaceHover)
							}
							inc.Children(func() {
								ui.Text("A+").Style(style.FontSize(15), style.FontWeight(600), style.TextColor(style.Palette.Text))
							})
							inc.OnClick(func() {
								defer touch()
								a.setFontSize(math.Ceil(curSize + 0.01))
							})
						})
						// TODO(mygo 1.0): ui.Slider takes a signal in 1.0, not a pointer: keep a.fontSlider in a *ui.Signal and pass it
						// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
						if ui.Slider(&a.fontSlider, 12, 36).Style(style.Width(style.Fill)).Changed() {
							a.setFontSize(math.Round(a.fontSlider))
						}
					})
				} else {
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(m.ReaderZoom()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Background(style.Palette.Surface), style.Radius(10), style.Padding(3), style.Align(style.Center)).Children(func() {
							dec := ui.ButtonBase().Key("font-down").Disabled(a.busy || a.scale <= 0.6).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(6, 0), style.Radius(7))
							// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
							if dec.Hovered() && !a.busy && a.scale > 0.6 {
								// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
								dec.Background(style.Palette.SurfaceHover)
							}
							dec.Children(func() {
								ui.Text("A−").Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text))
							})
							dec.OnClick(func() {
								defer touch()
								a.changeStyle(a.scale-0.1, a.theme, a.font, a.leading)
							})
							ui.Textf("%.0f%%", a.scale*100).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Width(46), style.TextAlign(style.Center))
							inc := ui.ButtonBase().Key("font-up").Disabled(a.busy || a.scale >= 2).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(6, 0), style.Radius(7))
							// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
							if inc.Hovered() && !a.busy && a.scale < 2 {
								// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
								inc.Background(style.Palette.SurfaceHover)
							}
							inc.Children(func() {
								ui.Text("A+").Style(style.FontSize(15), style.FontWeight(600), style.TextColor(style.Palette.Text))
							})
							inc.OnClick(func() {
								defer touch()
								a.changeStyle(a.scale+0.1, a.theme, a.font, a.leading)
							})
						})
					})
				}

				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if !fixed {
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(m.ReaderPageLayout()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Background(style.Palette.Surface), style.Radius(8), style.Padding(3), style.Gap(2)).Children(func() {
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
								bgCol := style.Transparent
								fgCol := style.Palette.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = style.Palette.Text
								}
								el := ui.ButtonBase().Key(fmt.Sprintf("cols-%d", o.cols)).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(5, 0), style.Background(bgCol), style.Radius(6))
								if active {
									// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(o.label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fgCol))
								})
								el.OnClick(func() {
									defer touch()
									a.setColumns(o.cols)
								})
							}
						})
					})
				}

				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if flowable {
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(m.ReaderWritingMode()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Background(style.Palette.Surface), style.Radius(8), style.Padding(3), style.Gap(2)).Children(func() {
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
								bgCol := style.Transparent
								fgCol := style.Palette.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = style.Palette.Text
								}
								el := ui.ButtonBase().Key("writing-"+o.id).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(5, 0), style.Background(bgCol), style.Radius(6))
								if active {
									// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(o.label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fgCol))
								})
								el.OnClick(func() {
									defer touch()
									a.setWritingMode(o.id)
								})
							}
						})
					})
				}

				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if flowable {
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Row().Style(style.Align(style.Center)).Children(func() {
							ui.Text(m.ReaderAppearance()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
							ui.Spacer()
							ui.Text(m.ReaderThemeLabel(themeName(a.theme, m))).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						})
						swatches := []struct {
							id, tip string
							bg, fg  style.Color
						}{
							{"", m.ReaderThemeAuto(), style.Palette.Background, style.Palette.Text},
							{"light", m.ReaderThemeLight(), style.Hex("#fcfcfb"), style.Hex("#1d1d1f")},
							{"sepia", m.ReaderThemeSepia(), style.Hex("#f7f1e3"), style.Hex("#3d3226")},
							{"dark", m.ReaderThemeDark(), style.Hex("#141416"), style.Hex("#dcdce0")},
							{"eink", m.ReaderThemeEink(), style.Hex("#ffffff"), style.Hex("#000000")},
						}
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							for _, sw := range swatches {
								s := sw
								active := a.theme == s.id
								border := p.PopoverBorder
								bw := float32(1)
								if active {
									border = style.Palette.Accent
									bw = 2
								}
								// TODO(mygo 1.0): .Background(s.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								// TODO(mygo 1.0): .Border(border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								el := ui.ButtonBase().Key("theme-"+s.id).Tooltip(s.tip).Label(s.tip).Style(style.Grow(1), style.Height(34), style.Align(style.Center), style.Justify(style.Center), style.Background(s.bg), style.BorderWidth(bw), style.BorderColor(border), style.Radius(8))
								el.Children(func() {
									// TODO(mygo 1.0): .TextColor(s.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text("Aa").Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(s.fg))
								})
								el.OnClick(func() {
									defer touch()
									a.changeStyle(a.scale, s.id, a.font, a.leading)
								})
							}
						})
					})

					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(m.ReaderFont()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Gap(6)).Children(func() {
							for _, f := range []struct{ id, label string }{
								{"serif", m.ReaderFontSerif()},
								{"sans", m.ReaderFontSans()},
								{"kai", m.ReaderFontKai()},
								{"mono", m.ReaderFontMono()},
							} {
								item := f
								active := a.font == item.id || (a.font == "" && item.id == "serif")
								bgCol := style.Palette.Surface
								fgCol := style.Palette.Text
								borderCol := style.Transparent
								if active {
									bgCol = style.Palette.Accent.Alpha(0.14)
									fgCol = style.Palette.Accent
									borderCol = style.Palette.Accent
								}
								el := ui.ButtonBase().Key("font-"+item.id).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(6, 0), style.Background(bgCol), style.BorderWidth(1), style.BorderColor(borderCol), style.Radius(8))
								el.Children(func() {
									// TODO(mygo 1.0): .Font(nativeFontFamily(item.id)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(item.label).Style(style.Font(nativeFontFamily(item.id)), style.FontSize(12.5), style.FontWeight(500), style.TextColor(fgCol))
								})
								el.OnClick(func() {
									defer touch()
									a.changeStyle(a.scale, a.theme, item.id, a.leading)
								})
							}
						})
					})

					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(m.ReaderLineHeight()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Background(style.Palette.Surface), style.Radius(8), style.Padding(3), style.Gap(2)).Children(func() {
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
								bgCol := style.Transparent
								fgCol := style.Palette.TextMuted
								if active {
									bgCol = p.Elevated
									fgCol = style.Palette.Text
								}
								el := ui.ButtonBase().Key("leading-"+o.key).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(5, 0), style.Background(bgCol), style.Radius(6))
								if active {
									// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
									el.Shadow(0, 1, 3, 0, p.ShadowSubtle)
								}
								el.Children(func() {
									ui.Text(o.label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fgCol))
								})
								el.OnClick(func() {
									defer touch()
									a.changeStyle(a.scale, a.theme, a.font, o.value)
								})
							}
						})
					})

					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							ui.Column().Style(style.Gap(1), style.Grow(1)).Children(func() {
								ui.Text(m.ReaderPublisherStyles()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text))
								ui.Text(m.ReaderPublisherStylesSub()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							})
							on := a.publisherStyles
							// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
							// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
							// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
							if ui.Switch(&on).Key("toggle-publisher-styles").Label(m.ReaderPublisherStyles()).Changed() {
								a.setPublisherStyles(on)
							}
						})
					})

					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							ui.Column().Style(style.Gap(1), style.Grow(1)).Children(func() {
								ui.Text(m.ReaderPublisherFonts()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text))
								ui.Text(m.ReaderPublisherFontsSub()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							})
							on := a.publisherFonts
							// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
							// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
							// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
							if ui.Switch(&on).Key("toggle-publisher-fonts").Label(m.ReaderPublisherFonts()).Changed() {
								a.setPublisherFonts(on)
							}
						})
					})
				}
			})
		})

		// Main reading workspace: left drawer | edge-to-edge page | right AI drawer.
		ui.Row().Style(style.Grow(1), style.Align(style.Stretch)).Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch a.panel {
			case "toc":
				if len(session.TOC) > 0 {
					drawer(m.ReaderTOC(), 268, true, nil, func() {
						for i, entry := range session.TOC {
							e := entry
							active := e.Index == position
							label := strings.Repeat("　", e.Depth) + e.Label
							btn := ui.ButtonBase().Key(fmt.Sprintf("toc-%d", i)).Disabled(a.busy).Style(style.Width(style.Percent(100)), style.Direction(style.Horizontal), style.Align(style.Center), style.Padding(7, 10), style.Radius(7))
							color := fg
							weight := 400
							// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
							switch {
							case active:
								// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
								btn.Background(style.Palette.Accent.Alpha(0.14))
								color = style.Palette.Accent
								weight = 600
							case btn.Hovered():
								// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
								btn.Background(controlHover)
							}
							btn.Children(func() {
								// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(style.Weight(weight)), style.TextColor(color), style.SingleLine(true))
							})
							btn.OnClick(func() {
								defer touch()
								a.jumpReader(e.Index, e.Fragment)
							})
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
						// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(m.ReaderNoBookmarks()).Style(style.FontSize(12.5), style.TextColor(muted), style.Padding(8, 2))
					}
					for _, mark := range a.marks {
						mk := mark
						// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Border(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Style(style.Gap(6), style.Padding(8, 10), style.Background(bg), style.BorderWidth(1), style.BorderColor(chromeBorder), style.Radius(9)).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								jump := ui.ButtonBase().Key("mark-"+mk.ID).Disabled(a.busy).Style(style.Grow(1), style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(6))
								jump.Children(func() {
									ui.Icon(iconBookmark).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.Accent))
									// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(mk.Label).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
								})
								jump.OnClick(func() {
									defer touch()
									a.jumpLocator(mk.Locator, "")
								})
								if iconBtn("rename-"+mk.ID, iconEdit, m.ReaderRenameItem(mk.Label), a.editMark == mk.ID, a.busy) {
									a.editMark, a.markDraft = mk.ID, mk.Label
								}
								if iconBtn("unmark-"+mk.ID, iconTrash, m.ReaderDeleteItem(mk.Label), false, a.busy) {
									a.deleteBookmark(mk.ID)
								}
							})
							if a.editMark == mk.ID {
								// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.markDraft in a *ui.Signal and pass it
								ui.TextInput(&a.markDraft).Placeholder(m.ReaderBookmarkNamePlaceholder())
								ui.Row().Style(style.Gap(6), style.Justify(style.End)).Children(func() {
									// TODO(mygo 1.0): this handler changes a.editMark, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
									ui.Button(m.CommonCancel()).Key("rencancel-"+mk.ID).Style(style.FontSize(12), style.Padding(3, 8)).OnClick(func() {
										defer touch()
										a.editMark = ""
									})
									ui.PrimaryButton(m.CommonSave()).Key("rensave-"+mk.ID).Disabled(a.busy || a.markDraft == "").Style(style.FontSize(12), style.Padding(3, 8)).OnClick(func() {
										defer touch()
										a.renameBookmark(mk.ID)
									})
								})
							}
						})
					}
				})
			case "find":
				drawer(m.ReaderFindInBook(), 296, true, nil, func() {
					// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep a.bookQuery in a *ui.Signal and pass it
					el := ui.SearchField(&a.bookQuery).Placeholder(m.ReaderFindPlaceholder()).Label(m.ReaderFindInBook()).Style(style.Width(style.Percent(100)))
					// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
					if el.Submitted() && !a.busy && !a.bookSearch && strings.TrimSpace(a.bookQuery) != "" {
						a.searchBook()
					}
					ui.PrimaryButton(m.ReaderFindGo()).Key("find-go").Disabled(a.busy || a.bookSearch || strings.TrimSpace(a.bookQuery) == "").Style(style.Width(style.Percent(100)), style.FontSize(12.5), style.Padding(5, 10)).OnClick(func() {
						defer touch()
						a.searchBook()
					})
					if a.bookSearch {
						// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(m.ReaderFinding()).Style(style.FontSize(12.5), style.TextColor(muted))
					}
					for i, hit := range a.bookHits {
						h := hit
						// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Border(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						btn := ui.ButtonBase().Key(fmt.Sprintf("find-%d", i)).Disabled(a.busy).Style(style.Width(style.Percent(100)), style.Padding(8, 10), style.Background(bg), style.BorderWidth(1), style.BorderColor(chromeBorder), style.Radius(8), style.Direction(style.Horizontal), style.Align(style.Start))
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if btn.Hovered() {
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							btn.Background(controlHover)
						}
						btn.Children(func() {
							// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(h.Snippet).Style(style.FontSize(12), style.TextColor(fg), style.LineHeight(1.45), style.MaxLines(3))
						})
						btn.OnClick(func() {
							defer touch()
							if h.CFI != "" {
								a.jumpLocator(core.Locator{Kind: session.Book.Format, CFI: h.CFI, SpineIndex: h.Index()}, a.bookSearchQuery)
							} else {
								a.moveReaderSearch(h.Index(), a.bookSearchQuery)
							}
						})
					}
				})
			case "notes":
				drawer(m.ReaderNotes(), 304, true, nil, func() {
					// Composer card at top.
					// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(style.Gap(8), style.Padding(10), style.Background(bg), style.BorderWidth(1), style.BorderColor(chromeBorder), style.Radius(10)).Children(func() {
						// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.draftNote in a *ui.Signal and pass it
						ui.TextInput(&a.draftNote).Placeholder(m.ReaderNotePlaceholder()).Label(m.ReaderNoteLabel()).Style(style.Width(style.Percent(100)))
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							for _, col := range []string{"yellow", "green", "blue", "pink"} {
								cname := col
								selected := a.noteColor == cname || (a.noteColor == "" && cname == "yellow")
								ring := style.Transparent
								if selected {
									ring = fg.Alpha(0.7)
								}
								colorLabel := noteColorName(cname, m)
								dot := ui.ButtonBase().Key("note-color-"+cname).Label(m.ReaderNoteColorLabel(colorLabel)).Tooltip(colorLabel).Style(style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center), style.Radius(999), style.BorderWidth(1.5), style.BorderColor(ring))
								dot.Children(func() {
									// TODO(mygo 1.0): .Background(noteUIColor(cname)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Box().Style(style.Width(12), style.Height(12), style.Radius(999), style.Background(noteUIColor(cname)))
								})
								// TODO(mygo 1.0): this handler changes a.noteColor, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
								dot.OnClick(func() {
									defer touch()
									a.noteColor = cname
								})
							}
							ui.Spacer()
							// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
							if a.editNoteID != "" && ui.Button(m.CommonCancel()).Key("note-cancel").Style(style.FontSize(12), style.Padding(3, 8)).Clicked() {
								a.editNoteID, a.draftNote, a.noteColor = "", "", ""
							}
							saveLabel := m.CommonSave()
							if a.editNoteID != "" {
								saveLabel = m.CommonUpdate()
							}
							ui.PrimaryButton(saveLabel).Key("save-note").Disabled(a.busy).Style(style.FontSize(12), style.Padding(4, 11)).OnClick(func() {
								defer touch()
								a.addNote()
							})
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
						// TODO(mygo 1.0): this handler changes a.hideAINotes, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						ui.Button(label).Key("toggle-ai-notes").Style(style.FontSize(11.5), style.Padding(3, 8), style.Width(style.Percent(100))).OnClick(func() {
							defer touch()
							a.hideAINotes = !a.hideAINotes
						})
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
							// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(m.ReaderNoteAIHidden()).Style(style.FontSize(12.5), style.TextColor(muted), style.Padding(6, 2))
						} else {
							// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(m.ReaderNoNotes()).Style(style.FontSize(12.5), style.TextColor(muted), style.Padding(6, 2))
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
						// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Border(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Gap(8), style.Align(style.Stretch), style.Padding(8, 10), style.Background(bg), style.BorderWidth(1), style.BorderColor(chromeBorder), style.Radius(9)).Children(func() {
							// TODO(mygo 1.0): .Background(noteUIColor(n.Color)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Width(3), style.Background(noteUIColor(n.Color)), style.Radius(2))
							ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
								if n.Source == "ai" {
									ui.Text(m.ReaderNoteAIBadge()).Style(style.FontSize(10), style.FontWeight(600), style.TextColor(style.Palette.Accent))
								}
								jump := ui.ButtonBase().Key("note-"+n.ID).Disabled(a.busy).Style(style.Width(style.Percent(100)), style.Direction(style.Horizontal))
								jump.Children(func() {
									// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(title).Style(style.FontSize(12.5), style.TextColor(fg), style.LineHeight(1.45))
								})
								jump.OnClick(func() {
									defer touch()
									a.jumpLocator(n.Locator, "")
								})
								ui.Row().Style(style.Gap(2), style.Justify(style.End)).Children(func() {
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
			a.nativePageView()

			// Right-hand AI reading assistant inspector.
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.panel == "ai" {
				// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(chromeBorder))
				// TODO(mygo 1.0): .Background(barBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Width(340), style.Height(style.Fill), style.NoShrink(true), style.Background(barBg)).Children(func() {
					ui.Row().Style(style.Padding(11, 14), style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Icon(iconAI).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Accent))
						// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(m.ReaderAITitle()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(fg), style.Grow(1))
						if iconBtn("ai-new", iconPlus, m.ReaderAINewChat(), false, a.busy || a.aiBusy) {
							a.newChat()
						}
						if iconBtn("panel-close-ai", iconClose, m.ReaderAIClose(), false, false) {
							a.panel = ""
						}
					})
					// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(chromeBorder))

					if len(a.convos) > 1 {
						ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.NoShrink(true)).Children(func() {
							ui.Row().Style(style.Gap(6), style.Padding(8, 12, 4, 12)).Children(func() {
								for _, conv := range a.convos {
									cv := conv
									active := cv.ID == a.convID
									btn := ui.ButtonBase().Key("conv-"+cv.ID).Disabled(a.busy || a.aiBusy).Style(style.Padding(3, 9), style.Radius(999))
									if active {
										// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
										btn.Background(style.Palette.Accent.Alpha(0.16))
									} else {
										// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
										btn.Background(controlHover)
									}
									btn.Children(func() {
										cCol := muted
										if active {
											cCol = style.Palette.Accent
										}
										// TODO(mygo 1.0): .TextColor(cCol) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										ui.Text(truncateLabel(cv.Title, 10)).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(cCol), style.SingleLine(true))
									})
									btn.OnClick(func() {
										defer touch()
										a.selectChat(cv.ID)
									})
								}
							})
						})
					}

					ui.Row().Style(style.Gap(6), style.Padding(10, 12, 6, 12)).Children(func() {
						quickBtn := func(key, label string, onClick func()) {
							// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Border(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							btn := ui.ButtonBase().Key(key).Disabled(a.busy || a.aiBusy).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(5, 8), style.Background(bg), style.BorderWidth(1), style.BorderColor(chromeBorder), style.Radius(7))
							// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
							if btn.Hovered() && !a.busy && !a.aiBusy {
								// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
								btn.Background(controlHover)
							}
							btn.Children(func() {
								// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg))
							})
							btn.OnClick(func() {
								defer touch()
								onClick()
							})
						}
						quickBtn("ai-summary", m.ReaderAISummarize(unitLong), a.summarizeSection)
						quickBtn("ai-note", m.ReaderAISaveAsNote(), a.summarizeToNote)
					})

					ui.ScrollView().Style(style.Grow(1)).Children(func() {
						ui.Column().Style(style.Gap(10), style.Padding(8, 12, 12, 12)).Children(func() {
							if len(a.chat) == 0 && !a.aiBusy && a.aiLive == "" {
								ui.Column().Style(style.Padding(16, 8), style.Gap(6), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
									// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Icon(iconAI).Style(style.Width(22), style.Height(22), style.TextColor(muted))
									// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(m.ReaderAIEmptyTitle()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(fg))
									// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(m.ReaderAIEmptySub()).Style(style.FontSize(11.5), style.TextColor(muted))
								})
							}
							for _, msg := range a.chat {
								chatMsg := msg
								if chatMsg.Role == "user" {
									ui.Row().Style(style.Justify(style.End)).Children(func() {
										// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										ui.Box().Style(style.MaxWidth(260), style.Padding(8, 12), style.Background(style.Palette.Accent.Alpha(0.14)), style.Radius(12, 12, 3, 12)).Children(func() {
											// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
											ui.Text(chatMsg.Content).Style(style.FontSize(12.5), style.TextColor(fg), style.LineHeight(1.45))
										})
									})
									continue
								}
								// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								// TODO(mygo 1.0): .Border(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Column().Style(style.Gap(6), style.Padding(10, 12), style.Background(bg), style.BorderWidth(1), style.BorderColor(chromeBorder), style.Radius(12, 12, 12, 3)).Children(func() {
									// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(chatMsg.Content).Style(style.FontSize(12.5), style.TextColor(fg), style.LineHeight(1.5))
									if len(chatMsg.Citations) > 0 {
										ui.Row().Style(style.Gap(5), style.Wrap(true)).Children(func() {
											for i, cite := range chatMsg.Citations {
												ct := cite
												label := ct.Title
												if label == "" {
													label = m.ReaderAIExcerpt(ct.ChunkID)
												}
												ui.Button("↗ "+truncateLabel(label, 14)).Key(fmt.Sprintf("cite-%s-%d", chatMsg.ID, i)).Disabled(a.busy).Style(style.FontSize(11), style.Padding(2, 7), style.Radius(999)).OnClick(func() {
													defer touch()
													if index, convErr := strconv.Atoi(ct.ChunkID); convErr == nil {
														if ct.CFI != "" {
															a.jumpLocator(core.Locator{Kind: "epub", CFI: ct.CFI, SpineIndex: index}, "")
														} else {
															a.moveReader(index)
														}
													}
												})
											}
										})
									}
								})
							}
							if a.aiLive != "" {
								// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								// TODO(mygo 1.0): .Border(style.Palette.Accent.Alpha(0.35)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Padding(10, 12), style.Background(bg), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.35)), style.Radius(12, 12, 12, 3)).Children(func() {
									// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(a.aiLive).Style(style.FontSize(12.5), style.TextColor(fg), style.LineHeight(1.5))
								})
							} else if a.aiBusy {
								// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(m.ReaderAIThinking()).Style(style.FontSize(12), style.TextColor(muted), style.Padding(4, 2))
							}
						})
					})

					// Pinned bottom prompt composer.
					// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(chromeBorder))
					ui.Row().Style(style.Gap(8), style.Padding(10, 12), style.Align(style.Center)).Children(func() {
						// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.aiQuestion in a *ui.Signal and pass it
						qEl := ui.TextInput(&a.aiQuestion).Placeholder(m.ReaderAIPlaceholder(unitLong)).Label(m.ReaderAIAskLabel()).Style(style.Grow(1))
						// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
						if qEl.Submitted() && !a.busy && !a.aiBusy && strings.TrimSpace(a.aiQuestion) != "" {
							a.askAI()
						}
						ui.PrimaryButton(m.ReaderAIAsk()).Key("ai-ask").Disabled(a.busy || a.aiBusy || strings.TrimSpace(a.aiQuestion) == "").Style(style.FontSize(12.5), style.Padding(5, 11), style.Radius(7)).OnClick(func() {
							defer touch()
							a.askAI()
						})
					})
				})
			}
		})

		// Read-aloud media overlay transport.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ra := a.readAloud; ra != nil {
			// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(chromeBorder))
			cur, _ := ra.Current()
			progress := m.ReaderReadAloudProgress(ra.Index()+1, ra.Len())
			// TODO(mygo 1.0): .Background(barBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Height(40), style.NoShrink(true), style.Background(barBg), style.Padding(0, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
				prevBtn := ui.ButtonBase().Key("readaloud-prev").Label(m.ReaderReadAloudPrev()).Tooltip(m.ReaderReadAloudPrev()).Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(7))
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if prevBtn.Hovered() {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					prevBtn.Background(controlHover)
				}
				prevBtn.Children(func() {
					// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconChevronLeft).Style(style.Width(14), style.Height(14), style.TextColor(fg))
				})
				// TODO(mygo 1.0): this handler changes a.status, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				prevBtn.OnClick(func() {
					defer touch()
					ra.Prev()
					if ra.Err() != nil {
						a.status = m.ReaderReadAloudFailed(ra.Err().Error())
					}
				})
				playLabel := m.MediaPlay()
				if ra.IsPlaying() {
					playLabel = m.MediaPause()
				}
				// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				playBtn := ui.ButtonBase().Key("readaloud-toggle").Label(playLabel).Tooltip(playLabel).Style(style.Width(30), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(7), style.Background(style.Palette.Accent.Alpha(0.14)))
				playBtn.Children(func() {
					glyph := "▶"
					if ra.IsPlaying() {
						glyph = "⏸"
					}
					ui.Text(glyph).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Accent))
				})
				playBtn.OnClick(func() {
					defer touch()
					if err := ra.Toggle(); err != nil {
						a.status = m.ReaderReadAloudFailed(err.Error())
					}
				})
				nextBtn := ui.ButtonBase().Key("readaloud-next").Label(m.ReaderReadAloudNext()).Tooltip(m.ReaderReadAloudNext()).Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(7))
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if nextBtn.Hovered() {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					nextBtn.Background(controlHover)
				}
				nextBtn.Children(func() {
					// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconChevronRight).Style(style.Width(14), style.Height(14), style.TextColor(fg))
				})
				nextBtn.OnClick(func() {
					defer touch()
					ra.Next()
				})
				// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(progress).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
				if cur.Segment.Fragment != "" {
					// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(cur.Segment.Fragment).Style(style.FontSize(11.5), style.TextColor(muted), style.SingleLine(true))
				}
				ui.Spacer()
				exitBtn := ui.ButtonBase().Key("readaloud-close").Label(m.ReaderReadAloudExit()).Tooltip(m.ReaderReadAloudExit()).Style(style.Padding(4, 9), style.Radius(7))
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if exitBtn.Hovered() {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					exitBtn.Background(controlHover)
				}
				exitBtn.Children(func() {
					// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(m.ReaderReadAloudExit()).Style(style.FontSize(12), style.TextColor(muted))
				})
				exitBtn.OnClick(func() {
					defer touch()
					a.stopReadAloud()
				})
			})
		}

		// Ultra-minimal bottom scrubber bar.
		// TODO(mygo 1.0): .Background(chromeBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(chromeBorder))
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
		// TODO(mygo 1.0): .Background(barBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(42), style.NoShrink(true), style.Background(barBg), style.Padding(0, 16), style.Gap(12), style.Align(style.Center)).Children(func() {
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
			ui.Row().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
				displayPos := position
				if rtlPages {
					displayPos = session.Count - 1 - position
				}
				if a.sliderFor != position || a.sliderRTL != rtlPages {
					a.sliderFor, a.sliderPos, a.sliderRTL = position, float64(displayPos), rtlPages
				}
				// TODO(mygo 1.0): ui.Slider takes a signal in 1.0, not a pointer: keep a.sliderPos in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if session.Count > 1 && ui.Slider(&a.sliderPos, 0, float64(session.Count-1)).Style(style.Width(200)).Changed() {
					target := int(a.sliderPos + 0.5)
					if rtlPages {
						target = session.Count - 1 - target
					}
					target = linearTarget(session, target, position)
					a.moveReader(target)
				}
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(posLabel).Style(style.FontSize(12), style.TextColor(muted))
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.status != "" {
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.status).Style(style.FontSize(11.5), style.TextColor(muted), style.SingleLine(true))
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
			// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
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
				// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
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

func noteUIColor(color string) style.Color {
	switch color {
	case "green":
		return style.Hex("#34c759")
	case "blue":
		return style.Hex("#0a84ff")
	case "pink":
		return style.Hex("#ff375f")
	}
	return style.Hex("#f5b82e")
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
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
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
