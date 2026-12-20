package ui

import (
	"hash/fnv"

	"github.com/egoist/mygo/ui"
)

// applePalette holds surface, border, and elevation tokens that complement
// ui.Theme for Apple-style macOS Light and Dark chrome.
type applePalette struct {
	Dark            bool
	SidebarBg       ui.Color
	SettingsBg      ui.Color
	Elevated        ui.Color
	ElevatedSubtle  ui.Color
	Hairline        ui.Color
	PopoverBorder   ui.Color
	ShadowSubtle    ui.Color
	ShadowStrong    ui.Color
	BookShadow      ui.Color
	BookShadowHover ui.Color
	TextTertiary    ui.Color
}

type accentSwatch struct {
	id         string
	lightColor ui.Color
	darkColor  ui.Color
}

var accentSwatches = []accentSwatch{
	{id: "blue", lightColor: ui.Hex("#007aff"), darkColor: ui.Hex("#0a84ff")},
	{id: "ember", lightColor: ui.Hex("#c8622a"), darkColor: ui.Hex("#e0824d")},
	{id: "purple", lightColor: ui.Hex("#af52de"), darkColor: ui.Hex("#bf5af2")},
	{id: "pink", lightColor: ui.Hex("#ff2d55"), darkColor: ui.Hex("#ff375f")},
	{id: "green", lightColor: ui.Hex("#248a3d"), darkColor: ui.Hex("#30d158")},
	{id: "graphite", lightColor: ui.Hex("#6e6e73"), darkColor: ui.Hex("#8e8e93")},
}

func resolveAccentColor(id string, dark bool) (ui.Color, bool) {
	for _, s := range accentSwatches {
		if s.id == id {
			if dark {
				return s.darkColor, true
			}
			return s.lightColor, true
		}
	}
	return ui.Color{}, false
}

