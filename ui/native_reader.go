package ui

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"

	"emberquire/internal/render"
	"github.com/egoist/mygo/ui"
)

// readerPageColors resolves the reading surface colors. "auto" follows
// the app theme; explicit reader themes keep their own crisp paper/ink pairs.
func readerPageColors(t *ui.Theme, readerTheme string) (bg, fg, muted ui.Color) {
	switch readerTheme {
	case "light":
		return ui.Hex("#fcfcfb"), ui.Hex("#1d1d1f"), ui.Hex("#76767a")
	case "dark":
		return ui.Hex("#141416"), ui.Hex("#dcdce0"), ui.Hex("#86868e")
	case "sepia":
		return ui.Hex("#f7f1e3"), ui.Hex("#3d3226"), ui.Hex("#8a7965")
	case "eink":
		return ui.Hex("#ffffff"), ui.Hex("#000000"), ui.Hex("#4a4a4a")
	}
	return t.Background, t.Text, t.TextMuted
}

// readerChromeColors harmonizes reader toolbars and borders with the active
// paper theme so Sepia, Dark, Light, E-Ink, and Auto all feel seamless.
func readerChromeColors(t *ui.Theme, readerTheme string) (barBg, border, controlHover ui.Color) {
	switch readerTheme {
	case "light":
		return ui.Hex("#f6f6f5"), ui.RGBA(0, 0, 0, 0.08), ui.RGBA(0, 0, 0, 0.06)
	case "dark":
		return ui.Hex("#1c1c1f"), ui.RGBA(255, 255, 255, 0.09), ui.RGBA(255, 255, 255, 0.08)
	case "sepia":
		return ui.Hex("#efe7d6"), ui.RGBA(61, 50, 38, 0.12), ui.RGBA(61, 50, 38, 0.07)
	case "eink":
		return ui.Hex("#ffffff"), ui.Hex("#d4d4d4"), ui.RGBA(0, 0, 0, 0.06)
	}
	if t.Dark {
		return ui.Hex("#1c1c1f"), ui.RGBA(255, 255, 255, 0.09), ui.RGBA(255, 255, 255, 0.08)
	}
	return ui.Hex("#f7f7f8"), ui.RGBA(0, 0, 0, 0.08), ui.RGBA(0, 0, 0, 0.06)
}

// nativeFontFamily maps a reader font choice to a system family that has
// Chinese coverage on the current desktop platform.
func nativeFontFamily(name string) string {
	switch runtime.GOOS {
	case "windows":
		switch name {
		case "sans":
			return "Microsoft YaHei"
		case "kai":
			return "KaiTi"
		case "mono":
			return "Consolas"
		}
		return "SimSun"
	case "linux":
		switch name {
		case "sans":
			return "Noto Sans CJK SC"
		case "kai":
			return "AR PL UKai CN"
		case "mono":
			return "DejaVu Sans Mono"
		}
		return "Noto Serif CJK SC"
	}
	switch name {
	case "sans":
		return "PingFang SC"
	case "kai":
		return "Kaiti SC"
	case "mono":
		return "Menlo"
	}
	return "Songti SC"
}

func (a *App) drawerWidth() float32 {
	switch a.panel {
	case "toc":
		if a.reader != nil && len(a.reader.TOC) > 0 {
			return 269
		}
	case "marks":
		return 273
	case "find":
		return 297
	case "notes":
		return 305
	case "ai":
		return 341
	}
	return 0
}

func (a *App) readerCanvasSize(c *ui.Context) (viewW, viewH float32) {
	winW, winH := c.Size()
	topBarH := max(float32(48), c.TitleBar().Height) + 1
	const bottomBarH = float32(43)
	viewW = max(float32(360), winW-a.drawerWidth())
	viewH = max(float32(200), winH-topBarH-bottomBarH)
	return
}

func clampFontSize(px float64) float64 {
	if math.IsNaN(px) || px <= 0 {
		return 18
	}
	if px < 12 {
		return 12
	}
	if px > 36 {
		return 36
	}
	return math.Round(px*2) / 2
}

