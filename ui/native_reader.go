package ui

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo/ui"
)

// readerPageColors resolves the reading surface colors. "auto" follows
// the app theme; the explicit reader themes keep their own paper/ink pairs.
func readerPageColors(t *ui.Theme, readerTheme string) (bg, fg, muted ui.Color) {
	switch readerTheme {
	case "light":
		return ui.Hex("#fafafa"), ui.Hex("#1a1a1a"), ui.Hex("#6f6a63")
	case "dark":
		return ui.Hex("#16181d"), ui.Hex("#d6d8dc"), ui.Hex("#9a9da5")
	case "sepia":
		return ui.Hex("#f6f0e4"), ui.Hex("#3b3127"), ui.Hex("#7a6a58")
	case "eink":
		return ui.Hex("#ffffff"), ui.Hex("#000000"), ui.Hex("#3b3b3b")
	}
	return t.Surface, t.Text, t.TextMuted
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

// nativePageView draws the current page entirely with native MyGo
// widgets: text formats become typographic blocks, while PDF and comic
// pages are decoded bitmaps shown with Image.
func (a *App) nativePageView(c *ui.Context) {
	t := c.Theme()
	bg, fg, muted := readerPageColors(t, a.theme)
	scale := a.scale
	if scale < 0.6 || scale > 2 {
		scale = 1
	}
	base := float32(17 * scale)
	family := nativeFontFamily(a.font)
	leading := float32(a.leading)
	if leading < 1.2 || leading > 3 {
		leading = 1.85
	}
	ui.Column(c).Grow(1).Clip().Radius(12).Background(bg).Border(1, t.Border).Children(func() {
		if a.pageImage != nil {
			ui.Column(c).Fill().Padding(12).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Image(c, a.pageImage).Fit(ui.Contain).MaxWidthPercent(100).MaxHeightPercent(100)
			})
			return
		}
		w, _ := c.Size()
		padH := (w - 760) / 2
		if padH < 36 {
			padH = 36
		}
		if padH > 160 {
			padH = 160
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Gap(14).Padding(32, padH).Children(func() {
				if len(a.page.Blocks) == 0 {
					ui.Text(c, "正在载入页面…").Font(family).FontSize(base * 0.85).TextColor(muted)
					return
				}
				for _, block := range a.page.Blocks {
					switch block.Kind {
					case "heading":
						factor := float32(1.25)
						switch block.Level {
						case 1:
							factor = 1.65
						case 2:
							factor = 1.4
						case 3:
							factor = 1.18
						}
						ui.Text(c, block.Text).Font(family).FontSize(base * factor).Bold().TextColor(fg).LineHeight(1.35)
					case "quote":
						ui.Row(c).Gap(10).AlignItems(ui.Stretch).Children(func() {
							ui.Column(c).Width(3).Background(t.Accent).Radius(2)
							ui.Text(c, block.Text).Font(family).FontSize(base * 0.96).Italic().TextColor(muted).LineHeight(leading).Grow(1)
						})
					case "list":
						ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
							ui.Text(c, "•").FontSize(base).TextColor(t.Accent)
							ui.Text(c, block.Text).Font(family).FontSize(base).TextColor(fg).LineHeight(leading).Grow(1)
						})
					case "code":
						ui.Text(c, block.Text).Font(nativeFontFamily("mono")).FontSize(base * 0.82).TextColor(fg).LineHeight(1.5).Padding(12).Background(t.SurfaceHover).Radius(8)
					case "divider":
						ui.Divider(c).Margin(8, 0)
					default:
						ui.Text(c, block.Text).Font(family).FontSize(base).TextColor(fg).LineHeight(leading)
					}
				}
				if a.reader != nil {
					ui.Text(c, fmt.Sprintf("%d / %d", a.reader.Position()+1, a.reader.Count)).FontSize(12).TextColor(muted).AlignSelf(ui.Center).Padding(18, 0, 6, 0)
				}
			})
		})
	})
}
