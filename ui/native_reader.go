package ui

import (
	"fmt"
	"runtime"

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

// nativePageView draws the current page edge-to-edge with native MyGo widgets:
// text formats become balanced editorial typography, while PDF and comic pages
// are rendered as shadowed matte bitmaps.
func (a *App) nativePageView(c *ui.Context) {
	t := c.Theme()
	bg, fg, muted := readerPageColors(t, a.theme)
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
			if a.theme == "dark" || (a.theme == "" && t.Dark) {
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
		padH := (w - 680) / 2
		if padH < 40 {
			padH = 40
		}
		if padH > 220 {
			padH = 220
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Gap(16).Padding(44, padH, 56, padH).Children(func() {
				if len(a.page.Blocks) == 0 {
					ui.Text(c, a.m(c).ReaderLoadingPage()).Font(family).FontSize(base * 0.85).TextColor(muted)
					return
				}
				for _, block := range a.page.Blocks {
					switch block.Kind {
					case "heading":
						factor := float32(1.24)
						switch block.Level {
						case 1:
							factor = 1.62
						case 2:
							factor = 1.38
						case 3:
							factor = 1.18
						}
						ui.Text(c, block.Text).
							Font(family).
							FontSize(base * factor).
							FontWeight(700).
							LetterSpacing(-0.25).
							TextColor(fg).
							LineHeight(1.32).
							Padding(16, 0, 4, 0)
					case "quote":
						ui.Row(c).Gap(14).AlignItems(ui.Stretch).Padding(4, 0).Children(func() {
							ui.Column(c).Width(3).Background(fg.Alpha(0.22)).Radius(2)
							ui.Text(c, block.Text).Font(family).FontSize(base * 0.96).Italic().TextColor(muted).LineHeight(leading).Grow(1)
						})
					case "list":
						ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
							ui.Text(c, "•").FontSize(base).TextColor(muted)
							ui.Text(c, block.Text).Font(family).FontSize(base).TextColor(fg).LineHeight(leading).Grow(1)
						})
					case "code":
						ui.Text(c, block.Text).
							Font(nativeFontFamily("mono")).
							FontSize(base * 0.82).
							TextColor(fg).
							LineHeight(1.55).
							Padding(14, 16).
							Background(fg.Alpha(0.05)).
							Radius(8)
					case "divider":
						ui.Box(c).Height(1).FillWidth().Background(fg.Alpha(0.10)).Margin(10, 0)
					default:
						ui.Text(c, block.Text).Font(family).FontSize(base).TextColor(fg).LineHeight(leading)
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
