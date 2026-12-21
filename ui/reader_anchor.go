package ui

import (
	"time"

	"emberquire/internal/core"
	"emberquire/internal/render"
	"github.com/egoist/mygo/ui"
)

// progressThrottle bounds how often reading progress is written to SQLite
// while the reader is active; close/exit forces a final flush.
var progressThrottle = 750 * time.Millisecond

type layoutKey struct {
	effCols  int
	viewW    int
	viewH    int
	base     int
	leading  int
	font     string
	vertical bool
	fixed    bool
	fixedFit string
}

type flowLayoutKey struct {
	pageGen  int
	contentW int
	base     int
	leading  int
	font     string
	dark     bool
}

type flowLayoutCache struct {
	valid   bool
	key     flowLayoutKey
	heights []float32
}

func makeLayoutKey(effCols int, viewW, viewH, base, leading float32, font string, vertical, fixed bool, fixedFit string) layoutKey {
	return layoutKey{
		effCols:  effCols,
		viewW:    int(viewW + 0.5),
		viewH:    int(viewH + 0.5),
		base:     int(base*10 + 0.5),
		leading:  int(leading*100 + 0.5),
		font:     font,
		vertical: vertical,
		fixed:    fixed,
		fixedFit: fixedFit,
	}
}

// currentLocator captures the current reading anchor (first visible block and
// rune offset) as an EPUB CFI when possible.
func (a *App) currentLocator() core.Locator {
	if a == nil || a.reader == nil {
		return core.Locator{}
	}
	block, off := 0, 0
	if a.hasReaderAnchor {
		block, off = a.readerBlock, a.readerOffset
	}
	return a.reader.LocatorAt(block, off)
}

func (a *App) writeProgress(block, off int, loc core.Locator) {
	if a == nil || a.reader == nil || a.storage == nil {
		return
	}
	if err := a.storage.SaveProgress(a.ctx, a.reader.Book.ID, loc); err != nil {
		return
	}
	a.lastProgressWrite = time.Now()
	a.progressDirty = false
	a.savedAnchorBlock, a.savedAnchorOffset = block, off
	a.hasSavedAnchor = true
	a.kickSync()
}

// scheduleProgress persists the current anchor when it changed, throttled.
func (a *App) scheduleProgress(force bool) {
	if a == nil || a.reader == nil || a.storage == nil {
		return
	}
	block, off := 0, 0
	if a.hasReaderAnchor {
		block, off = a.readerBlock, a.readerOffset
	}
	if !force && a.hasSavedAnchor && block == a.savedAnchorBlock && off == a.savedAnchorOffset && !a.progressDirty {
		return
	}
	if !force && !a.lastProgressWrite.IsZero() && time.Since(a.lastProgressWrite) < progressThrottle {
		a.progressDirty = true
		return
	}
	loc := a.reader.LocatorAt(block, off)
	a.writeProgress(block, off, loc)
}

// flushProgress forces a progress write (called on book close).
func (a *App) flushProgress() {
	if a == nil || a.reader == nil || a.storage == nil {
		return
	}
	if !a.hasSavedAnchor && !a.hasReaderAnchor && !a.progressDirty {
		return
	}
	block, off := 0, 0
	if a.hasReaderAnchor {
		block, off = a.readerBlock, a.readerOffset
	}
	loc := a.reader.LocatorAt(block, off)
	a.writeProgress(block, off, loc)
}

