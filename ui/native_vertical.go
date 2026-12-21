package ui

import (
	"fmt"

	"emberquire/internal/render"
	"github.com/egoist/mygo/ui"
)

type verticalCacheKey struct {
	pageGen    int
	blockCount int
	pageW      int
	pageH      int
	baseSize   int
	leading    int
	font       string
	dark       bool
	fg         string
	muted      string
	accent     string
}

type verticalLayoutCache struct {
	valid  bool
	key    verticalCacheKey
	layout verticalLayout
}

func colorKey(c ui.Color) string {
	return fmt.Sprintf("%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
}

func (a *App) ensureVertical(c *ui.Context, viewW, viewH float32, effCols int) verticalLayout {
	t := c.Theme()
	bg, fg, muted, isDarkPaper, _, base, family, leading := a.readerStyleParams(c)
	_ = bg
	effCols = max(1, effCols)
	_, _, _, _, _, colW, colH := spreadGeometry(viewW, viewH, effCols)
	key := verticalCacheKey{
		pageGen:    a.pageGen,
		blockCount: len(a.page.Blocks),
		pageW:      int(colW + 0.5),
		pageH:      int(colH + 0.5),
		baseSize:   int(base*10 + 0.5),
		leading:    int(leading*100 + 0.5),
		font:       family,
		dark:       isDarkPaper,
		fg:         colorKey(fg),
		muted:      colorKey(muted),
		accent:     colorKey(t.Accent),
	}
	var layout verticalLayout
	if a.verticalCache.valid && a.verticalCache.key == key {
		layout = a.verticalCache.layout
	} else {
		cfg := verticalConfig{
			Family:       family,
			BaseSize:     base,
			Leading:      leading,
			ColumnHeight: max(float32(120), colH-6),
			PageWidth:    colW,
			Fg:           fg,
			Muted:        muted,
			Accent:       t.Accent,
		}
		layout = layoutVertical(a.page.Blocks, cfg)
		a.verticalCache = verticalLayoutCache{valid: true, key: key, layout: layout}
	}
	pageCount := len(layout.Pages)
	if pageCount < 1 {
		pageCount = 1
	}
	spreadCount := max(1, (pageCount+effCols-1)/effCols)
	if a.landAtEnd {
		a.spreadIdx = spreadCount - 1
		a.landAtEnd = false
	}
	if a.hasPendingSpread {
		a.spreadIdx = max(0, min(a.pendingSpread, spreadCount-1))
		a.hasPendingSpread = false
		a.hasPendingScroll = false
	} else if a.hasLandBlock {
		a.spreadIdx = 0
		if page, ok := layout.PageOfBlockOffset(a.pendingLandBlock, a.pendingLandOffset); ok {
			a.spreadIdx = min(page/effCols, spreadCount-1)
		}
		a.hasLandBlock = false
		a.pendingLandOffset = 0
		a.hasPendingScroll = false
	}
	if a.spreadIdx >= spreadCount {
		a.spreadIdx = spreadCount - 1
	}
	if a.spreadIdx < 0 {
		a.spreadIdx = 0
	}
	a.spreadTotal = spreadCount
	return layout
}

func (a *App) renderVerticalContent(c *ui.Context, bg, fg, muted ui.Color, base float32, family string, leading float32, viewW, viewH float32, effCols int) {
	t := c.Theme()
	effCols = max(1, effCols)
	layout := a.ensureVertical(c, viewW, viewH, effCols)
	outerX, gutter, padTop, padBot, footerH, colW, colH := spreadGeometry(viewW, viewH, effCols)
	_ = colH
	cfg := verticalConfig{
		Family:   family,
		BaseSize: base,
		Leading:  leading,
		Fg:       fg,
		Muted:    muted,
		Accent:   t.Accent,
	}
	pageCount := max(1, len(layout.Pages))
	rtl := a.pageRTL()
	verticalRL := a.verticalRL()

	ui.Column(c).Fill().Background(bg).Padding(padTop, outerX, padBot, outerX).Children(func() {
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			for slot := 0; slot < effCols; slot++ {
				if slot > 0 {
					ui.Row(c).Width(gutter).FillHeight().Shrink(0).Center().Padding(8, 0, footerH+8, 0).Children(func() {
						ui.Box(c).Width(1).FillHeight().Background(fg.Alpha(0.08))
					})
				}
				pageIdx := a.spreadIdx*effCols + slot
				if rtl {
					pageIdx = a.spreadIdx*effCols + (effCols - 1 - slot)
				}
				ui.Column(c).Width(colW).FillHeight().Shrink(0).Children(func() {
					ui.Column(c).Grow(1).FillWidth().Clip().Children(func() {
						if len(a.page.Blocks) == 0 {
							if slot == 0 {
								ui.Text(c, a.m(c).ReaderLoadingPage()).Font(family).FontSize(base * 0.85).TextColor(muted)
							}
							return
						}
						if pageIdx >= len(layout.Pages) {
							return
						}
						page := layout.Pages[pageIdx]
						ui.Box(c).Grow(1).FillWidth().FillHeight().Draw(func(p *ui.Painter, r ui.Rect) {
							drawVerticalPage(p, r, page, cfg, layout.LinePitch, verticalRL, a.blockImages)
						})
						for li, lb := range verticalLinkBoxes(page, colW, layout.LinePitch, verticalRL) {
							linkBox := lb
							span := render.NativeSpan{Text: linkBox.Text, Link: true, Href: &linkBox.Href, Note: linkBox.Note}
							ui.Box(c).Key(fmt.Sprintf("vlink-%d-%d", pageIdx, li)).
								Label(linkBox.Text).Role(ui.RoleLink).Cursor(ui.CursorPointer).
								Absolute().Left(linkBox.X).Top(linkBox.Y).Width(linkBox.W).Height(linkBox.H).
								OnClick(func() { a.handleLinkClick(span) })
						}
					})
					ui.Row(c).Height(footerH).FillWidth().Center().Children(func() {
						if len(a.page.Blocks) > 0 && pageIdx < pageCount {
							ui.Text(c, fmt.Sprintf("%d / %d", pageIdx+1, pageCount)).
								FontSize(11).
								TextColor(muted).
								Opacity(0.65)
						}
					})
				})
			}
		})
	})
}