func clampFontScale(s float64) float64 {
	if math.IsNaN(s) || s < 0.6 || s > 2 {
		return 1
	}
	return s
}

func formatFontSize(px float64) string {
	return strconv.FormatFloat(clampFontSize(px), 'f', -1, 64)
}

func (a *App) resolvedFontSize() float64 {
	if a.fontSize >= 12 && a.fontSize <= 36 {
		return clampFontSize(a.fontSize)
	}
	if a.scale >= 0.6 && a.scale <= 2 {
		return clampFontSize(a.scale * 18)
	}
	return 18
}

func (a *App) readerStyleParams(c *ui.Context) (bg, fg, muted ui.Color, isDarkPaper bool, scale, base float32, family string, leading float32) {
	t := c.Theme()
	bg, fg, muted = readerPageColors(t, a.theme)
	isDarkPaper = a.theme == "dark" || (a.theme == "" && t.Dark)
	px := a.resolvedFontSize()
	scale = float32(clampFontScale(px / 18.0))
	base = float32(px)
	family = nativeFontFamily(a.font)
	leading = float32(a.leading)
	if leading < 1.2 || leading > 3 {
		leading = 1.88
	}
	return
}

func textAlignFor(align string) ui.Align {
	switch align {
	case "center":
		return ui.Center
	case "right":
		return ui.End
	default:
		return ui.Start
	}
}

func needsFirstLineIndent(block render.NativeBlock) bool {
	if block.Kind != "paragraph" || block.Indent < 0.8 {
		return false
	}
	if block.Align == "center" || block.Align == "right" {
		return false
	}
	if strings.HasPrefix(block.Text, "\u3000") {
		return false
	}
	return true
}

func buildUISpans(block render.NativeBlock, size float32, fg, accent ui.Color) []ui.Span {
	return buildUISpansFor(block, size, fg, accent, false)
}

func buildUISpansFor(block render.NativeBlock, size float32, fg, accent ui.Color, cont bool) []ui.Span {
	mono := nativeFontFamily("mono")
	var spans []ui.Span
	if !cont && needsFirstLineIndent(block) {
		spans = append(spans, ui.Span{Text: "\u3000\u3000"})
	}
	if len(block.Spans) == 0 {
		spans = append(spans, ui.Span{Text: block.Text})
		return spans
	}
	for _, s := range block.Spans {
		sp := ui.Span{
			Text:          s.Text,
			Italic:        s.Italic,
			Underline:     s.Underline,
			Strikethrough: s.Strikethrough,
		}
		if s.Bold {
			sp.Weight = 700
		}
		if s.Code {
			sp.Font = mono
			sp.Size = size * 0.86
			sp.Background = fg.Alpha(0.06)
			sp.Radius = 4
			sp.PaddingX = 4
		}
		if s.Sup {
			sp.Size = size * 0.74
			sp.BaselineShift = size * 0.32
		} else if s.Sub {
			sp.Size = size * 0.74
			sp.BaselineShift = -size * 0.18
		}
		if s.Link {
			sp.Color = accent
			sp.Underline = true
		}
		spans = append(spans, sp)
	}
	return spans
}

func renderBlockTextFor(c *ui.Context, block render.NativeBlock, family string, size, leading float32, fg, accent ui.Color, bold, cont bool) ui.Element {
	useRich := len(block.Spans) > 0 || (!cont && needsFirstLineIndent(block))
	var el ui.Element
	if useRich {
		el = ui.RichText(c, buildUISpansFor(block, size, fg, accent, cont)...)
	} else {
		el = ui.Text(c, block.Text)
	}
	el.Font(family).FontSize(size).TextColor(fg).LineHeight(leading).FillWidth().TextAlign(textAlignFor(block.Align))
	if bold || block.Bold {
		el.FontWeight(700)
	}
	if block.Italic {
		el.Italic()
	}
	return el
}

