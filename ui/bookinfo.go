package ui

import (
	"context"
	"fmt"
	"strings"

	"emberquire/internal/core"
	"emberquire/locales"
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
func renderBookInfoDialog(c *ui.Context, a *App, m locales.Messages) {
	if !a.infoOpen {
		return
	}
	t := c.Theme()
	p := paletteFor(c)
	backdropCol := ui.RGBA(0, 0, 0, 0.14)
	if p.Dark {
		backdropCol = ui.RGBA(0, 0, 0, 0.42)
	}
	ui.DialogBase(c, &a.infoOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(backdropCol)
		panel.Width(540).
			Column().
			Padding(18, 18, 16, 18).
			Gap(10).
			Background(p.Elevated).
			Border(1, p.PopoverBorder).
			Radius(14).
			Shadow(0, 16, 44, -4, p.ShadowStrong)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.BookInfoTitle()).FontSize(15).FontWeight(700).TextColor(t.Text).Grow(1).SingleLine()
			if ui.Button(c, m.CommonClose()).Key("bookinfo-close").Label(m.CommonClose()).FontSize(12).Padding(4, 10).Radius(7).Clicked() {
				a.closeBookInfo()
			}
		})
		ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
		if a.infoLoading {
			ui.Text(c, m.BookInfoLoading()).FontSize(12.5).TextColor(t.TextMuted)
			return
		}
		if a.infoErr != "" {
			ui.Text(c, m.BookInfoLoadFailed(a.infoErr)).FontSize(12.5).TextColor(t.Danger).LineHeight(1.5)
			return
		}
		if a.infoData == nil {
			ui.Text(c, m.BookInfoCloudUnavailable()).FontSize(12.5).TextColor(t.TextMuted)
			return
		}
		info := a.infoData
		row := func(label, value string) {
			if strings.TrimSpace(value) == "" {
				return
			}
			ui.Row(c).Gap(12).AlignItems(ui.Start).FillWidth().Children(func() {
				ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(88).Shrink(0)
				ui.Text(c, value).FontSize(12.5).TextColor(t.Text).Grow(1).LineHeight(1.45)
			})
		}
		ui.Scroll(c).MaxHeight(520).FillWidth().Children(func() {
			ui.Column(c).Gap(10).FillWidth().Children(func() {
				ui.Column(c).Gap(4).FillWidth().Children(func() {
					ui.Text(c, info.Book.Title).FontSize(15).FontWeight(600).TextColor(t.Text)
					if info.Book.Author != "" {
						ui.Text(c, info.Book.Author).FontSize(12.5).TextColor(t.TextMuted)
					}
					meta := strings.ToUpper(info.Book.Format)
					if size := formatBookSize(info.Book.Size); size != "" {
						meta += " · " + size
					}
					if info.Chapters > 0 {
						meta += " · " + m.BookInfoChapters(info.Chapters)
					}
					ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted)
				})
				ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
				ui.Column(c).Gap(5).FillWidth().Children(func() {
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
				ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
				ui.Text(c, m.AccessibilityTitle()).FontSize(13).FontWeight(600).TextColor(t.Text)
				groups := buildAccessibilityGroups(info.Accessibility, m)
				if len(groups) == 0 {
					ui.Text(c, m.AccessibilityNone()).FontSize(12.5).TextColor(t.TextMuted)
				} else {
					for _, g := range groups {
						ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Background(t.Surface).Radius(9).Children(func() {
							ui.Text(c, g.Title).FontSize(12).FontWeight(600).TextColor(t.Text)
							for _, r := range g.Rows {
								ui.Row(c).Gap(10).AlignItems(ui.Start).FillWidth().Children(func() {
									ui.Text(c, r.Label).FontSize(11.5).TextColor(t.TextMuted).Width(96).Shrink(0)
									ui.Text(c, r.Value).FontSize(12).TextColor(t.Text).Grow(1).LineHeight(1.4)
								})
							}
						})
					}
				}
			})
		})
	})
}
