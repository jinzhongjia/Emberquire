package ui

import (
	"context"
	"fmt"
	"strings"

	"emberquire/internal/core"
	"emberquire/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// openBookInfo opens the book details dialog and loads metadata
// asynchronously in the desktop window (synchronously in headless tests).
func (a *App) openBookInfo(id string) {
	if id == "" || a.infoLoading {
		return
	}
	a.infoBook = id
	a.infoOpen = true
	a.infoLoading = true
	a.infoErr = ""
	a.infoData = nil
	if a.library == nil {
		for _, b := range a.books {
			if b.ID == id {
				info := core.BookInfo{Book: b}
				a.infoData = &info
				break
			}
		}
		a.infoLoading = false
		return
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	lib := a.library
	if a.window == nil {
		info, err := lib.BookInfo(ctx, id)
		a.infoLoading = false
		if err != nil {
			a.infoErr = err.Error()
			return
		}
		a.infoData = &info
		return
	}
	go func() {
		info, err := lib.BookInfo(ctx, id)
		a.window.Update(func() {
			if ctx != nil && ctx.Err() != nil || a.infoBook != id {
				return
			}
			a.infoLoading = false
			if err != nil {
				a.infoErr = err.Error()
				return
			}
			a.infoData = &info
		})
	}()
}

func (a *App) closeBookInfo() {
	a.infoOpen = false
	a.infoBook = ""
	a.infoData = nil
	a.infoErr = ""
	a.infoLoading = false
}

type a11yRow struct {
	Label string
	Value string
}

type a11yGroup struct {
	Title string
	Rows  []a11yRow
}

func joinLocalized(values []string, sep string) string {
	return strings.Join(values, sep)
}

func a11yAccessModeLabel(value string, m locales.Messages) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "textual":
		return m.A11yModeTextual()
	case "visual":
		return m.A11yModeVisual()
	case "auditory":
		return m.A11yModeAuditory()
	case "tactile":
		return m.A11yModeTactile()
	}
	return value
}

func a11yFeatureLabel(value string, m locales.Messages) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "alternativetext":
		return m.A11yFeatureAlternativeText()
	case "audiodescription":
		return m.A11yFeatureAudioDescription()
	case "captions":
		return m.A11yFeatureCaptions()
	case "transcript":
		return m.A11yFeatureTranscript()
	case "displaytransformability":
		return m.A11yFeatureDisplayTransformability()
	case "highcontrastdisplay":
		return m.A11yFeatureHighContrastDisplay()
	case "largeprint":
		return m.A11yFeatureLargePrint()
	case "longdescription":
		return m.A11yFeatureLongDescription()
	case "pagenavigation":
		return m.A11yFeaturePageNavigation()
	case "printpagenumbers":
		return m.A11yFeaturePrintPageNumbers()
	case "readingorder":
		return m.A11yFeatureReadingOrder()
	case "structuralnavigation":
		return m.A11yFeatureStructuralNavigation()
	case "tableofcontents":
		return m.A11yFeatureTableOfContents()
	case "tactilegraphics":
		return m.A11yFeatureTactileGraphics()
	case "braille":
		return m.A11yFeatureBraille()
	case "bookmarks":
		return m.A11yFeatureBookmarks()
	case "index":
		return m.A11yFeatureIndex()
	case "mathml":
		return m.A11yFeatureMathML()
	case "aria":
		return m.A11yFeatureARIA()
	case "none":
		return m.A11yFeatureNone()
	case "unknown":
		return m.A11yFeatureUnknown()
	}
	return value
}

func a11yHazardLabel(value string, m locales.Messages) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "none":
		return m.A11yHazardNone()
	case "unknown":
		return m.A11yHazardUnknown()
	case "flashing":
		return m.A11yHazardFlashing()
	case "motionsimulation":
		return m.A11yHazardMotionSimulation()
	case "sound":
		return m.A11yHazardSound()
	case "noflashinghazard":
		return m.A11yHazardNoFlashing()
	case "nomotionsimulationhazard":
		return m.A11yHazardNoMotion()
	case "nosoundhazard":
		return m.A11yHazardNoSound()
	}
	return value
}

func a11yConformanceLabel(value string, m locales.Messages) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "epub-a11y-1.1", "epub-accessibility-1.1":
		return m.A11yConformanceEPUBA11y11()
	}
	return value
}

func a11yModeSufficientLabel(value string, m locales.Messages) string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, a11yAccessModeLabel(p, m))
		}
	}
	if len(out) == 0 {
		return value
	}
	return strings.Join(out, "+")
}