func renderNativeBlock(c *ui.Context, frag pageFragment, base float32, family string, leading, colW, maxImgH float32, fg, muted, accent ui.Color, isDarkPaper bool, blockImages map[int]ui.ImageSource, colTop bool) {
	block := frag.block
	switch block.Kind {
	case "image":
		src := blockImages[frag.origIdx]
		if src == nil {
			if block.Alt != "" {
				ui.Text(c, block.Alt).Font(family).FontSize(base * 0.82).TextColor(muted).FillWidth().TextAlign(textAlignFor(block.Align))
			}
			return
		}
		drawW, drawH := resolveImageDrawSize(block, src, colW, maxImgH, base)
		align := textAlignFor(block.Align)
		if block.Align == "" {
			align = ui.Center
		}
		padTop := max(float32(8), block.MarginTop)
		padBot := max(float32(6), block.MarginBottom)
		ui.Row(c).FillWidth().Justify(align).Padding(padTop, 0, padBot, 0).Children(func() {
			renderImg := func() {
				el := ui.Image(c, src).Fit(ui.Contain).Size(drawW, drawH)
				if block.Alt != "" {
					el.Tooltip(block.Alt)
				}
			}
			if isDarkPaper && block.HasAlpha {
				ui.Box(c).Padding(10).Radius(8).Background(ui.Hex("#ececee")).Children(renderImg)
			} else {
				renderImg()
			}
		})
	case "heading":
		factor := headingFactor(block)
		padTop := max(float32(16), block.MarginTop)
		if colTop {
			padTop = min(padTop, 8)
		}
		padBot := max(float32(4), block.MarginBottom)
		el := renderBlockTextFor(c, block, family, base*factor, 1.34, fg, accent, true, false)
		el.LetterSpacing(-0.25).Padding(padTop, 0, padBot, 0)
	case "caption":
		size := base * 0.84
		if block.FontScale > 0 {
			size = base * block.FontScale
		}
		el := renderBlockTextFor(c, block, family, size, 1.45, muted, accent, false, frag.cont)
		el.Padding(0, 0, max(float32(6), block.MarginBottom), 0)
	case "quote":
		padTop := max(float32(4), block.MarginTop)
		if frag.cont {
			padTop = 0
		}
		padBot := max(float32(4), block.MarginBottom)
		if frag.hasMore {
			padBot = 0
		}
		ui.Row(c).Gap(14).AlignItems(ui.Stretch).FillWidth().Padding(padTop, 0, padBot, 0).Children(func() {
			ui.Column(c).Width(3).Background(fg.Alpha(0.22)).Radius(2)
			renderBlockTextFor(c, block, family, base*0.95, leading, muted, accent, false, frag.cont).Italic().Grow(1)
		})
	case "list":
		ui.Row(c).Gap(10).AlignItems(ui.Start).FillWidth().Children(func() {
			if frag.cont {
				ui.Box(c).Width(8).Shrink(0)
			} else {
				ui.Text(c, "•").FontSize(base).TextColor(muted).Width(8).Shrink(0)
			}
			renderBlockTextFor(c, block, family, base, leading, fg, accent, false, frag.cont).Grow(1)
		})
	case "code":
		ui.Text(c, block.Text).
			Font(nativeFontFamily("mono")).
			FontSize(base * 0.82).
			TextColor(fg).
			LineHeight(1.55).
			FillWidth().
			Padding(14, 16).
			Background(fg.Alpha(0.05)).
			Radius(8)
	case "table":
		ui.Column(c).FillWidth().Border(1, fg.Alpha(0.14)).Radius(8).Clip().Padding(0).Gap(0).Children(func() {
			for rIdx, row := range block.Rows {
				isHead := rIdx < block.HeaderRows
				rowBg := ui.Transparent
				if isHead {
					rowBg = fg.Alpha(0.06)
				} else if (rIdx-block.HeaderRows)%2 == 1 {
					rowBg = fg.Alpha(0.025)
				}
				if rIdx > 0 {
					ui.Box(c).Height(1).FillWidth().Background(fg.Alpha(0.10))
				}
				ui.Row(c).FillWidth().Background(rowBg).Children(func() {
					for cIdx, cell := range row {
						if cIdx > 0 {
							ui.Box(c).Width(1).FillHeight().Background(fg.Alpha(0.08))
						}
						txt := ui.Text(c, cell).Font(family).FontSize(base * 0.86).TextColor(fg).LineHeight(1.45).Grow(1).Padding(8, 10)
						if isHead {
							txt.FontWeight(600)
						}
					}
				})
			}
		})
	case "divider":
		ui.Box(c).Height(1).FillWidth().Background(fg.Alpha(0.12)).Margin(10, 0)
	default:
		size := base
		if block.FontScale > 0 {
			size = base * block.FontScale
		}
		el := renderBlockTextFor(c, block, family, size, leading, fg, accent, false, frag.cont)
		padTop := block.MarginTop
		if frag.cont {
			padTop = 0
		}
		padBot := block.MarginBottom
		if frag.hasMore {
			padBot = 0
		}
		if padTop > 0 || padBot > 0 {
			el.Padding(padTop, 0, padBot, 0)
		}
	}
}

