package ui

import "github.com/egoist/mygo/ui"

// emberTheme is Emberquire's warm editorial palette. It starts from the
// system appearance so light and dark mode both stay coherent, while the
// ember accent and paper/ink surfaces give the library a distinct identity.
func emberTheme(c *ui.Context) *ui.Theme {
	dark := c.Theme().Dark
	var t *ui.Theme
	if dark {
		t = &ui.Theme{
			Dark:            true,
			Background:      ui.Hex("#181512"),
			Surface:         ui.Hex("#231f1a"),
			SurfaceHover:    ui.Hex("#2e2821"),
			SurfacePressed:  ui.Hex("#393128"),
			Border:          ui.Hex("#3d3428"),
			Text:            ui.Hex("#f4ece1"),
			TextMuted:       ui.Hex("#b7a797"),
			Accent:          ui.Hex("#e08a5b"),
			AccentHover:     ui.Hex("#eda078"),
			AccentPressed:   ui.Hex("#c77448"),
			AccentText:      ui.Hex("#1b1410"),
			Danger:          ui.Hex("#f08072"),
			Warning:         ui.Hex("#e2ae58"),
			Success:         ui.Hex("#77c593"),
			Selection:       ui.RGBA(224, 138, 91, 0.35),
			Focus:           ui.RGBA(224, 138, 91, 0.60),
			Scrollbar:       ui.RGBA(255, 240, 220, 0.35),
			FocusRingWidth:  2,
			FocusRingOffset: 1,
			Radius:          10,
			Spacing:         4,
			FontSize:        14,
		}
	} else {
		t = &ui.Theme{
			Background:      ui.Hex("#f5f0e8"),
			Surface:         ui.Hex("#fffcf7"),
			SurfaceHover:    ui.Hex("#efe7da"),
			SurfacePressed:  ui.Hex("#e5daca"),
			Border:          ui.Hex("#ddd0be"),
			Text:            ui.Hex("#251e18"),
			TextMuted:       ui.Hex("#7d6c5c"),
			Accent:          ui.Hex("#b44a29"),
			AccentHover:     ui.Hex("#9d3e21"),
			AccentPressed:   ui.Hex("#843319"),
			AccentText:      ui.Hex("#fff8f1"),
			Danger:          ui.Hex("#b23a2f"),
			Warning:         ui.Hex("#b2751d"),
			Success:         ui.Hex("#3e7a50"),
			Selection:       ui.RGBA(180, 74, 41, 0.22),
			Focus:           ui.RGBA(180, 74, 41, 0.55),
			Scrollbar:       ui.RGBA(60, 40, 25, 0.30),
			FocusRingWidth:  2,
			FocusRingOffset: 1,
			Radius:          10,
			Spacing:         4,
			FontSize:        14,
		}
	}
	prefs := c.Preferences()
	prefs.Accent = ui.Color{} // keep the brand ember accent over the desktop accent
	return t.WithPreferences(prefs)
}

// bookMark is a small open-book mark used beside the app title.
var bookMark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 6.5C10.2 5.1 7.8 4.6 4.5 4.8v12.6c3.3-.2 5.7.3 7.5 1.7 1.8-1.4 4.2-1.9 7.5-1.7V4.8c-3.3-.2-5.7.3-7.5 1.7z"/><path d="M12 6.5v12.6"/></svg>`))
