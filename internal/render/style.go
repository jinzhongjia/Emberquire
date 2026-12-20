package render

import (
	"fmt"
	"math"
)

// safetyCSS always wins over the session style: it disables motion in
// served book content regardless of the chosen theme.
const safetyCSS = `*{animation:none!important;transition:none!important;scroll-behavior:auto!important}`

// ReaderCSS builds the stylesheet served with each chapter. theme is
// "light", "dark", "sepia" or anything else for the system default.
func ReaderCSS(scale float64, theme string) string {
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
	}
	colors := ""
	if bg != "" {
		colors = fmt.Sprintf("background:%s;color:%s;", bg, fg)
	}
	return fmt.Sprintf("html{color-scheme:%s}body{max-width:48rem;margin:0 auto;padding:2rem;font:%dpx/1.9 Georgia,'Songti SC',serif;overflow-wrap:anywhere;%s}img{max-width:100%%;height:auto}pre{white-space:pre-wrap}", scheme, size, colors)
}