func (a *App) ensurePagination(c *ui.Context, viewW, viewH float32, effCols int) []pageColumn {
	t := c.Theme()
	_, fg, _, isDarkPaper, _, base, family, leading := a.readerStyleParams(c)
	_, _, _, _, _, colW, colH := spreadGeometry(viewW, viewH, effCols)
	key := pageCacheKey{
		pageGen:    a.pageGen,
		blockCount: len(a.page.Blocks),
		colW:       int(math.Round(float64(colW))),
		colH:       int(math.Round(float64(colH))),
		baseSize:   int(math.Round(float64(base * 10))),
		leading:    int(math.Round(float64(leading * 100))),
		font:       family,
		dark:       isDarkPaper,
	}
	var cols []pageColumn
	if a.pageCache.valid && a.pageCache.key == key {
		cols = a.pageCache.cols
	} else {
		cols = paginateBlocks(a.page.Blocks, a.blockImages, colW, colH, base, family, leading, fg, t.Accent, isDarkPaper)
		a.pageCache = pagePaginationCache{
			valid: true,
			key:   key,
			cols:  cols,
		}
	}
	spreadCount := max(1, (len(cols)+effCols-1)/effCols)
	if a.landAtEnd {
		a.spreadIdx = spreadCount - 1
		a.landAtEnd = false
	}
	if a.spreadIdx >= spreadCount {
		a.spreadIdx = spreadCount - 1
	}
	if a.spreadIdx < 0 {
		a.spreadIdx = 0
	}
	a.spreadTotal = spreadCount
	return cols
}

func renderBitmapSheet(c *ui.Context, src ui.ImageSource, availW, availH float32, shadowCol, borderCol ui.Color) {
	imgW, imgH := ui.ImageSize(src)
	if imgW > 0 && imgH > 0 {
		fit := min(availW/imgW, availH/imgH)
		drawW, drawH := imgW*fit, imgH*fit
		ui.Box(c).Size(drawW, drawH).Radius(4).Shadow(0, 8, 28, -2, shadowCol).Children(func() {
			ui.Box(c).Size(drawW, drawH).Radius(4).Clip().Border(1, borderCol).Children(func() {
				ui.Image(c, src).Fit(ui.FillBox).Size(drawW, drawH)
			})
		})
		return
	}
	ui.Image(c, src).Fit(ui.Contain).MaxWidth(availW).MaxHeight(availH)
}