// emberTheme returns Emberquire's crisp Apple macOS Light/Dark theme,
// honoring optional app-level appearance mode ("", "light", "dark") and
// accent color overrides ("" = system default).
func emberTheme(c *ui.Context, mode, accent string) *ui.Theme {
	dark := c.Theme().Dark
	switch mode {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	var t *ui.Theme
	if dark {
		t = &ui.Theme{
			Dark:            true,
			Background:      ui.Hex("#161618"),
			Surface:         ui.Hex("#26262a"),
			SurfaceHover:    ui.Hex("#303035"),
			SurfacePressed:  ui.Hex("#3a3a40"),
			Border:          ui.RGBA(255, 255, 255, 0.10),
			Text:            ui.Hex("#f5f5f7"),
			TextMuted:       ui.Hex("#98989d"),
			Accent:          ui.Hex("#0a84ff"),
			AccentHover:     ui.Hex("#3399ff"),
			AccentPressed:   ui.Hex("#0070e0"),
			AccentText:      ui.Hex("#ffffff"),
			Danger:          ui.Hex("#ff453a"),
			Warning:         ui.Hex("#ff9f0a"),
			Success:         ui.Hex("#30d158"),
			Selection:       ui.RGBA(10, 132, 255, 0.28),
			Focus:           ui.RGBA(10, 132, 255, 0.55),
			Scrollbar:       ui.RGBA(255, 255, 255, 0.24),
			ScrollbarWidth:  5,
			FocusRingWidth:  2,
			FocusRingOffset: 1,
			Radius:          8,
			Spacing:         4,
			FontSize:        13,
		}
	} else {
		t = &ui.Theme{
			Background:      ui.Hex("#ffffff"),
			Surface:         ui.Hex("#f2f2f7"),
			SurfaceHover:    ui.Hex("#e8e8ed"),
			SurfacePressed:  ui.Hex("#dcdce2"),
			Border:          ui.RGBA(0, 0, 0, 0.09),
			Text:            ui.Hex("#1d1d1f"),
			TextMuted:       ui.Hex("#6e6e73"),
			Accent:          ui.Hex("#007aff"),
			AccentHover:     ui.Hex("#0066d6"),
			AccentPressed:   ui.Hex("#0055b3"),
			AccentText:      ui.Hex("#ffffff"),
			Danger:          ui.Hex("#ff3b30"),
			Warning:         ui.Hex("#ff9500"),
			Success:         ui.Hex("#34c759"),
			Selection:       ui.RGBA(0, 122, 255, 0.18),
			Focus:           ui.RGBA(0, 122, 255, 0.50),
			Scrollbar:       ui.RGBA(0, 0, 0, 0.22),
			ScrollbarWidth:  5,
			FocusRingWidth:  2,
			FocusRingOffset: 1,
			Radius:          8,
			Spacing:         4,
			FontSize:        13,
		}
	}
	prefs := c.Preferences()
	if accent != "" {
		if col, ok := resolveAccentColor(accent, dark); ok {
			t = t.WithAccent(col)
			prefs.Accent = ui.Color{}
		}
	}
	return t.WithPreferences(prefs)
}

// paletteFor returns the supplemental Apple palette matching the active theme.
func paletteFor(c *ui.Context) applePalette {
	if c.Theme().Dark {
		return applePalette{
			Dark:            true,
			SidebarBg:       ui.Hex("#1d1d20"),
			SettingsBg:      ui.Hex("#141416"),
			Elevated:        ui.Hex("#232327"),
			ElevatedSubtle:  ui.Hex("#1e1e22"),
			Hairline:        ui.RGBA(255, 255, 255, 0.08),
			PopoverBorder:   ui.RGBA(255, 255, 255, 0.12),
			ShadowSubtle:    ui.RGBA(0, 0, 0, 0.28),
			ShadowStrong:    ui.RGBA(0, 0, 0, 0.48),
			BookShadow:      ui.RGBA(0, 0, 0, 0.50),
			BookShadowHover: ui.RGBA(0, 0, 0, 0.65),
			TextTertiary:    ui.Hex("#6e6e73"),
		}
	}
	return applePalette{
		SidebarBg:       ui.Hex("#f5f5f7"),
		SettingsBg:      ui.Hex("#f5f5f7"),
		Elevated:        ui.Hex("#ffffff"),
		ElevatedSubtle:  ui.Hex("#f7f7f9"),
		Hairline:        ui.RGBA(0, 0, 0, 0.08),
		PopoverBorder:   ui.RGBA(0, 0, 0, 0.10),
		ShadowSubtle:    ui.RGBA(0, 0, 0, 0.06),
		ShadowStrong:    ui.RGBA(0, 0, 0, 0.14),
		BookShadow:      ui.RGBA(0, 0, 0, 0.18),
		BookShadowHover: ui.RGBA(0, 0, 0, 0.26),
		TextTertiary:    ui.Hex("#8e8e93"),
	}
}

type clothTone struct {
	from, to ui.Color
}

var bookCloths = []clothTone{
	{from: ui.Hex("#2c313a"), to: ui.Hex("#1f232b")}, // Charcoal Slate
	{from: ui.Hex("#253349"), to: ui.Hex("#192334")}, // Midnight Navy
	{from: ui.Hex("#233a33"), to: ui.Hex("#182924")}, // Deep Pine
	{from: ui.Hex("#4a252d"), to: ui.Hex("#34181e")}, // Warm Burgundy
	{from: ui.Hex("#3d3027"), to: ui.Hex("#2a2019")}, // Espresso Umber
	{from: ui.Hex("#372c42"), to: ui.Hex("#261e2e")}, // Slate Plum
}

// bookCloth deterministically picks a refined editorial cloth palette for a
// book that has no embedded cover artwork.
func bookCloth(seed string) (from, to, ink, sub ui.Color) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	tone := bookCloths[int(h.Sum32())%len(bookCloths)]
	return tone.from, tone.to, ui.Hex("#f5f5f7"), ui.RGBA(245, 245, 247, 0.65)
}
