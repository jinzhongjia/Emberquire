package ui

import (
	"runtime"
	"strings"

	"emberquire/internal/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func clampColumns(n int) int {
	if n <= 1 {
		return 1
	}
	if n >= 3 {
		return 3
	}
	return 2
}

func isBitmapFormat(format string) bool {
	return format == "pdf" || format == "cbz" || format == "cbr"
}

// effectiveColumns clamps the requested spread column count to keep text
// readable on narrower windows or when side drawers reduce the canvas width.
func effectiveColumns(requested int, viewW float32) int {
	cols := clampColumns(requested)
	if cols == 3 && viewW < 960 {
		cols = 2
	}
	if cols >= 2 && viewW < 640 {
		cols = 1
	}
	return cols
}

func spreadGeometry(viewW, viewH float32, effCols int) (outerX, gutter, padTop, padBot, footerH, colW, colH float32) {
	if effCols == 3 {
		outerX = max(float32(28), min(float32(52), viewW*0.035))
		gutter = 40
	} else {
		outerX = max(float32(36), min(float32(76), viewW*0.055))
		gutter = 56
	}
	padTop = 36
	padBot = 16
	footerH = 30
	colW = max(float32(180), (viewW-2*outerX-float32(effCols-1)*gutter)/float32(effCols))
	colH = max(float32(160), viewH-padTop-padBot-footerH)
	return
}

type pageCacheKey struct {
	pageGen    int
	blockCount int
	colW       int
	colH       int
	baseSize   int
	leading    int
	font       string
	dark       bool
}

type pageFragment struct {
	block     render.NativeBlock
	origIdx   int
	cont      bool
	hasMore   bool
	runeStart int // rune offset of this fragment within the original block
	runeEnd   int // exclusive rune end within the original block
}

type pageColumn struct {
	items []pageFragment
}

func blockPlainString(block render.NativeBlock) string {
	if len(block.Spans) > 0 {
		return spansPlainText(block.Spans)
	}
	return block.Text
}

func blockRuneLen(block render.NativeBlock) int {
	return u16TextRuneCount(blockPlainString(block))
}

func u16Width(r rune) int {
	if r > 0xFFFF {
		return 2
	}
	return 1
}

