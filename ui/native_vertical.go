package ui

import (
	"fmt"

	"emberquire/internal/render"
	s "github.com/egoist/mygo/style"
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

func colorKey(c s.Color) string {
	return fmt.Sprintf("%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
}

func (a *App) ensureVertical(viewW, viewH float32, effCols int) verticalLayout {
	bg, fg, muted, isDarkPaper, _, base, family, leading := a.readerStyleParams()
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
		accent:     colorKey(s.Palette.Accent),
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
			Accent:       s.Palette.Accent,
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

func (a *App) renderVerticalContent(bg, fg, muted s.Color, base float32, family string, leading float32, viewW, viewH float32, effCols int) {
	effCols = max(1, effCols)
	layout := a.ensureVertical(viewW, viewH, effCols)
	outerX, gutter, padTop, padBot, footerH, colW, colH := spreadGeometry(viewW, viewH, effCols)
	_ = colH
	cfg := verticalConfig{
		Family:   family,
		BaseSize: base,
		Leading:  leading,
		Fg:       fg,
		Muted:    muted,
		Accent:   s.Palette.Accent,
	}
	pageCount := max(1, len(layout.Pages))
	rtl := a.pageRTL()
	verticalRL := a.verticalRL()

	// TODO(mygo 1.0): .Padding(padTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg), s.Padding(padTop, outerX, padBot, outerX)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
			for slot := 0; slot < effCols; slot++ {
				if slot > 0 {
					// TODO(mygo 1.0): .Width(gutter) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Padding(footerH + 8) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Width(gutter), s.Height(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Padding(8, 0, footerH+8, 0)).Children(func() {
						// TODO(mygo 1.0): .Background(fg.Alpha(0.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(fg.Alpha(0.08)))
					})
				}
				pageIdx := a.spreadIdx*effCols + slot
				if rtl {
					pageIdx = a.spreadIdx*effCols + (effCols - 1 - slot)
				}
				// TODO(mygo 1.0): .Width(colW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(colW), s.Height(s.Fill), s.NoShrink(true)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if len(a.page.Blocks) == 0 {
							if slot == 0 {
								ui.Text(a.m().ReaderLoadingPage()).Style(s.Font(family), s.FontSize(base*0.85), s.TextColor(muted))
							}
							return
						}
						if pageIdx >= len(layout.Pages) {
							return
						}
						page := layout.Pages[pageIdx]
						ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
							drawVerticalPage(p, r, page, cfg, layout.LinePitch, verticalRL, a.blockImages)
						})
						// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						for li, lb := range verticalLinkBoxes(page, colW, layout.LinePitch, verticalRL) {
							linkBox := lb
							span := render.NativeSpan{Text: linkBox.Text, Link: true, Href: &linkBox.Href, Note: linkBox.Note}
							// TODO(mygo 1.0): .Left(linkBox.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Top(linkBox.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Width(linkBox.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Height(linkBox.H) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Key(fmt.Sprintf("vlink-%d-%d", pageIdx, li)).
								Label(linkBox.Text).Role(ui.RoleLink).Style(s.Cursor(s.CursorPointer), s.Position(s.Absolute), s.Left(linkBox.X), s.Top(linkBox.Y), s.Width(linkBox.W), s.Height(linkBox.H)).
								OnClick(func() {
									defer touch()
									a.handleLinkClick(span)
								})
						}
					})
					// TODO(mygo 1.0): .Height(footerH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Height(footerH), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if len(a.page.Blocks) > 0 && pageIdx < pageCount {
							ui.Textf("%d / %d", pageIdx+1, pageCount).
								Style(s.FontSize(11), s.TextColor(muted), s.Opacity(0.65))
						}
					})
				})
			}
		})
	})
}
