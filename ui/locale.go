package ui

import (
	"emberquire/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// windowContext returns the current window's context, or nil outside the
// window's thread (background goroutines, where ui.Current panics).
func windowContext() (c *ui.Context) {
	defer func() {
		if recover() != nil {
			c = nil
		}
	}()
	return ui.Current()
}

// activeLocale returns the effective BCP 47 locale tag for UI rendering or
// background status messages: explicit user override, then the active window
// or tester locale, then the app locale, defaulting to Simplified Chinese.
func (a *App) activeLocale() string {
	c := windowContext()
	if a.lang != "" {
		return a.lang
	}
	if c != nil {
		if loc := c.Locale(); loc != "" {
			return loc
		}
	} else if a.window != nil {
		if loc := mygo.App.Locale(); loc != "" {
			return loc
		}
	}
	return "zh-Hans"
}

// m returns typed localized messages for the current build frame.
func (a *App) m() locales.Messages {
	return locales.In(a.activeLocale())
}

// bgm returns typed localized messages for background goroutines.
func (a *App) bgm() locales.Messages {
	return locales.In(a.activeLocale())
}

// setLanguage switches the UI language immediately ("" = System Default) and
// persists the choice locally in sync_state without syncing across devices.
func (a *App) setLanguage(tag string) {
	if tag != "" {
		allowed := false
		for _, lang := range locales.Catalog.Languages() {
			if lang == tag {
				allowed = true
				break
			}
		}
		if !allowed {
			return
		}
	}
	a.lang = tag
	if a.window != nil {
		mygo.App.SetLocale(tag)
	}
	if a.storage != nil {
		_ = a.storage.SetSetting(a.ctx, "ui.language", tag)
	}
}

// languageDisplayName formats a language tag for menus using CLDR autonyms,
// so newly added catalogs display in their own native script automatically.
func languageDisplayName(tag string, m locales.Messages) string {
	if tag == "" {
		return m.SettingsLangAuto()
	}
	if name := i18n.Autonym(tag); name != "" {
		return name
	}
	return tag
}

// setAppTheme updates the app appearance mode ("", "light", or "dark") and
// persists it locally in sync_state without syncing across devices.
func (a *App) setAppTheme(mode string) {
	switch mode {
	case "", "light", "dark":
	default:
		return
	}
	a.appTheme = mode
	if a.storage != nil {
		_ = a.storage.SetSetting(a.ctx, "ui.theme", mode)
	}
}

// setAppAccent updates the app accent color override ("" = system default)
// and persists it locally in sync_state without syncing across devices.
func (a *App) setAppAccent(accent string) {
	if accent != "" {
		if _, ok := resolveAccentColor(accent, false); !ok {
			return
		}
	}
	a.appAccent = accent
	if a.storage != nil {
		_ = a.storage.SetSetting(a.ctx, "ui.accent", accent)
	}
}
