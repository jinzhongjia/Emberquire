package render

import (
	"fmt"
	"math"
)

// safetyCSS always wins over the session style: it disables motion in
// served book content regardless of the chosen theme.
const safetyCSS = `*{animation:none!important;transition:none!important;scroll-behavior:auto!important}`

var fontStacks = map[string]string{
	"serif": "Georgia,'Songti SC',serif",
	"sans":  "-apple-system,'PingFang SC','Helvetica Neue',sans-serif",
	"kai":   "'Kaiti SC','STKaiti',KaiTi,serif",
	"mono":  "'SF Mono',Menlo,monospace",
}

// FontStack resolves a reader font name to a CSS family stack.
func FontStack(name string) string {
	if stack, ok := fontStacks[name]; ok {
		return stack
	}
	return fontStacks["serif"]
}

// ReaderCSS builds the stylesheet served with each chapter. theme is
// "light", "dark", "sepia" or anything else for the system default.
// font is a FontStack name; empty falls back to serif. lineHeight is
// clamped to 1.2–3, zero selects the default. vertical switches the body
// to vertical-rl for CJK vertical reading.
func ReaderCSS(scale float64, theme, font string, lineHeight float64, vertical bool) string {
	if scale < 0.6 || scale > 2 || math.IsNaN(scale) {
		scale = 1
	}
	size := int(math.Round(20 * scale))
	scheme := "light dark"
	bg, fg := "", ""
	switch theme {
	case "light":
		scheme, bg, fg = "light", "#fafafa", "#1a1a1a"
	case "dark":
		scheme, bg, fg = "dark", "#16181d", "#d6d8dc"
	case "sepia":
		scheme, bg, fg = "light", "#f6f0e4", "#3b3127"
	case "eink":
		// High-contrast monochrome for e-ink displays: pure white page,
		// pure black text, no grayscale decorations.
		scheme, bg, fg = "light", "#ffffff", "#000000"
	}
	if lineHeight < 1.2 || lineHeight > 3 || math.IsNaN(lineHeight) {
		lineHeight = 1.9
	}
	colors := ""
	if bg != "" {
		colors = fmt.Sprintf("background:%s;color:%s;", bg, fg)
	}
	writing := ""
	if vertical {
		writing = "writing-mode:vertical-rl;max-width:none;max-height:100vh;height:100vh;box-sizing:border-box;"
	}
	return fmt.Sprintf("html{color-scheme:%s}body{max-width:48rem;margin:0 auto;padding:2rem;font:%dpx/%.2f %s;overflow-wrap:anywhere;%s%s}img{max-width:100%%;max-height:100%%;height:auto}pre{white-space:pre-wrap}", scheme, size, lineHeight, FontStack(font), writing, colors)
}