func u16TextRuneCount(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

// runeOffsetAtUTF16 converts a UTF-16 code unit offset in s to a rune index.
func runeOffsetAtUTF16(s string, u16 int) int {
	if u16 <= 0 {
		return 0
	}
	units, runes := 0, 0
	for _, r := range s {
		w := u16Width(r)
		if units+w > u16 {
			return runes
		}
		units += w
		runes++
	}
	return runes
}

func tableRowRuneOffsets(rows [][]string) (starts, ends []int) {
	starts = make([]int, len(rows))
	ends = make([]int, len(rows))
	pos := 0
	for i, row := range rows {
		if i > 0 {
			pos++ // newline separator
		}
		starts[i] = pos
		for j, cell := range row {
			if j > 0 {
				pos += 3 // " | "
			}
			pos += u16TextRuneCount(cell)
		}
		ends[i] = pos
	}
	return starts, ends
}

type pagePaginationCache struct {
	valid bool
	key   pageCacheKey
	cols  []pageColumn
}

func headingFactor(block render.NativeBlock) float32 {
	if block.FontScale > 0 {
		return block.FontScale
	}
	switch block.Level {
	case 1:
		return 1.62
	case 2:
		return 1.38
	case 3:
		return 1.18
	case 4:
		return 1.10
	default:
		return 1.22
	}
}

func blockTextMetrics(block render.NativeBlock, cont bool, family string, base, leading, colW float32) (f ui.Font, insetX, padTop, padBot float32, useRich bool) {
	family = effectiveBlockFamily(block, family)
	padTop = block.MarginTop
	padBot = block.MarginBottom
	if cont {
		padTop = 0
	}
	switch block.Kind {
	case "heading":
		f = ui.Font{
			Family:     family,
			Size:       base * headingFactor(block),
			Weight:     700,
			Italic:     block.Italic,
			LineHeight: 1.34,
		}
		padTop = max(float32(16), block.MarginTop)
		padBot = max(float32(4), block.MarginBottom)
		useRich = len(block.Spans) > 0
	case "caption":
		size := base * 0.84
		if block.FontScale > 0 {
			size = base * block.FontScale
		}
		f = ui.Font{
			Family:     family,
			Size:       size,
			Italic:     block.Italic,
			LineHeight: 1.45,
		}
		if block.Bold {
			f.Weight = 700
		}
		padTop = 0
		padBot = max(float32(6), block.MarginBottom)
		useRich = len(block.Spans) > 0
	case "quote":
		f = ui.Font{
			Family:     family,
			Size:       base * 0.95,
			Italic:     true,
			LineHeight: leading,
		}
		if block.Bold {
			f.Weight = 700
		}
		insetX = 17
		if !cont {
			padTop = max(float32(4), block.MarginTop)
		}
		padBot = max(float32(4), block.MarginBottom)
		useRich = len(block.Spans) > 0
	case "list":
		f = ui.Font{
			Family:     family,
			Size:       base,
			Italic:     block.Italic,
			LineHeight: leading,
		}
		if block.Bold {
			f.Weight = 700
		}
		insetX = 18
		padTop = 0
		padBot = 0
		useRich = len(block.Spans) > 0
	case "code":
		codeFamily := nativeFontFamily("mono")
		if block.FontFamily != "" {
			codeFamily = block.FontFamily
		}
		f = ui.Font{
			Family:     codeFamily,
			Size:       base * 0.82,
			LineHeight: 1.55,
		}
		insetX = 32
		padTop = 14
		padBot = 14
		useRich = false
	default:
		size := base
		if block.FontScale > 0 {
			size = base * block.FontScale
		}
		f = ui.Font{
			Family:     family,
			Size:       size,
			Italic:     block.Italic,
			LineHeight: leading,
		}
		if block.Bold {
			f.Weight = 700
		}
		useRich = len(block.Spans) > 0 || (!cont && needsFirstLineIndent(block))
	}
	_ = colW
	return
}

// TODO(mygo 1.0): a *ui.TextLayout is made by ui.ShapeText(s, style, width) (p.ShapeText in a Draw) and painted with p.Text(l, x, y, color); its Width, Height and Lines are fields, Caret and CaretAt return (x, y, h), IndexAt and PositionAt take (x, y), and its offsets count runes, not UTF-16 units
func shapeBlock(block render.NativeBlock, cont bool, family string, base, leading, colW float32, fg, accent style.Color) (*ui.TextLayout, float32, float32, float32) {
	f, insetX, padTop, padBot, useRich := blockTextMetrics(block, cont, family, base, leading, colW)
	textW := max(float32(40), colW-insetX)
	var layout *ui.TextLayout
	if useRich && block.Kind != "code" {
		spans, _ := buildUISpansWithFamily(block, f.Family, f.Size, fg, accent, cont, true)
		// TODO(mygo 1.0): ui.ShapeRichText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
		layout = ui.ShapeRichText(spans, f, textW)
	} else {
		// TODO(mygo 1.0): ui.ShapeText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
		layout = ui.ShapeText(block.Text, f, textW)
	}
	return layout, padTop, padBot, textW
}

func blockIndentU16(block render.NativeBlock, cont bool) int {
	if !cont && needsFirstLineIndent(block) {
		return 2 // "\u3000\u3000"
	}
	return 0
}

func blockTextU16Len(block render.NativeBlock) int {
	if len(block.Spans) > 0 {
		n := 0
		for _, s := range block.Spans {
			n += ui.UTF16Len(s.Text)
		}
		return n
	}
	return ui.UTF16Len(block.Text)
}

func sliceSpansUTF16(spans []render.NativeSpan, startU16, endU16 int) []render.NativeSpan {
	if endU16 <= startU16 {
		return nil
	}
	var out []render.NativeSpan
	pos := 0
	for _, s := range spans {
		slen := ui.UTF16Len(s.Text)
		sEnd := pos + slen
		if sEnd <= startU16 {
			pos = sEnd
			continue
		}
		if pos >= endU16 {
			break
		}
		lo := max(0, startU16-pos)
		hi := min(slen, endU16-pos)
		bLo := ui.UTF16ByteOffset(s.Text, lo)
		bHi := ui.UTF16ByteOffset(s.Text, hi)
		if bHi > bLo {
			ns := s
			ns.Text = s.Text[bLo:bHi]
			if len(ns.Ruby) > 0 && (lo > 0 || hi < slen) {
				ns.Ruby = nil
			}
			if ns.Math != nil && (lo > 0 || hi < slen) {
				ns.Math = nil
			}
			out = append(out, ns)
		}
		pos = sEnd
	}
	return out
}

func spansPlainText(spans []render.NativeSpan) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func sliceBlockUTF16(block render.NativeBlock, cont bool, headEndU16, tailStartU16 int) (head, tail render.NativeBlock, ok bool) {
	indent := blockIndentU16(block, cont)
	rawHeadEnd := headEndU16 - indent
	rawTailStart := tailStartU16 - indent
	total := blockTextU16Len(block)
	if rawHeadEnd < 0 {
		rawHeadEnd = 0
	}
	if rawHeadEnd > total {
		rawHeadEnd = total
	}
	if rawTailStart < rawHeadEnd {
		rawTailStart = rawHeadEnd
	}
	if rawTailStart >= total || rawHeadEnd == 0 {
		return block, render.NativeBlock{}, false
	}

	head = block
	tail = block
	if len(block.Spans) > 0 && block.Kind != "code" {
		headSpans := sliceSpansUTF16(block.Spans, 0, rawHeadEnd)
		tailSpans := sliceSpansUTF16(block.Spans, rawTailStart, total)
		if len(headSpans) == 0 || len(tailSpans) == 0 {
			return block, render.NativeBlock{}, false
		}
		head.Spans = headSpans
		head.Text = spansPlainText(headSpans)
		tail.Spans = tailSpans
		tail.Text = spansPlainText(tailSpans)
	} else {
		bHeadEnd := ui.UTF16ByteOffset(block.Text, rawHeadEnd)
		bTailStart := ui.UTF16ByteOffset(block.Text, rawTailStart)
		if bHeadEnd <= 0 || bTailStart >= len(block.Text) {
			return block, render.NativeBlock{}, false
		}
		head.Spans = nil
		head.Text = block.Text[:bHeadEnd]
		tail.Spans = nil
		tail.Text = block.Text[bTailStart:]
	}
	if blockTextU16Len(tail) >= total {
		return block, render.NativeBlock{}, false
	}
	tail.Indent = 0
	tail.MarginTop = 0
	head.MarginBottom = 0
	return head, tail, true
}

func resolveCSSDim(px, em, pct, ref, base float32) (float32, bool) {
	if px > 0 {
		return px, true
	}
	if em > 0 {
		return em * base, true
	}
	if pct > 0 {
		return ref * pct / 100, true
	}
	return 0, false
}

// resolveImageDrawSize computes the exact DIP dimensions for an inline book
// image, respecting CSS/HTML width/height constraints and native Retina pixel
// density so raster diagrams render crisp instead of stretched 2x wide.
func resolveImageDrawSize(block render.NativeBlock, src ui.ImageSource, colW, maxImgH, base float32) (drawW, drawH float32) {
	rawW, rawH := ui.ImageSize(src)
	if rawW <= 0 || rawH <= 0 {
		return min(colW, 240), min(maxImgH, 160)
	}
	density := float32(1)
	if !block.IsSVG && runtime.GOOS == "darwin" {
		density = 2
	}
	natW, natH := rawW/density, rawH/density
	drawW, drawH = natW, natH

	cssW, hasW := resolveCSSDim(block.WidthPx, block.WidthEm, block.WidthPct, colW, base)
	cssH, hasH := resolveCSSDim(block.HeightPx, block.HeightEm, block.HeightPct, maxImgH, base)

	// Treat generic `img { width: 100% }` on raster bitmaps as max-width so
	// small ornaments and diagrams stay crisp at their natural Retina size.
	genericFullWidth := !block.IsSVG && block.WidthPx == 0 && block.WidthEm == 0 && block.WidthPct >= 99
	if genericFullWidth {
		hasW = false
	}

	switch {
	case hasW && hasH:
		if !block.IsSVG {
			cssW = min(cssW, rawW)
			cssH = min(cssH, rawH)
		}
		fit := min(cssW/rawW, cssH/rawH)
		if fit > 0 {
			drawW, drawH = rawW*fit, rawH*fit
		}
	case hasW:
		if !block.IsSVG {
			cssW = min(cssW, rawW)
		}
		fit := cssW / rawW
		if fit > 0 {
			drawW, drawH = rawW*fit, rawH*fit
		}
	case hasH:
		if !block.IsSVG {
			cssH = min(cssH, rawH)
		}
		fit := cssH / rawH
		if fit > 0 {
			drawW, drawH = rawW*fit, rawH*fit
		}
	}

	if mw, ok := resolveCSSDim(block.MaxWidthPx, block.MaxWidthEm, block.MaxWidthPct, colW, base); ok && drawW > mw {
		fit := mw / drawW
		drawW, drawH = drawW*fit, drawH*fit
	}
	if mh, ok := resolveCSSDim(block.MaxHeightPx, block.MaxHeightEm, block.MaxHeightPct, maxImgH, base); ok && drawH > mh {
		fit := mh / drawH
		drawW, drawH = drawW*fit, drawH*fit
	}

	if drawW > colW || drawH > maxImgH {
		fit := min(colW/drawW, maxImgH/drawH)
		if fit > 0 {
			drawW, drawH = drawW*fit, drawH*fit
		}
	}
	return drawW, drawH
}

func measureImageBlock(block render.NativeBlock, src ui.ImageSource, colW, maxImgH, base float32, isDarkPaper bool) (drawW, drawH, totalH float32) {
	if src == nil {
		return 0, 0, 0
	}
	drawW, drawH = resolveImageDrawSize(block, src, colW, maxImgH, base)
	padTop := max(float32(8), block.MarginTop)
	padBot := max(float32(6), block.MarginBottom)
	plate := float32(0)
	if isDarkPaper && block.HasAlpha {
		plate = 20
	}
	totalH = padTop + drawH + plate + padBot
	return
}

func measureTableRowHeight(row []string, isHead bool, family string, base, colW float32) float32 {
	if len(row) == 0 {
		return 24
	}
	cellW := max(float32(36), colW/float32(len(row))-20)
	f := ui.Font{
		Family:     family,
		Size:       base * 0.86,
		LineHeight: 1.45,
	}
	if isHead {
		f.Weight = 600
	}
	maxH := float32(0)
	for _, cell := range row {
		if cell == "" {
			continue
		}
		// TODO(mygo 1.0): ui.ShapeText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
		_, h := ui.ShapeText(cell, f, cellW).Size()
		if h > maxH {
			maxH = h
		}
	}
	if maxH == 0 {
		maxH = base * 0.86 * 1.45
	}
	return maxH + 17 // 8 top + 8 bottom + 1 hairline
}

// paginateBlocks breaks semantic blocks into exact column-height pages using
// MyGo's text shaping geometry so paragraphs split cleanly at line boundaries.
func paginateBlocks(blocks []render.NativeBlock, blockImages map[int]ui.ImageSource, colW, colH, base float32, family string, leading float32, fg, accent style.Color, isDarkPaper bool) []pageColumn {
	if len(blocks) == 0 {
		return []pageColumn{{}}
	}
	const blockGap = float32(10)
	budgetH := max(float32(120), colH-6)
	maxImgH := max(float32(120), colH*0.70)

	var cols []pageColumn
	var cur pageColumn
	usedY := float32(0)

	flush := func() {
		if len(cur.items) > 0 {
			cols = append(cols, cur)
			cur = pageColumn{}
			usedY = 0
		}
	}
	addItem := func(frag pageFragment, h float32) {
		if frag.origIdx >= 0 && frag.origIdx < len(blocks) && frag.runeStart == 0 && frag.runeEnd == 0 {
			frag.runeEnd = blockRuneLen(blocks[frag.origIdx])
		}
		if len(cur.items) > 0 {
			usedY += blockGap
		}
		cur.items = append(cur.items, frag)
		usedY += h
	}
	rem := func() float32 {
		if len(cur.items) == 0 {
			return budgetH
		}
		return budgetH - usedY - blockGap
	}

	for i, orig := range blocks {
		switch orig.Kind {
		case "divider":
			h := float32(21)
			if len(cur.items) > 0 && h > rem() {
				flush()
			}
			addItem(pageFragment{block: orig, origIdx: i}, h)

		case "image":
			src := blockImages[i]
			if src == nil {
				if orig.Alt != "" {
					altBlock := render.NativeBlock{Kind: "caption", Text: orig.Alt, Align: orig.Align}
					layout, _, padBot, _ := shapeBlock(altBlock, false, family, base, leading, colW, fg, accent)
					_, h := layout.Size()
					total := h + padBot
					if len(cur.items) > 0 && total > rem() {
						flush()
					}
					addItem(pageFragment{block: altBlock, origIdx: i}, total)
				}
				continue
			}
			_, _, totalH := measureImageBlock(orig, src, colW, maxImgH, base, isDarkPaper)
			needH := totalH
			if i+1 < len(blocks) && blocks[i+1].Kind == "caption" {
				capLayout, capTop, capBot, _ := shapeBlock(blocks[i+1], false, family, base, leading, colW, fg, accent)
				_, ch := capLayout.Size()
				needH += blockGap + capTop + ch + capBot
			}
			if len(cur.items) > 0 && needH > rem() {
				flush()
			}
			addItem(pageFragment{block: orig, origIdx: i}, totalH)

		case "table":
			if len(orig.Rows) == 0 {
				continue
			}
			rowHs := make([]float32, len(orig.Rows))
			tableTotal := float32(2)
			for rIdx, row := range orig.Rows {
				rowHs[rIdx] = measureTableRowHeight(row, rIdx < orig.HeaderRows, family, base, colW)
				tableTotal += rowHs[rIdx]
			}
			if len(cur.items) > 0 && tableTotal <= budgetH && tableTotal > rem() {
				flush()
			}
			if tableTotal <= rem() || len(orig.Rows) == 1 {
				addItem(pageFragment{block: orig, origIdx: i}, tableTotal)
				continue
			}
			// Split tall table across columns at row boundaries.
			rowStartOffsets, rowEndOffsets := tableRowRuneOffsets(orig.Rows)
			rStart := 0
			for rStart < len(orig.Rows) {
				avail := rem() - 2
				rEnd := rStart
				acc := float32(0)
				for rEnd < len(orig.Rows) && acc+rowHs[rEnd] <= avail+0.5 {
					acc += rowHs[rEnd]
					rEnd++
				}
				if rEnd == rStart {
					if len(cur.items) > 0 {
						flush()
						continue
					}
					acc = rowHs[rStart]
					rEnd = rStart + 1
				}
				sub := orig
				sub.Rows = orig.Rows[rStart:rEnd]
				if rStart > 0 {
					sub.HeaderRows = 0
				}
				addItem(pageFragment{
					block:     sub,
					origIdx:   i,
					cont:      rStart > 0,
					hasMore:   rEnd < len(orig.Rows),
					runeStart: rowStartOffsets[rStart],
					runeEnd:   rowEndOffsets[rEnd-1],
				}, acc+2)
				rStart = rEnd
				if rStart < len(orig.Rows) {
					flush()
				}
			}

		case "math", "audio", "video":
			var h float32
			switch orig.Kind {
			case "math":
				h = mathBlockHeight(orig, family, base)
			case "audio":
				h = max(float32(88), base*4.8) + max(float32(8), orig.MarginTop) + max(float32(8), orig.MarginBottom)
			default:
				h = base*17 + 24 + max(float32(8), orig.MarginTop) + max(float32(8), orig.MarginBottom)
			}
			if len(cur.items) > 0 && h > rem() {
				flush()
			}
			addItem(pageFragment{block: orig, origIdx: i}, h)

		case "heading":
			layout, padTop, padBot, _ := shapeBlock(orig, false, family, base, leading, colW, fg, accent)
			if len(cur.items) == 0 {
				padTop = min(padTop, 8)
			}
			_, th := layout.Size()
			totalH := padTop + th + padBot
			keepFollow := base * leading * 2.2
			if len(cur.items) > 0 && totalH+keepFollow > rem() {
				flush()
				padTop = min(padTop, 8)
				totalH = padTop + th + padBot
			}
			addItem(pageFragment{block: orig, origIdx: i}, totalH)

		default:
			// Paragraph, caption, quote, list, code: line-exact splitting across columns.
			frag := orig
			cont := false
			origText := blockPlainString(orig)
			origRunes := u16TextRuneCount(origText)
			fragOriginU16 := 0
			fragRuneStart := 0
			splittable := orig.Kind == "paragraph" || orig.Kind == "quote" || orig.Kind == "list" || orig.Kind == "code"
			for {
				layout, padTop, padBot, _ := shapeBlock(frag, cont, family, base, leading, colW, fg, accent)
				_, th := layout.Size()
				totalH := padTop + th + padBot
				avail := rem()

				if totalH <= avail+0.5 {
					addItem(pageFragment{block: frag, origIdx: i, cont: cont, runeStart: fragRuneStart, runeEnd: origRunes}, totalH)
					break
				}
				if !splittable {
					if len(cur.items) > 0 {
						flush()
						continue
					}
					addItem(pageFragment{block: frag, origIdx: i, cont: cont, runeStart: fragRuneStart, runeEnd: origRunes}, totalH)
					break
				}

				lines := layout.Lines()
				if len(lines) <= 1 {
					if len(cur.items) > 0 {
						flush()
						continue
					}
					addItem(pageFragment{block: frag, origIdx: i, cont: cont, runeStart: fragRuneStart, runeEnd: origRunes}, totalH)
					break
				}

				availTextH := avail - padTop - padBot
				fitCount := 0
				for k, ln := range lines {
					if ln.Rect.Y+ln.Rect.H <= availTextH+0.5 {
						fitCount = k + 1
					} else {
						break
					}
				}
				// Orphan / widow control.
				if len(cur.items) > 0 && fitCount < 2 {
					flush()
					continue
				}
				if fitCount >= 3 && len(lines)-fitCount == 1 {
					fitCount--
				}
				if fitCount <= 0 {
					fitCount = 1
				}
				if fitCount >= len(lines) {
					addItem(pageFragment{block: frag, origIdx: i, cont: cont, runeStart: fragRuneStart, runeEnd: origRunes}, totalH)
					break
				}

				headEnd := lines[fitCount-1].End
				tailStart := lines[fitCount].Start
				head, tail, ok := sliceBlockUTF16(frag, cont, headEnd, tailStart)
				if !ok {
					if len(cur.items) > 0 {
						flush()
						continue
					}
					addItem(pageFragment{block: frag, origIdx: i, cont: cont, runeStart: fragRuneStart, runeEnd: origRunes}, totalH)
					break
				}
				indent := blockIndentU16(frag, cont)
				rawHead := max(0, headEnd-indent)
				rawTail := max(0, tailStart-indent)
				headAbsEnd := fragOriginU16 + rawHead
				tailAbsStart := fragOriginU16 + rawTail
				headRuneEnd := runeOffsetAtUTF16(origText, headAbsEnd)
				tailRuneStart := runeOffsetAtUTF16(origText, tailAbsStart)
				if headRuneEnd <= fragRuneStart {
					headRuneEnd = min(origRunes, fragRuneStart+1)
				}
				if tailRuneStart < headRuneEnd {
					tailRuneStart = headRuneEnd
				}
				if tailRuneStart > origRunes {
					tailRuneStart = origRunes
				}
				headH := padTop + lines[fitCount-1].Rect.Y + lines[fitCount-1].Rect.H
				if frag.Kind == "code" {
					headH += padBot
				}
				addItem(pageFragment{
					block:     head,
					origIdx:   i,
					cont:      cont,
					hasMore:   true,
					runeStart: fragRuneStart,
					runeEnd:   headRuneEnd,
				}, headH)
				flush()
				frag = tail
				cont = true
				fragOriginU16 = tailAbsStart
				fragRuneStart = tailRuneStart
			}
		}
	}
	flush()
	if len(cols) == 0 {
		return []pageColumn{{}}
	}
	return cols
}