// nativePageView draws the current page edge-to-edge with native MyGo widgets:
// text formats become styled typographic blocks (1-column scroll or 2/3-page
// book spread), while PDF and comic pages are rendered as shadowed matte bitmaps.
func (a *App) nativePageView(c *ui.Context) {
	t := c.Theme()
	bg, fg, muted, isDarkPaper, _, base, family, leading := a.readerStyleParams(c)
	viewW, viewH := a.readerCanvasSize(c)
	effCols := effectiveColumns(a.columns, viewW)

	ui.Column(c).Grow(1).FillHeight().Clip().Background(bg).Children(func() {
		if a.pageImage != nil {
			matteBg := bg.Mix(fg, 0.04)
			shadowCol := ui.RGBA(0, 0, 0, 0.16)
			borderCol := ui.RGBA(0, 0, 0, 0.06)
			if isDarkPaper {
				matteBg = ui.Hex("#0e0e10")
				shadowCol = ui.RGBA(0, 0, 0, 0.55)
				borderCol = ui.RGBA(255, 255, 255, 0.08)
			}
			imgs := a.spreadPages
			if len(imgs) == 0 {
				imgs = []ui.ImageSource{a.pageImage}
			}
			show := min(effCols, len(imgs))
			availW := max(float32(120), viewW-48)
			availH := max(float32(120), viewH-48)

			ui.Column(c).Fill().Padding(24).AlignItems(ui.Center).Justify(ui.Center).Background(matteBg).Children(func() {
				if show <= 1 {
					renderBitmapSheet(c, imgs[0], availW, availH, shadowCol, borderCol)
					return
				}
				gap := float32(16)
				if show == 3 {
					gap = 14
				}
				slotW := max(float32(80), (availW-gap*float32(show-1))/float32(show))
				ui.Row(c).Gap(gap).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					for i := 0; i < show; i++ {
						renderBitmapSheet(c, imgs[i], slotW, availH, shadowCol, borderCol)
					}
				})
			})
			return
		}

		if effCols >= 2 {
			cols := a.ensurePagination(c, viewW, viewH, effCols)
			outerX, gutter, padTop, padBot, footerH, colW, _ := spreadGeometry(viewW, viewH, effCols)
			maxImgH := max(float32(120), (viewH-padTop-padBot-footerH)*0.70)
			dividerColor := fg.Alpha(0.08)
			if isDarkPaper {
				dividerColor = fg.Alpha(0.10)
			}

			ui.Column(c).Fill().Background(bg).Padding(padTop, outerX, padBot, outerX).Children(func() {
				ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
					for slot := 0; slot < effCols; slot++ {
						if slot > 0 {
							ui.Row(c).Width(gutter).FillHeight().Shrink(0).Center().Padding(8, 0, footerH+8, 0).Children(func() {
								ui.Box(c).Width(1).FillHeight().Background(dividerColor)
							})
						}
						colIdx := a.spreadIdx*effCols + slot
						ui.Column(c).Width(colW).FillHeight().Shrink(0).Children(func() {
							ui.Column(c).Grow(1).FillWidth().Clip().Gap(10).Children(func() {
								if len(a.page.Blocks) == 0 {
									if slot == 0 {
										ui.Text(c, a.m(c).ReaderLoadingPage()).Font(family).FontSize(base * 0.85).TextColor(muted)
									}
									return
								}
								if colIdx >= len(cols) {
									return
								}
								for j, frag := range cols[colIdx].items {
									renderNativeBlock(c, frag, base, family, leading, colW, maxImgH, fg, muted, t.Accent, isDarkPaper, a.blockImages, j == 0)
								}
							})
							ui.Row(c).Height(footerH).FillWidth().Center().Children(func() {
								if len(a.page.Blocks) > 0 && colIdx < len(cols) {
									ui.Text(c, fmt.Sprintf("%d / %d", colIdx+1, len(cols))).
										FontSize(11).
										TextColor(muted).
										Opacity(0.65)
								}
							})
						})
					}
				})
			})
			return
		}

		// Single-column continuous vertical reading flow.
		padH := (viewW - 680) / 2
		if padH < 40 {
			padH = 40
		}
		if padH > 220 {
			padH = 220
		}
		contentW := max(float32(280), viewW-2*padH)

		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Gap(12).Padding(44, padH, 56, padH).FillWidth().Children(func() {
				if len(a.page.Blocks) == 0 {
					ui.Text(c, a.m(c).ReaderLoadingPage()).Font(family).FontSize(base * 0.85).TextColor(muted)
					return
				}
				for i, block := range a.page.Blocks {
					renderNativeBlock(c, pageFragment{block: block, origIdx: i}, base, family, leading, contentW, 520, fg, muted, t.Accent, isDarkPaper, a.blockImages, false)
				}
				if a.reader != nil {
					ui.Text(c, fmt.Sprintf("%d / %d", a.reader.Position()+1, a.reader.Count)).
						FontSize(11.5).
						TextColor(muted).
						Opacity(0.75).
						AlignSelf(ui.Center).
						Padding(24, 0, 8, 0)
				}
			})
		})
	})
}
