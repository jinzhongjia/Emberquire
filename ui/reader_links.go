package ui

import (
	"context"
	"strings"
	"time"

	"emberquire/internal/render"
	"emberquire/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type readerLocation struct {
	index     int
	spreadIdx int
	scrollY   float32
}

type pendingNavigation struct {
	index    int
	fragment string
	restore  *readerLocation
	block    int
	offset   int
	hasBlock bool
	query    string
}

func (a *App) pushReaderHistory() {
	if a.reader == nil {
		return
	}
	a.readerHistory = append(a.readerHistory, readerLocation{
		index:     a.reader.Position(),
		spreadIdx: a.spreadIdx,
		scrollY:   a.readerScroll.Y,
	})
	const maxHistory = 50
	if len(a.readerHistory) > maxHistory {
		a.readerHistory = append([]readerLocation(nil), a.readerHistory[len(a.readerHistory)-maxHistory:]...)
	}
}

// jumpReader navigates to a section and optional anchor, pushing the current
// location onto the return stack.
func (a *App) jumpReader(index int, fragment string) {
	if a.busy || a.reader == nil {
		return
	}
	if index < 0 || index >= a.reader.Count {
		return
	}
	a.pushReaderHistory()
	a.navigateReaderTo(index, fragment, nil)
}

// readerBack returns to the previous location from the return stack.
func (a *App) readerBack() {
	if a.busy || a.reader == nil || len(a.readerHistory) == 0 {
		return
	}
	loc := a.readerHistory[len(a.readerHistory)-1]
	a.readerHistory = a.readerHistory[:len(a.readerHistory)-1]
	a.navigateReaderTo(loc.index, "", &loc)
}

func (a *App) navigateReaderTo(index int, fragment string, restore *readerLocation) {
	a.navigateReaderTarget(index, fragment, 0, 0, false, "", restore)
}