// buildAccessibilityGroups groups W3C accessibility metadata into
// human-readable sections similar to the Accessibility Metadata Display
// Guide: ways of reading, visual, read-aloud/auditory, navigation,
// hazards, conformance and summary.
func buildAccessibilityGroups(acc core.AccessibilityInfo, m locales.Messages) []a11yGroup {
	var groups []a11yGroup
	sep := m.AccessibilityListSeparator()
	addRow := func(group *a11yGroup, label, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		group.Rows = append(group.Rows, a11yRow{Label: label, Value: value})
	}

	// Ways of reading.
	readGroup := a11yGroup{Title: m.AccessibilityGroupReading()}
	if len(acc.AccessModes) > 0 {
		vals := make([]string, 0, len(acc.AccessModes))
		for _, v := range acc.AccessModes {
			vals = append(vals, a11yAccessModeLabel(v, m))
		}
		addRow(&readGroup, m.AccessibilityAccessModes(), joinLocalized(vals, sep))
	}
	if len(acc.AccessModeSufficient) > 0 {
		vals := make([]string, 0, len(acc.AccessModeSufficient))
		for _, v := range acc.AccessModeSufficient {
			vals = append(vals, a11yModeSufficientLabel(v, m))
		}
		addRow(&readGroup, m.AccessibilitySufficient(), joinLocalized(vals, sep))
	}
	if len(readGroup.Rows) > 0 {
		groups = append(groups, readGroup)
	}

	visualCodes := map[string]bool{
		"alternativetext": true, "longdescription": true, "displaytransformability": true,
		"highcontrastdisplay": true, "largeprint": true, "tactilegraphics": true,
	}
	auditoryCodes := map[string]bool{
		"audiodescription": true, "captions": true, "transcript": true,
	}
	navCodes := map[string]bool{
		"pagenavigation": true, "printpagenumbers": true, "readingorder": true,
		"structuralnavigation": true, "tableofcontents": true, "bookmarks": true, "index": true,
	}
	var visual, auditory, navigation, other []string
	for _, f := range acc.AccessibilityFeatures {
		key := strings.ToLower(strings.TrimSpace(f))
		switch {
		case visualCodes[key]:
			visual = append(visual, a11yFeatureLabel(f, m))
		case auditoryCodes[key]:
			auditory = append(auditory, a11yFeatureLabel(f, m))
		case navCodes[key]:
			navigation = append(navigation, a11yFeatureLabel(f, m))
		default:
			other = append(other, a11yFeatureLabel(f, m))
		}
	}
	if len(visual) > 0 {
		g := a11yGroup{Title: m.AccessibilityGroupVisual()}
		addRow(&g, m.AccessibilityFeatures(), joinLocalized(visual, sep))
		groups = append(groups, g)
	}
	if len(auditory) > 0 {
		g := a11yGroup{Title: m.AccessibilityGroupAuditory()}
		addRow(&g, m.AccessibilityFeatures(), joinLocalized(auditory, sep))
		groups = append(groups, g)
	}
	if len(navigation) > 0 {
		g := a11yGroup{Title: m.AccessibilityGroupNavigation()}
		addRow(&g, m.AccessibilityFeatures(), joinLocalized(navigation, sep))
		groups = append(groups, g)
	}
	if len(other) > 0 {
		g := a11yGroup{Title: m.AccessibilityGroupOther()}
		addRow(&g, m.AccessibilityFeatures(), joinLocalized(other, sep))
		groups = append(groups, g)
	}
	if len(acc.AccessibilityHazards) > 0 {
		g := a11yGroup{Title: m.AccessibilityGroupHazards()}
		vals := make([]string, 0, len(acc.AccessibilityHazards))
		for _, h := range acc.AccessibilityHazards {
			vals = append(vals, a11yHazardLabel(h, m))
		}
		addRow(&g, m.AccessibilityHazards(), joinLocalized(vals, sep))
		groups = append(groups, g)
	}
	confGroup := a11yGroup{Title: m.AccessibilityGroupConformance()}
	if len(acc.ConformsTo) > 0 {
		vals := make([]string, 0, len(acc.ConformsTo))
		for _, v := range acc.ConformsTo {
			vals = append(vals, a11yConformanceLabel(v, m))
		}
		addRow(&confGroup, m.AccessibilityConformsTo(), joinLocalized(vals, sep))
	}
	addRow(&confGroup, m.AccessibilityCertifiedBy(), joinLocalized(acc.CertifiedBy, sep))
	addRow(&confGroup, m.AccessibilityCertifierCredential(), joinLocalized(acc.CertifierCredential, sep))
	addRow(&confGroup, m.AccessibilityCertifierReport(), joinLocalized(acc.CertifierReport, sep))
	addRow(&confGroup, m.AccessibilityAPI(), joinLocalized(acc.AccessibilityAPI, sep))
	addRow(&confGroup, m.AccessibilityControl(), joinLocalized(acc.AccessibilityControl, sep))
	if len(confGroup.Rows) > 0 {
		groups = append(groups, confGroup)
	}
	if strings.TrimSpace(acc.AccessibilitySummary) != "" {
		g := a11yGroup{Title: m.AccessibilityGroupSummary()}
		addRow(&g, m.AccessibilitySummary(), strings.TrimSpace(acc.AccessibilitySummary))
		groups = append(groups, g)
	}
	return groups
}

