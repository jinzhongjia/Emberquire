package ui

import (
	"fmt"
	"runtime"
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
	mono := nativeFontFamily("mono")
	var spans []ui.Span
	if needsFirstLineIndent(block) {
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

func renderBlockText(c *ui.Context, block render.NativeBlock, family string, size, leading float32, fg, accent ui.Color, bold bool) ui.Element {
	useRich := len(block.Spans) > 0 || needsFirstLineIndent(block)
	var el ui.Element
	if useRich {
		el = ui.RichText(c, buildUISpans(block, size, fg, accent)...)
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

// nativePageView draws the current page edge-to-edge with native MyGo widgets:
// text formats become styled typographic blocks with embedded images/SVGs and
// tables, while PDF and comic pages are rendered as shadowed matte bitmaps.
func (a *App) nativePageView(c *ui.Context) {
	t := c.Theme()
	bg, fg, muted := readerPageColors(t, a.theme)
	isDarkPaper := a.theme == "dark" || (a.theme == "" && t.Dark)
	scale := a.scale
	if scale < 0.6 || scale > 2 {
		scale = 1
	}
	base := float32(17.5 * scale)
	family := nativeFontFamily(a.font)
	leading := float32(a.leading)
	if leading < 1.2 || leading > 3 {
		leading = 1.88
	}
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
			winW, winH := c.Size()
			drawerW := float32(0)
			switch a.panel {
			case "toc":
				if a.reader != nil && len(a.reader.TOC) > 0 {
					drawerW = 269
				}
			case "marks":
				drawerW = 273
			case "find":
				drawerW = 297
			case "notes":
				drawerW = 305
			case "ai":
				drawerW = 341
			}
			topBarH := max(float32(48), c.TitleBar().Height) + 1
			const bottomBarH = float32(43)
			availW := max(float32(120), winW-drawerW-48)
			availH := max(float32(120), winH-topBarH-bottomBarH-48)
			imgW, imgH := ui.ImageSize(a.pageImage)

			ui.Column(c).Fill().Padding(24).AlignItems(ui.Center).Justify(ui.Center).Background(matteBg).Children(func() {
				if imgW > 0 && imgH > 0 {
					fit := min(availW/imgW, availH/imgH)
					drawW, drawH := imgW*fit, imgH*fit
					ui.Box(c).Size(drawW, drawH).Radius(4).Shadow(0, 8, 28, -2, shadowCol).Children(func() {
						ui.Box(c).Size(drawW, drawH).Radius(4).Clip().Border(1, borderCol).Children(func() {
							ui.Image(c, a.pageImage).Fit(ui.FillBox).Size(drawW, drawH)
						})
					})
					return
				}
				ui.Image(c, a.pageImage).Fit(ui.Contain).MaxWidthPercent(100).MaxHeightPercent(100)
			})
			return
		}
		w, _ := c.Size()
		drawerW := float32(0)
		switch a.panel {
		case "toc":
			if a.reader != nil && len(a.reader.TOC) > 0 {
				drawerW = 269
			}
		case "marks":
			drawerW = 273
		case "find":
			drawerW = 297
		case "notes":
			drawerW = 305
		case "ai":
			drawerW = 341
		}
		viewW := max(float32(360), w-drawerW)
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
					switch block.Kind {
					case "image":
						src := a.blockImages[i]
						if src == nil {
							if block.Alt != "" {
								ui.Text(c, block.Alt).Font(family).FontSize(base * 0.82).TextColor(muted).FillWidth().TextAlign(textAlignFor(block.Align))
							}
							continue
						}
						imgW, imgH := ui.ImageSize(src)
						maxW := contentW
						const maxH = float32(520)
						drawW, drawH := imgW, imgH
						if imgW > 0 && imgH > 0 {
							fit := min(float32(1), min(maxW/imgW, maxH/imgH))
							if fit <= 0 {
								fit = 1
							}
							drawW, drawH = imgW*fit, imgH*fit
						}
						align := textAlignFor(block.Align)
						if block.Align == "" {
							align = ui.Center
						}
						padTop := max(float32(8), block.MarginTop)
						padBot := max(float32(6), block.MarginBottom)
						ui.Row(c).FillWidth().Justify(align).Padding(padTop, 0, padBot, 0).Children(func() {
							renderImg := func() {
								el := ui.Image(c, src).Fit(ui.Contain)
								if drawW > 0 && drawH > 0 {
									el.Size(drawW, drawH)
								} else {
									el.MaxWidth(maxW).MaxHeight(maxH)
								}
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
						factor := float32(1.22)
						switch block.Level {
						case 1:
							factor = 1.62
						case 2:
							factor = 1.38
						case 3:
							factor = 1.18
						case 4:
							factor = 1.10
						}
						if block.FontScale > 0 {
							factor = block.FontScale
						}
						padTop := max(float32(16), block.MarginTop)
						padBot := max(float32(4), block.MarginBottom)
						el := renderBlockText(c, block, family, base*factor, 1.34, fg, t.Accent, true)
						el.LetterSpacing(-0.25).Padding(padTop, 0, padBot, 0)
					case "caption":
						size := base * 0.84
						if block.FontScale > 0 {
							size = base * block.FontScale
						}
						el := renderBlockText(c, block, family, size, 1.45, muted, t.Accent, false)
						el.Padding(0, 0, max(float32(6), block.MarginBottom), 0)
					case "quote":
						ui.Row(c).Gap(14).AlignItems(ui.Stretch).FillWidth().Padding(max(float32(4), block.MarginTop), 0, max(float32(4), block.MarginBottom), 0).Children(func() {
							ui.Column(c).Width(3).Background(fg.Alpha(0.22)).Radius(2)
							renderBlockText(c, block, family, base*0.95, leading, muted, t.Accent, false).Italic().Grow(1)
						})
					case "list":
						ui.Row(c).Gap(10).AlignItems(ui.Start).FillWidth().Children(func() {
							ui.Text(c, "•").FontSize(base).TextColor(muted)
							renderBlockText(c, block, family, base, leading, fg, t.Accent, false).Grow(1)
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
						el := renderBlockText(c, block, family, size, leading, fg, t.Accent, false)
						if block.MarginTop > 0 || block.MarginBottom > 0 {
							el.Padding(block.MarginTop, 0, block.MarginBottom, 0)
						}
					}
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
