package ui

import (
	"context"
	"strings"

	"emberquire/internal/render"
	"emberquire/internal/store"
)

// normalizeWritingModePref canonicalizes the synced writing mode preference.
// "auto" follows the book's own writing-mode; "" is accepted as legacy auto.
func normalizeWritingModePref(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "vertical":
		return "vertical"
	case "horizontal":
		return "horizontal"
	case "auto", "":
		return "auto"
	}
	return ""
}

func validWritingModePref(v string) bool {
	return normalizeWritingModePref(v) != ""
}

// loadWritingModePref reads the synced writing mode, migrating the legacy
// synced reader.vertical flag when reader.writing_mode is absent or empty.
// The legacy key is left untouched.
func loadWritingModePref(ctx context.Context, storage *store.Store) (string, bool) {
	if storage == nil {
		return "", false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := storage.Setting(ctx, "reader.writing_mode")
	if err == nil {
		if strings.TrimSpace(raw) != "" {
			if v := normalizeWritingModePref(raw); v != "" {
				return v, true
			}
			return "auto", true
		}
		// Present but empty: migrate legacy vertical if set, else auto.
		if legacy, lerr := storage.Setting(ctx, "reader.vertical"); lerr == nil && legacy == "1" {
			return "vertical", true
		}
		return "auto", true
	}
	if legacy, lerr := storage.Setting(ctx, "reader.vertical"); lerr == nil && legacy == "1" {
		return "vertical", true
	}
	return "", false
}

// pageRTL reports whether the current page progresses right to left. An
// explicit chapter/book page direction wins; vertical-rl defaults to rtl.
func (a *App) pageRTL() bool {
	switch a.page.PageDirection {
	case "rtl":
		return true
	case "ltr":
		return false
	}
	return a.page.WritingMode == "vertical-rl"
}

// effectiveVertical resolves the user's writing-mode preference against the
// book's CSS writing-mode for the current page.
func (a *App) effectiveVertical() bool {
	switch normalizeWritingModePref(a.writingMode) {
	case "horizontal":
		return false
	case "vertical":
		return true
	}
	return strings.HasPrefix(a.page.WritingMode, "vertical")
}

// verticalRL reports whether vertical columns run right to left. Forced vertical
// mode on a horizontal book defaults to vertical-rl.
func (a *App) verticalRL() bool {
	return a.page.WritingMode != "vertical-lr"
}

// usesSpreads reports whether the current reflowable page advances by
// spread/page index inside a chapter rather than continuous scrolling.
func (a *App) usesSpreads(effCols int) bool {
	return effCols >= 2 || a.effectiveVertical()
}

func (a *App) canStepPrev(session *render.Session, effCols int, reflowable bool) bool {
	if session == nil {
		return false
	}
	position := session.Position()
	if !reflowable {
		return position > 0
	}
	if a.usesSpreads(effCols) && a.spreadIdx > 0 {
		return true
	}
	_, ok := session.NextLinear(position, -1)
	return ok
}

func (a *App) canStepNext(session *render.Session, effCols int, reflowable bool) bool {
	if session == nil {
		return false
	}
	position := session.Position()
	if !reflowable {
		if effCols >= 2 {
			return position+effCols < session.Count
		}
		return position+1 < session.Count
	}
	if a.usesSpreads(effCols) && a.spreadIdx+1 < a.spreadTotal {
		return true
	}
	_, ok := session.NextLinear(position, 1)
	return ok
}

// linearTarget snaps a requested linear page/slider target to the nearest
// linear spine item, skipping linear="no" chapters.
func linearTarget(session *render.Session, target, from int) int {
	if session == nil || session.Linear(target) {
		return target
	}
	if target > from {
		if next, ok := session.NextLinear(target-1, 1); ok {
			return next
		}
	} else if target < from {
		if prev, ok := session.NextLinear(target+1, -1); ok {
			return prev
		}
	}
	if next, ok := session.NextLinear(target, 1); ok {
		return next
	}
	if prev, ok := session.NextLinear(target, -1); ok {
		return prev
	}
	return from
}

func (a *App) setWritingMode(mode string) {
	mode = normalizeWritingModePref(mode)
	if mode == "" || normalizeWritingModePref(a.writingMode) == mode {
		return
	}
	a.writingMode = mode
	if a.storage != nil {
		ctx := a.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		_ = a.storage.SetSyncedSetting(ctx, "reader.writing_mode", mode)
		a.kickSync()
	}
	a.styleN++
	if a.reader != nil {
		a.reader.SetCSS(render.ReaderCSS(a.scale, a.theme, a.font, a.leading, mode == "vertical"))
	}
	a.pageCache.valid = false
	a.reloadFlowablePage()
}