func formatBookSize(size int64) string {
	if size <= 0 {
		return ""
	}
	const (
		kib = 1024
		mib = 1024 * kib
	)
	switch {
	case size >= mib:
		return fmt.Sprintf("%.1f MiB", float64(size)/mib)
	case size >= kib:
		return fmt.Sprintf("%.1f KiB", float64(size)/kib)
	default:
		return fmt.Sprintf("%d B", size)
	}
}

// renderBookInfoDialog draws the book details / accessibility dialog over
// both the library and the reader.
func renderBookInfoDialog(a *App, m locales.Messages) {
	if !a.infoOpen {
		return
	}

	p := paletteFor()
	backdropCol := s.RGBA(0, 0, 0, 0.14)
	if p.Dark {
		backdropCol = s.RGBA(0, 0, 0, 0.42)
	}
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.infoOpen in a *ui.Signal and pass it
	ui.DialogBase(&a.infoOpen, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(backdropCol)
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Column is an attribute now: put s.Direction(s.Vertical) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(540).
			Column().
			Padding(18, 18, 16, 18).
			Gap(10).
			Background(p.Elevated).
			Border(1, p.PopoverBorder).
			Radius(14).
			Shadow(0, 16, 44, -4, p.ShadowStrong)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(m.BookInfoTitle()).Style(s.FontSize(15), s.FontWeight(700), s.TextColor(s.Palette.Text), s.Grow(1), s.SingleLine(true))
			ui.Button(m.CommonClose()).Key("bookinfo-close").Label(m.CommonClose()).Style(s.FontSize(12), s.Padding(4, 10), s.Radius(7)).OnClick(func() {
				defer touch()
				a.closeBookInfo()
			})
		})
		// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(p.Hairline))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.infoLoading {
			ui.Text(m.BookInfoLoading()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.infoErr != "" {
			ui.Text(m.BookInfoLoadFailed(a.infoErr)).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.5))
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.infoData == nil {
			ui.Text(m.BookInfoCloudUnavailable()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		info := a.infoData
		row := func(label, value string) {
			if strings.TrimSpace(value) == "" {
				return
			}
			ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(88), s.NoShrink(true))
				ui.Text(value).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.Grow(1), s.LineHeight(1.45))
			})
		}
		ui.ScrollView().Style(s.MaxHeight(520), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
					ui.Text(info.Book.Title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.Text))
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if info.Book.Author != "" {
						ui.Text(info.Book.Author).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					}
					meta := strings.ToUpper(info.Book.Format)
					if size := formatBookSize(info.Book.Size); size != "" {
						meta += " · " + size
					}
					if info.Chapters > 0 {
						meta += " · " + m.BookInfoChapters(info.Chapters)
					}
					ui.Text(meta).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				})
				// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(p.Hairline))
				ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
					row(m.BookInfoAuthor(), info.Book.Author)
					row(m.BookInfoLanguage(), info.Language)
					row(m.BookInfoPublisher(), info.Publisher)
					series := strings.TrimSpace(info.Series)
					if series != "" && strings.TrimSpace(info.SeriesIndex) != "" {
						series += " #" + strings.TrimSpace(info.SeriesIndex)
					}
					row(m.BookInfoSeries(), series)
					row(m.BookInfoIdentifier(), info.Identifier)
					row(m.BookInfoSubjects(), strings.Join(info.Subjects, "、"))
					row(m.BookInfoDescription(), info.Description)
				})
				// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(p.Hairline))
				ui.Text(m.AccessibilityTitle()).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text))
				groups := buildAccessibilityGroups(info.Accessibility, m)
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(groups) == 0 {
					ui.Text(m.AccessibilityNone()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				} else {
					for _, g := range groups {
						ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(10, 12), s.Background(s.Palette.Surface), s.Radius(9)).Children(func() {
							ui.Text(g.Title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Text))
							for _, r := range g.Rows {
								ui.Row().Style(s.Gap(10), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
									ui.Text(r.Label).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Width(96), s.NoShrink(true))
									ui.Text(r.Value).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.Grow(1), s.LineHeight(1.4))
								})
							}
						})
					}
				}
			})
		})
	})
}