func (a *App) navigateReaderTarget(index int, fragment string, block, offset int, hasBlock bool, query string, restore *readerLocation) {
	if a.busy || a.reader == nil {
		return
	}
	session := a.reader
	if index < 0 || index >= session.Count {
		return
	}
	// Headless tests have no window; queue the navigation for the next
	// view build so MyGo lays out the new page and anchor reveal together.
	if a.window == nil {
		req := &pendingNavigation{index: index, fragment: fragment, block: block, offset: offset, hasBlock: hasBlock, query: query}
		if restore != nil {
			loc := *restore
			req.restore = &loc
		}
		a.pendingNav = req
		return
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	a.busy = true
	a.status = a.bgm().StatusSavingProgress()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		moveErr := session.Move(ctx, index)
		if moveErr == nil {
			a.kickSync()
		}
		var pages []*render.NativePage
		var pageErr error
		if moveErr == nil {
			pages, pageErr = loadSpreadPages(session, index, a.columns)
		}
		a.window.Update(func() {
			if a.ctx != nil && a.ctx.Err() != nil || a.reader != session {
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
			a.applyNavigationTarget(pages, index, fragment, restore, block, offset, hasBlock, query)
		})
	}()
}

func (a *App) processPendingNavigation() {
	req := a.pendingNav
	if req == nil || a.reader == nil {
		return
	}
	a.pendingNav = nil
	session := a.reader
	if req.index < 0 || req.index >= session.Count {
		return
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := session.Move(ctx, req.index); err != nil {
		a.status = a.bgm().StatusProgressFailed(err.Error())
		return
	}
	a.kickSync()
	pages, err := loadSpreadPages(session, req.index, a.columns)
	if err != nil {
		a.status = a.bgm().StatusPageLoadFailed(err.Error())
		return
	}
	a.applyNavigationTarget(pages, req.index, req.fragment, req.restore, req.block, req.offset, req.hasBlock, req.query)
}

func (a *App) applyNavigation(pages []*render.NativePage, index int, fragment string, restore *readerLocation) {
	a.applyNavigationTarget(pages, index, fragment, restore, 0, 0, false, "")
}

func (a *App) applyNavigationTarget(pages []*render.NativePage, index int, fragment string, restore *readerLocation, block, offset int, hasBlock bool, query string) {
	session := a.reader
	targetBlock := -1
	targetOffset := 0
	targetFound := false
	if restore == nil {
		if hasBlock {
			targetBlock, targetOffset, targetFound = block, offset, true
		} else if query != "" {
			if b, off, ok := findSearchTarget(pages, query); ok {
				targetBlock, targetOffset, targetFound = b, off, true
			}
		}
		if !targetFound && strings.TrimSpace(fragment) != "" {
			if b := session.AnchorBlock(index, fragment); b >= 0 {
				targetBlock, targetOffset, targetFound = b, 0, true
			}
		}
	}
	a.landAtEnd = false
	a.retryLandBlock = 0
	a.retryLandOffset = 0
	a.setNativePages(pages, index)
	a.pageCache.valid = false
	if restore != nil {
		a.pendingSpread = restore.spreadIdx
		a.hasPendingSpread = true
		a.pendingScrollY = restore.scrollY
		a.hasPendingScroll = true
		a.hasLandBlock = false
	} else if targetFound {
		a.hasPendingSpread = false
		a.pendingLandBlock = targetBlock
		a.pendingLandOffset = targetOffset
		a.hasLandBlock = true
		a.hasPendingScroll = false
		a.readerScroll.Y = 0
		a.setAnchor(targetBlock, targetOffset)
		// The target position is a user navigation event: allow its precise
		// CFI to be persisted immediately rather than waiting for throttle.
		a.lastProgressWrite = time.Time{}
	} else {
		a.hasPendingSpread = false
		a.hasLandBlock = false
		a.pendingScrollY = 0
		a.hasPendingScroll = true
		a.setAnchor(0, 0)
	}
	a.status = a.bgm().StatusReaderLoaded()
}

// findSearchTarget locates the first occurrence of query (or each token) in
// the loaded pages' block text and returns its block and rune offset.
func findSearchTarget(pages []*render.NativePage, query string) (int, int, bool) {
	query = strings.TrimSpace(query)
	if query == "" {
		return 0, 0, false
	}
	candidates := []string{query}
	candidates = append(candidates, strings.Fields(query)...)
	for _, page := range pages {
		if page == nil {
			continue
		}
		for i, b := range page.Blocks {
			text := blockSearchText(b)
			if text == "" {
				continue
			}
			lowerText := strings.ToLower(text)
			for _, cand := range candidates {
				lower := strings.ToLower(strings.TrimSpace(cand))
				if lower == "" {
					continue
				}
				if idx := strings.Index(lowerText, lower); idx >= 0 {
					// idx is a byte offset in lowerText; convert through rune scan.
					runeOff := 0
					for pos := range text {
						if pos >= idx {
							break
						}
						runeOff++
					}
					return i, runeOff, true
				}
			}
		}
	}
	return 0, 0, false
}

func blockSearchText(b render.NativeBlock) string {
	if len(b.Spans) > 0 {
		var sb strings.Builder
		for _, sp := range b.Spans {
			sb.WriteString(sp.Text)
		}
		return sb.String()
	}
	return b.Text
}

func (a *App) confirmExternalLink(url string) {
	if strings.TrimSpace(url) == "" {
		return
	}
	m := a.bgm()
	a.askConfirmCtx(m.ReaderOpenLinkTitle(), m.ReaderOpenLinkMessage(url), m.ReaderOpenLinkConfirm(), m.CommonCancel(), false, func() {
		c := ui.Current()
		c.OpenURL(url)
	})
}

func (a *App) openFootnote(index int, fragment, title string) {
	if a.reader == nil {
		return
	}
	blocks, ok := a.reader.Footnote(index, fragment)
	a.footnoteTitle = title
	if !ok {
		a.footnoteBlocks = nil
	} else {
		a.footnoteBlocks = blocks
	}
	a.footnoteOpen = true
}

func (a *App) handleLinkClick(span render.NativeSpan) {
	if span.Href == nil {
		return
	}
	if span.Href.External {
		a.confirmExternalLink(span.Href.URL)
		return
	}
	if span.Note {
		a.openFootnote(span.Href.Spine, span.Href.Fragment, strings.TrimSpace(span.Text))
		return
	}
	a.footnoteOpen = false
	a.jumpReader(span.Href.Spine, span.Href.Fragment)
}

func renderFootnoteDialog(a *App, m locales.Messages) {
	c := ui.Current()
	if !a.footnoteOpen || a.reader == nil {
		return
	}
	t := c.Theme()
	p := paletteFor()
	backdropCol := s.RGBA(0, 0, 0, 0.14)
	if p.Dark {
		backdropCol = s.RGBA(0, 0, 0, 0.42)
	}
	_, fg, muted := readerPageColors(t, a.theme)
	isDarkPaper := a.theme == "dark" || (a.theme == "" && t.Dark)
	_, _, _, _, _, base, family, leading := a.readerStyleParams()
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.footnoteOpen in a *ui.Signal and pass it
	ui.DialogBase(&a.footnoteOpen, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(backdropCol)
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Column is an attribute now: put s.Direction(s.Vertical) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(420).
			Column().
			Padding(18, 18, 14, 18).
			Gap(10).
			Background(p.Elevated).
			Border(1, p.PopoverBorder).
			Radius(14).
			Shadow(0, 16, 44, -4, p.ShadowStrong)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			title := m.ReaderFootnote()
			if strings.TrimSpace(a.footnoteTitle) != "" {
				title += " · " + truncateLabel(a.footnoteTitle, 24)
			}
			// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(fg), s.Grow(1), s.SingleLine(true))
			// TODO(mygo 1.0): this handler changes a.footnoteOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(m.CommonClose()).Key("footnote-close").Style(s.FontSize(12), s.Padding(4, 10), s.Radius(7)).OnClick(func() {
				defer touch()
				a.footnoteOpen = false
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(a.footnoteBlocks) == 0 {
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(m.ReaderFootnoteEmpty()).Style(s.FontSize(12.5), s.TextColor(muted), s.LineHeight(1.5), s.Width(s.Fill))
			return
		}
		ui.ScrollView().Style(s.MaxHeight(340), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Gap(10)).Children(func() {
				for i, block := range a.footnoteBlocks {
					a.renderNativeBlock(pageFragment{block: block, origIdx: i}, base, family, leading, 380, 260, fg, muted, s.Palette.Accent, isDarkPaper, nil, i == 0)
				}
			})
		})
	})
}