func (a *App) scrollAnchor(c *ui.Context, viewW float32, base float32, family string, leading float32, fg, muted, accent ui.Color, isDarkPaper bool) (int, int) {
	blocks := a.page.Blocks
	if len(blocks) == 0 {
		return 0, 0
	}
	padH := (viewW - 680) / 2
	if padH < 40 {
		padH = 40
	}
	if padH > 220 {
		padH = 220
	}
	contentW := max(float32(280), viewW-2*padH)
	key := flowLayoutKey{
		pageGen:  a.pageGen,
		contentW: int(contentW + 0.5),
		base:     int(base*10 + 0.5),
		leading:  int(leading*100 + 0.5),
		font:     family,
		dark:     isDarkPaper,
	}
	heights := a.flowCache.heights
	if !a.flowCache.valid || a.flowCache.key != key || len(heights) != len(blocks) {
		heights = make([]float32, len(blocks))
		const maxImgH = float32(520)
		for i := range blocks {
			b := blocks[i]
			switch b.Kind {
			case "image":
				_, _, h := measureImageBlock(b, a.blockImages[i], contentW, maxImgH, base, isDarkPaper)
				heights[i] = h
			case "table":
				total := float32(2)
				for rIdx, row := range b.Rows {
					total += measureTableRowHeight(row, rIdx < b.HeaderRows, family, base, contentW)
				}
				heights[i] = total
			case "math":
				heights[i] = mathBlockHeight(b, family, base)
			case "audio":
				heights[i] = max(float32(88), base*4.8) + max(float32(8), b.MarginTop) + max(float32(8), b.MarginBottom)
			case "video":
				heights[i] = base*17 + 24 + max(float32(8), b.MarginTop) + max(float32(8), b.MarginBottom)
			case "divider":
				heights[i] = 21
			default:
				layout, padTop, padBot, _ := shapeBlock(b, false, family, base, leading, contentW, fg, accent)
				_, h := layout.Size()
				h += padTop + padBot
				if h <= 0 {
					h = base * leading
				}
				heights[i] = h
			}
		}
		a.flowCache = flowLayoutCache{valid: true, key: key, heights: heights}
	}
	scrollY := a.readerScroll.Y
	if scrollY < 0 {
		scrollY = 0
	}
	pos := float32(44) // top padding of the single-column scroll content
	const gap = float32(12)
	for i, b := range blocks {
		h := heights[i]
		if pos+h+gap > scrollY {
			local := scrollY - pos
			if local < 0 {
				local = 0
			}
			off := 0
			if b.Kind != "image" && b.Kind != "table" && b.Kind != "divider" && b.Kind != "math" && b.Kind != "audio" && b.Kind != "video" {
				layout, padTop, _, _ := shapeBlock(b, false, family, base, leading, contentW, fg, accent)
				lines := layout.Lines()
				indent := blockIndentU16(b, false)
				text := blockPlainString(b)
				if len(lines) > 0 {
					localText := local - padTop
					chosen := -1
					for li, ln := range lines {
						if ln.Rect.Y+ln.Rect.H > localText || li == 0 {
							if ln.Rect.Y+ln.Rect.H > localText {
								chosen = li
								break
							}
						}
					}
					if chosen < 0 {
						chosen = len(lines) - 1
					}
					u16 := max(0, lines[chosen].Start-indent)
					off = runeOffsetAtUTF16(text, u16)
				}
			}
			maxOff := blockRuneLen(b)
			if maxOff > 0 && off >= maxOff {
				off = maxOff - 1
			}
			if off < 0 {
				off = 0
			}
			return i, off
		}
		pos += h + gap
	}
	last := len(blocks) - 1
	return last, 0
}

func (a *App) setAnchor(block, off int) {
	if block < 0 {
		block = 0
	}
	if off < 0 {
		off = 0
	}
	a.readerBlock, a.readerOffset, a.hasReaderAnchor = block, off, true
}

func (a *App) layoutChangePreservesAnchor(key layoutKey, flowable bool) {
	if !a.hasLayoutKey {
		a.lastLayoutKey = key
		a.hasLayoutKey = true
		return
	}
	if a.lastLayoutKey == key {
		return
	}
	a.lastLayoutKey = key
	if !flowable || !a.hasReaderAnchor || a.page.Fixed != nil {
		return
	}
	if a.hasLandBlock || a.hasPendingSpread || a.landAtEnd {
		return
	}
	a.pendingLandBlock, a.pendingLandOffset = a.readerBlock, a.readerOffset
	a.hasLandBlock = true
	a.hasPendingScroll = false
	if key.effCols == 1 && !key.vertical {
		// Let the single-column ScrollIntoView land at the preserved block.
		a.readerScroll.Y = 0
	}
}

func (a *App) anchorFromVertical(layout verticalLayout, effCols int) (int, int) {
	pageIdx := a.spreadIdx * max(1, effCols)
	if pageIdx < 0 {
		pageIdx = 0
	}
	if pageIdx >= len(layout.Pages) {
		pageIdx = len(layout.Pages) - 1
	}
	if pageIdx < 0 || pageIdx >= len(layout.Pages) {
		return 0, 0
	}
	for _, line := range layout.Pages[pageIdx].Lines {
		if line.BlockAt >= 0 {
			off := line.RuneStart
			if !line.HasRunes || off < 0 {
				off = 0
			}
			return line.BlockAt, off
		}
	}
	return 0, 0
}

func (a *App) anchorFromPagination(cols []pageColumn, effCols int) (int, int) {
	colIdx := a.spreadIdx * max(1, effCols)
	if colIdx < 0 {
		colIdx = 0
	}
	if colIdx >= len(cols) {
		colIdx = len(cols) - 1
	}
	for colIdx >= 0 && colIdx < len(cols) {
		if len(cols[colIdx].items) > 0 {
			frag := cols[colIdx].items[0]
			return frag.origIdx, frag.runeStart
		}
		colIdx++
	}
	return 0, 0
}

func (a *App) captureAnchor(block, off int) {
	a.setAnchor(block, off)
	a.scheduleProgress(false)
}

func (a *App) scrollChanged() bool {
	return a.lastScrollAnchor != a.readerScroll.Y
}

var _ = render.NativeBlock{}
