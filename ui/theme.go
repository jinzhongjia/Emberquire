package ui

import (
	"hash/fnv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// applePalette holds surface, border, and elevation tokens that complement
// ui.Theme for Apple-style macOS Light and Dark chrome.
type applePalette struct {
	Dark            bool
	SidebarBg       style.Color
	SettingsBg      style.Color
	Elevated        style.Color
	ElevatedSubtle  style.Color
	Hairline        style.Color
	PopoverBorder   style.Color
	ShadowSubtle    style.Color
	ShadowStrong    style.Color
	BookShadow      style.Color
	BookShadowHover style.Color
	TextTertiary    style.Color
}

type accentSwatch struct {
	id         string
	lightColor style.Color
	darkColor  style.Color
}

var accentSwatches = []accentSwatch{
	{id: "blue", lightColor: style.Hex("#007aff"), darkColor: style.Hex("#0a84ff")},
	{id: "ember", lightColor: style.Hex("#c8622a"), darkColor: style.Hex("#e0824d")},
	{id: "purple", lightColor: style.Hex("#af52de"), darkColor: style.Hex("#bf5af2")},
	{id: "pink", lightColor: style.Hex("#ff2d55"), darkColor: style.Hex("#ff375f")},
	{id: "green", lightColor: style.Hex("#248a3d"), darkColor: style.Hex("#30d158")},
	{id: "graphite", lightColor: style.Hex("#6e6e73"), darkColor: style.Hex("#8e8e93")},
}

func resolveAccentColor(id string, dark bool) (style.Color, bool) {
	for _, s := range accentSwatches {
		if s.id == id {
			if dark {
				return s.darkColor, true
			}
			return s.lightColor, true
		}
	}
	return style.Color{}, false
}

// emberTheme returns Emberquire's crisp Apple macOS Light/Dark theme,
// honoring optional app-level appearance mode ("", "light", "dark") and
// accent color overrides ("" = system default).
func emberTheme(mode, accent string) *ui.Theme {
	c := ui.Current()
	dark := c.Theme().Dark
	switch mode {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	return emberThemeFor(dark, accent, c.Preferences())
}

// emberThemeFor builds the light or dark Emberquire theme with the accent
// override and the desktop preferences applied.
func emberThemeFor(dark bool, accent string, prefs ui.Preferences) *ui.Theme {
	var t *ui.Theme
	if dark {
		t = &ui.Theme{
			Dark:            true,
			Background:      style.Hex("#161618"),
			Surface:         style.Hex("#26262a"),
			SurfaceHover:    style.Hex("#303035"),
			SurfacePressed:  style.Hex("#3a3a40"),
			Border:          style.RGBA(255, 255, 255, 0.10),
			Text:            style.Hex("#f5f5f7"),
			TextMuted:       style.Hex("#98989d"),
			Accent:          style.Hex("#0a84ff"),
			AccentHover:     style.Hex("#3399ff"),
			AccentPressed:   style.Hex("#0070e0"),
			AccentText:      style.Hex("#ffffff"),
			Danger:          style.Hex("#ff453a"),
			Warning:         style.Hex("#ff9f0a"),
			Success:         style.Hex("#30d158"),
			Selection:       style.RGBA(10, 132, 255, 0.28),
			Focus:           style.RGBA(10, 132, 255, 0.55),
			Scrollbar:       style.RGBA(255, 255, 255, 0.24),
			ScrollbarWidth:  5,
			FocusRingWidth:  2,
			FocusRingOffset: 1,
			Radius:          8,
			Spacing:         4,
			FontSize:        13,
		}
	} else {
		t = &ui.Theme{
			Background:      style.Hex("#ffffff"),
			Surface:         style.Hex("#f2f2f7"),
			SurfaceHover:    style.Hex("#e8e8ed"),
			SurfacePressed:  style.Hex("#dcdce2"),
			Border:          style.RGBA(0, 0, 0, 0.09),
			Text:            style.Hex("#1d1d1f"),
			TextMuted:       style.Hex("#6e6e73"),
			Accent:          style.Hex("#007aff"),
			AccentHover:     style.Hex("#0066d6"),
			AccentPressed:   style.Hex("#0055b3"),
			AccentText:      style.Hex("#ffffff"),
			Danger:          style.Hex("#ff3b30"),
			Warning:         style.Hex("#ff9500"),
			Success:         style.Hex("#34c759"),
			Selection:       style.RGBA(0, 122, 255, 0.18),
			Focus:           style.RGBA(0, 122, 255, 0.50),
			Scrollbar:       style.RGBA(0, 0, 0, 0.22),
			ScrollbarWidth:  5,
			FocusRingWidth:  2,
			FocusRingOffset: 1,
			Radius:          8,
			Spacing:         4,
			FontSize:        13,
		}
	}
	if accent != "" {
		if col, ok := resolveAccentColor(accent, dark); ok {
			t = t.WithAccent(col)
			prefs.Accent = style.Color{}
		}
	}
	return t.WithPreferences(prefs)
}

// paletteFor returns the supplemental Apple palette matching the active theme.
func paletteFor() applePalette {
	c := ui.Current()
	if c.Theme().Dark {
		return applePalette{
			Dark:            true,
			SidebarBg:       style.Hex("#1d1d20"),
			SettingsBg:      style.Hex("#141416"),
			Elevated:        style.Hex("#232327"),
			ElevatedSubtle:  style.Hex("#1e1e22"),
			Hairline:        style.RGBA(255, 255, 255, 0.08),
			PopoverBorder:   style.RGBA(255, 255, 255, 0.12),
			ShadowSubtle:    style.RGBA(0, 0, 0, 0.28),
			ShadowStrong:    style.RGBA(0, 0, 0, 0.48),
			BookShadow:      style.RGBA(0, 0, 0, 0.50),
			BookShadowHover: style.RGBA(0, 0, 0, 0.65),
			TextTertiary:    style.Hex("#6e6e73"),
		}
	}
	return applePalette{
		SidebarBg:       style.Hex("#f5f5f7"),
		SettingsBg:      style.Hex("#f5f5f7"),
		Elevated:        style.Hex("#ffffff"),
		ElevatedSubtle:  style.Hex("#f7f7f9"),
		Hairline:        style.RGBA(0, 0, 0, 0.08),
		PopoverBorder:   style.RGBA(0, 0, 0, 0.10),
		ShadowSubtle:    style.RGBA(0, 0, 0, 0.06),
		ShadowStrong:    style.RGBA(0, 0, 0, 0.14),
		BookShadow:      style.RGBA(0, 0, 0, 0.18),
		BookShadowHover: style.RGBA(0, 0, 0, 0.26),
		TextTertiary:    style.Hex("#8e8e93"),
	}
}

type clothTone struct {
	from, to style.Color
}

var bookCloths = []clothTone{
	{from: style.Hex("#2c313a"), to: style.Hex("#1f232b")}, // Charcoal Slate
	{from: style.Hex("#253349"), to: style.Hex("#192334")}, // Midnight Navy
	{from: style.Hex("#233a33"), to: style.Hex("#182924")}, // Deep Pine
	{from: style.Hex("#4a252d"), to: style.Hex("#34181e")}, // Warm Burgundy
	{from: style.Hex("#3d3027"), to: style.Hex("#2a2019")}, // Espresso Umber
	{from: style.Hex("#372c42"), to: style.Hex("#261e2e")}, // Slate Plum
}

// bookCloth deterministically picks a refined editorial cloth palette for a
// book that has no embedded cover artwork.
func bookCloth(seed string) (from, to, ink, sub style.Color) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	tone := bookCloths[int(h.Sum32())%len(bookCloths)]
	return tone.from, tone.to, style.Hex("#f5f5f7"), style.RGBA(245, 245, 247, 0.65)
}
