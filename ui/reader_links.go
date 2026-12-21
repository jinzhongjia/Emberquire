package ui

import (
	"context"
	"strings"
	"time"

	"emberquire/internal/render"
	"emberquire/locales"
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
	a.askConfirmCtx(m.ReaderOpenLinkTitle(), m.ReaderOpenLinkMessage(url), m.ReaderOpenLinkConfirm(), m.CommonCancel(), false, func(c *ui.Context) {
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

func renderFootnoteDialog(c *ui.Context, a *App, m locales.Messages) {
	if !a.footnoteOpen || a.reader == nil {
		return
	}
	t := c.Theme()
	p := paletteFor(c)
	backdropCol := ui.RGBA(0, 0, 0, 0.14)
	if p.Dark {
		backdropCol = ui.RGBA(0, 0, 0, 0.42)
	}
	_, fg, muted := readerPageColors(t, a.theme)
	isDarkPaper := a.theme == "dark" || (a.theme == "" && t.Dark)
	_, _, _, _, _, base, family, leading := a.readerStyleParams(c)
	ui.DialogBase(c, &a.footnoteOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(backdropCol)
		panel.Width(420).
			Column().
			Padding(18, 18, 14, 18).
			Gap(10).
			Background(p.Elevated).
			Border(1, p.PopoverBorder).
			Radius(14).
			Shadow(0, 16, 44, -4, p.ShadowStrong)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			title := m.ReaderFootnote()
			if strings.TrimSpace(a.footnoteTitle) != "" {
				title += " · " + truncateLabel(a.footnoteTitle, 24)
			}
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(fg).Grow(1).SingleLine()
			if ui.Button(c, m.CommonClose()).Key("footnote-close").FontSize(12).Padding(4, 10).Radius(7).Clicked() {
				a.footnoteOpen = false
			}
		})
		if len(a.footnoteBlocks) == 0 {
			ui.Text(c, m.ReaderFootnoteEmpty()).FontSize(12.5).TextColor(muted).LineHeight(1.5).FillWidth()
			return
		}
		ui.Scroll(c).MaxHeight(340).FillWidth().Children(func() {
			ui.Column(c).Gap(10).Children(func() {
				for i, block := range a.footnoteBlocks {
					a.renderNativeBlock(c, pageFragment{block: block, origIdx: i}, base, family, leading, 380, 260, fg, muted, t.Accent, isDarkPaper, nil, i == 0)
				}
			})
		})
	})
}
