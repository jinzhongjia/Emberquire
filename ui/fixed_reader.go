package ui

import (
	"context"
	"math"
	"strings"

	"emberquire/internal/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fixedPageModel holds one fixed-layout page of the current spread plus the
// MyGo image sources bound to it.
type fixedPageModel struct {
	index       int
	page        *render.NativePage
	image       ui.ImageSource
	blockImages map[int]ui.ImageSource
	background  ui.ImageSource
}

type fixedPageMeta struct {
	Fixed      bool
	PageSpread string
	Spread     string
}

// fixedSpreadPlan is the resolved placement of one fixed-layout spread in
// physical page slots (left/right). Center >= 0 means a single page centered
// across the whole reading area. Left/Right are -1 when empty.
type fixedSpreadPlan struct {
	Left   int
	Right  int
	Center int
	Count  int
}

func newFixedSpreadPlan() fixedSpreadPlan {
	return fixedSpreadPlan{Left: -1, Right: -1, Center: -1}
}

func (p fixedSpreadPlan) contains(index int) bool {
	if p.Count == 0 {
		return false
	}
	return p.Left == index || p.Right == index || p.Center == index
}

func normalizeFixedFit(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), "width") {
		return "width"
	}
	return "page"
}

func (a *App) fixedFitMode() string {
	return normalizeFixedFit(a.fixedFit)
}

// setFixedFit switches fixed-layout zoom and stores it as a synced setting
// like the other page-layout preferences (reader.columns, reader.writing_mode).
func (a *App) setFixedFit(mode string) {
	mode = normalizeFixedFit(mode)
	if mode == a.fixedFitMode() {
		return
	}
	a.fixedFit = mode
	if a.storage != nil {
		ctx := a.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		_ = a.storage.SetSyncedSetting(ctx, "reader.fixed_fit", mode)
		a.kickSync()
	}
}

func normalizePageSpread(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "left", "right", "center":
		return strings.ToLower(strings.TrimSpace(v))
	}
	return ""
}

// fixedUsesSpread decides whether a page's effective rendition:spread allows
// a two-page spread in the current window orientation. "auto" follows the
// landscape rule.
func fixedUsesSpread(spread string, landscape bool) bool {
	switch strings.ToLower(strings.TrimSpace(spread)) {
	case "none":
		return false
	case "landscape":
		return landscape
	case "portrait":
		return !landscape
	case "both":
		return true
	case "auto", "":
		return landscape
	}
	return landscape
}

// fixedPairPlan computes the spread starting at spine index start. Pages are
// paired by page-spread-left/right markers; center pages and pages with no
// compatible partner are single. In LTR a first page marked page-spread-right
// (second physical slot) stays alone on the right with the left slot empty;
// the RTL mirror leaves the right slot empty for page-spread-left. RTL pairs
// place the first reading page on the physical right and the second on the left.
func fixedPairPlan(start int, lookup func(int) (fixedPageMeta, bool), rtl, landscape bool) fixedSpreadPlan {
	first, ok := lookup(start)
	if !ok || !first.Fixed {
		return newFixedSpreadPlan()
	}
	firstPhys, secondPhys := "left", "right"
	if rtl {
		firstPhys, secondPhys = "right", "left"
	}
	marker := normalizePageSpread(first.PageSpread)
	placeSingleSlot := func(slot string) fixedSpreadPlan {
		p := newFixedSpreadPlan()
		p.Count = 1
		if slot == "left" {
			p.Left = start
		} else {
			p.Right = start
		}
		return p
	}
	centerSingle := func() fixedSpreadPlan {
		p := newFixedSpreadPlan()
		p.Center = start
		p.Count = 1
		return p
	}
	if !fixedUsesSpread(first.Spread, landscape) || marker == "center" {
		return centerSingle()
	}
	if marker == secondPhys {
		// Explicit second-slot page at the start of a spread: the first
		// physical slot stays empty.
		return placeSingleSlot(marker)
	}
	canPair := false
	if next, ok := lookup(start + 1); ok && next.Fixed && fixedUsesSpread(next.Spread, landscape) {
		nm := normalizePageSpread(next.PageSpread)
		if nm != "center" && nm != firstPhys {
			canPair = true
		}
	}
	if canPair {
		p := newFixedSpreadPlan()
		p.Count = 2
		setSlot := func(slot string, index int) {
			if slot == "left" {
				p.Left = index
			} else {
				p.Right = index
			}
		}
		setSlot(firstPhys, start)
		setSlot(secondPhys, start+1)
		return p
	}
	if marker == "left" || marker == "right" {
		return placeSingleSlot(marker)
	}
	return centerSingle()
}

func (a *App) fixedMetaAt(index int) (fixedPageMeta, bool) {
	if a.reader != nil {
		if meta, ok := a.reader.FixedPageMeta(index); ok {
			return fixedPageMeta{Fixed: meta.Fixed, PageSpread: meta.PageSpread, Spread: meta.Spread}, true
		}
	}
	for i := range a.fixedPages {
		m := &a.fixedPages[i]
		if m.index == index && m.page != nil && m.page.Fixed != nil {
			return fixedPageMeta{Fixed: true, PageSpread: m.page.Fixed.PageSpread, Spread: m.page.Fixed.Spread}, true
		}
	}
	return fixedPageMeta{}, false
}

func (a *App) computeFixedPlan(viewW, viewH float32) fixedSpreadPlan {
	if a.reader == nil || a.page.Fixed == nil || len(a.fixedPages) == 0 {
		return newFixedSpreadPlan()
	}
	landscape := viewW >= viewH
	rtl := a.pageRTL()
	return fixedPairPlan(a.reader.Position(), a.fixedMetaAt, rtl, landscape)
}

func (a *App) fixedModelAt(index int) *fixedPageModel {
	for i := range a.fixedPages {
		if a.fixedPages[i].index == index {
			return &a.fixedPages[i]
		}
	}
	return nil
}

// fixedPageScale fits a single fixed-layout page into availW x availH.
func fixedPageScale(fit string, pageW, pageH, availW, availH float32) float32 {
	if pageW <= 0 || pageH <= 0 || availW <= 0 || availH <= 0 {
		return 0
	}
	if normalizeFixedFit(fit) == "width" {
		return availW / pageW
	}
	return min(availW/pageW, availH/pageH)
}

// fixedSlotScale fits a page into one slot of a spread layout.
func fixedSlotScale(fit string, pageW, pageH, slotW, availH float32) float32 {
	if pageW <= 0 || pageH <= 0 || slotW <= 0 || availH <= 0 {
		return 0
	}
	if normalizeFixedFit(fit) == "width" {
		return slotW / pageW
	}
	return min(slotW/pageW, availH/pageH)
}

// fixedSpreadScale computes a common scale for pages sharing a spread.
func fixedSpreadScale(fit string, widths, heights []float32, availW, availH, gap float32) float32 {
	if len(widths) == 0 || len(widths) != len(heights) {
		return 0
	}
	if len(widths) == 1 {
		return fixedPageScale(fit, widths[0], heights[0], availW, availH)
	}
	if normalizeFixedFit(fit) == "width" {
		total := float32(0)
		for _, w := range widths {
			if w <= 0 {
				return 0
			}
			total += w
		}
		usable := availW - gap*float32(len(widths)-1)
		if usable <= 0 {
			return 0
		}
		return usable / total
	}
	usable := availW - gap*float32(len(widths)-1)
	slotW := usable / float32(len(widths))
	if slotW <= 0 || availH <= 0 {
		return 0
	}
	scale := float32(math.MaxFloat32)
	for i := range widths {
		if widths[i] <= 0 || heights[i] <= 0 {
			return 0
		}
		s := min(slotW/widths[i], availH/heights[i])
		if s < scale {
			scale = s
		}
	}
	if scale == math.MaxFloat32 {
		return 0
	}
	return scale
}

func fixedImageSourceFromBlock(b *render.NativeBlock) ui.ImageSource {
	if b == nil {
		return nil
	}
	switch {
	case b.Image != nil:
		src := ui.NewBitmap(b.Image)
		b.Image = nil
		return src
	case len(b.SVG) > 0:
		parsed, err := ui.ParseSVG(b.SVG)
		b.SVG = nil
		if err == nil {
			return parsed
		}
	}
	return nil
}

// renderFixedView draws the current fixed-layout spread (single or double).
func (a *App) renderFixedView(viewW, viewH float32, effCols int, bg, fg, muted style.Color, isDarkPaper bool, family string, leading float32) {
	plan := a.fixedPlan
	if plan.Count == 0 {
		return
	}
	matteBg := bg.Mix(fg, 0.04)
	shadowCol := style.RGBA(0, 0, 0, 0.16)
	borderCol := style.RGBA(0, 0, 0, 0.06)
	if isDarkPaper {
		matteBg = style.Hex("#0e0e10")
		shadowCol = style.RGBA(0, 0, 0, 0.55)
		borderCol = style.RGBA(255, 255, 255, 0.08)
	}
	paperFg := style.Hex("#1d1d1f")
	paperMuted := style.Hex("#5f6470")
	accent := style.Palette.Accent
	if isDarkPaper {
		paperFg = style.Hex("#1d1d1f")
	}
	fit := a.fixedFitMode()
	availW := max(float32(120), viewW-48)
	availH := max(float32(120), viewH-48)
	const gap = float32(16)

	renderSlotBox := func(model *fixedPageModel, pageW, pageH, scale float32) {
		fullPageBox := func() {
			a.renderFixedPageSheet(model, pageW, pageH, scale, family, leading, paperFg, paperMuted, accent, shadowCol, borderCol)
		}
		fullPageBox()
	}

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if plan.Center >= 0 {
		model := a.fixedModelAt(plan.Center)
		if model == nil || model.page == nil || model.page.Fixed == nil {
			return
		}
		fw, fh := model.page.Fixed.Width, model.page.Fixed.Height
		scale := fixedPageScale(fit, fw, fh, availW, availH)
		if scale <= 0 {
			return
		}
		pageW, pageH := fw*scale, fh*scale
		if fit == "width" && pageH > availH+0.5 {
			// TODO(mygo 1.0): .Background(matteBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(matteBg)).Children(func() {
				ui.Column().Style(style.Padding(24), style.Gap(16), style.Align(style.Center)).Children(func() {
					renderSlotBox(model, pageW, pageH, scale)
				})
			})
			return
		}
		// TODO(mygo 1.0): .Background(matteBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Align(style.Center), style.Justify(style.Center), style.Background(matteBg)).Children(func() {
			renderSlotBox(model, pageW, pageH, scale)
		})
		return
	}

	left := a.fixedModelAt(plan.Left)
	right := a.fixedModelAt(plan.Right)
	if left == nil && right == nil {
		return
	}
	var scale float32
	slotW := (availW - gap) / 2
	if plan.Count >= 2 && left != nil && right != nil {
		lw, lh := left.page.Fixed.Width, left.page.Fixed.Height
		rw, rh := right.page.Fixed.Width, right.page.Fixed.Height
		scale = fixedSpreadScale(fit, []float32{lw, rw}, []float32{lh, rh}, availW, availH, gap)
	} else {
		m := left
		if m == nil {
			m = right
		}
		scale = fixedSlotScale(fit, m.page.Fixed.Width, m.page.Fixed.Height, slotW, availH)
	}
	if scale <= 0 {
		return
	}
	var leftW, rightW, leftH, rightH float32
	if left != nil {
		leftW = left.page.Fixed.Width * scale
		leftH = left.page.Fixed.Height * scale
	}
	if right != nil {
		rightW = right.page.Fixed.Width * scale
		rightH = right.page.Fixed.Height * scale
	}
	if left == nil {
		leftW = rightW
		leftH = rightH
	}
	if right == nil {
		rightW = leftW
		rightH = leftH
	}
	maxH := max(leftH, rightH)
	needScroll := fit == "width" && maxH > availH+0.5
	renderRow := func() {
		ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if left != nil {
				renderSlotBox(left, leftW, leftH, scale)
			} else {
				// TODO(mygo 1.0): .Size(leftW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(leftW), style.Height(maxH))
			}
			if right != nil {
				renderSlotBox(right, rightW, rightH, scale)
			} else {
				// TODO(mygo 1.0): .Size(rightW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(rightW), style.Height(maxH))
			}
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if needScroll {
		// TODO(mygo 1.0): .Background(matteBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(matteBg)).Children(func() {
			ui.Column().Style(style.Padding(24), style.Gap(16), style.Align(style.Center)).Children(func() {
				renderRow()
			})
		})
		return
	}
	// TODO(mygo 1.0): .Background(matteBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Align(style.Center), style.Justify(style.Center), style.Background(matteBg)).Children(func() {
		renderRow()
	})
}

func (a *App) renderFixedPageSheet(model *fixedPageModel, pageW, pageH, scale float32, family string, leading float32, fg, muted, accent style.Color, shadowCol, borderCol style.Color) {
	if model == nil || model.page == nil {
		return
	}
	if model.image != nil {
		renderBitmapSheet(model.image, pageW, pageH, shadowCol, borderCol)
		return
	}
	page := model.page
	ui.Box().Style(style.Width(pageW), style.Height(pageH), style.Radius(4), style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 28, Spread: -2, Color: shadowCol})).Children(func() {
		ui.Box().Style(style.Width(pageW), style.Height(pageH), style.Radius(4), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(borderCol), style.Background(style.Hex("#ffffff"))).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if model.background != nil {
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(pageW), style.Height(pageH), style.ZIndex(-100000)).Children(func() {
					ui.Image(model.background).Fit(ui.FillBox).Style(style.Width(pageW), style.Height(pageH))
				})
			}
			var flowBlocks []int
			var negative, normal []int
			for i := range page.Blocks {
				b := &page.Blocks[i]
				if b.Fixed == nil {
					flowBlocks = append(flowBlocks, i)
					continue
				}
				if b.Fixed.ZIndex < 0 {
					negative = append(negative, i)
				} else {
					normal = append(normal, i)
				}
			}
			renderFixedAbs := func(idx int) {
				b := &page.Blocks[idx]
				box := b.Fixed
				x := box.X * scale
				y := box.Y * scale
				w, h := float32(0), float32(0)
				if box.HasW {
					w = box.W * scale
				}
				if box.HasH {
					h = box.H * scale
				}
				if b.Kind == "image" {
					src := model.blockImages[idx]
					if src == nil {
						return
					}
					if !box.HasW || !box.HasH {
						natW, natH := ui.ImageSize(src)
						if natW > 0 && natH > 0 {
							if !box.HasW && box.HasH {
								w = h * natW / natH
							} else if box.HasW && !box.HasH {
								h = w * natH / natW
							} else {
								w, h = natW*scale, natH*scale
							}
						}
					}
					// TODO(mygo 1.0): .Left(x) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Top(y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .ZIndex(box.ZIndex) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.ZIndex(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					img := ui.Image(src).Fit(ui.FillBox).Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.ZIndex(box.ZIndex)).Role(ui.RoleImage)
					if b.Alt != "" {
						img.Label(b.Alt).Tooltip(b.Alt)
					}
					if w > 0 && h > 0 {
						// TODO(mygo 1.0): .Size is an attribute now: put s.Width(…), s.Height(…) in the element's Style, given a signal or a function of the state
						img.Size(w, h)
					}
					return
				}
				// TODO(mygo 1.0): .Left(x) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Top(y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .ZIndex(box.ZIndex) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.ZIndex(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				col := ui.Column().Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.ZIndex(box.ZIndex))
				if box.HasW {
					// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
					col.Width(w)
				} else {
					// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
					col.Width(max(float32(40), pageW-x))
				}
				col.Children(func() {
					a.renderFixedBlockContent(b, idx, model.blockImages, scale, family, leading, pageW, pageH, fg, muted, accent)
				})
			}
			for _, idx := range negative {
				renderFixedAbs(idx)
			}
			if len(flowBlocks) > 0 {
				ui.Column().Style(style.Width(pageW), style.Gap(0)).Children(func() {
					for _, idx := range flowBlocks {
						b := &page.Blocks[idx]
						a.renderFixedBlockContent(b, idx, model.blockImages, scale, family, leading, pageW, pageH, fg, muted, accent)
					}
				})
			}
			for _, idx := range normal {
				renderFixedAbs(idx)
			}
		})
	})
}

func (a *App) renderFixedBlockContent(b *render.NativeBlock, idx int, blockImages map[int]ui.ImageSource, scale float32, family string, leading float32, pageW, pageH float32, fg, muted, accent style.Color) {
	if b == nil {
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if b.Kind == "image" {
		src := blockImages[idx]
		if src == nil {
			if strings.TrimSpace(b.Alt) != "" {
				ui.Text(b.Alt).Style(style.Font(family), style.FontSize(12*scale), style.TextColor(muted))
			}
			return
		}
		drawW, drawH := fixedImageDrawSize(*b, src, pageW/scale, pageH/scale, scale)
		// TODO(mygo 1.0): .Size(drawW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		img := ui.Image(src).Fit(ui.FillBox).Style(style.Width(drawW), style.Height(drawH)).Role(ui.RoleImage)
		if b.Alt != "" {
			img.Label(b.Alt).Tooltip(b.Alt)
		}
		return
	}
	factor := b.FontScale
	if factor <= 0 {
		if b.FixedFontPx > 0 {
			factor = b.FixedFontPx / 16
		} else {
			factor = 1
		}
	}
	size := 16 * scale * factor
	lh := leading
	if lh < 1.2 || lh > 3 {
		lh = 1.45
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if b.Kind == "heading" || b.Kind == "caption" || b.Kind == "paragraph" || b.Kind == "quote" || b.Kind == "list" || b.Kind == "code" {
		if b.Kind == "code" {
			// TODO(mygo 1.0): .FontSize(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(b.Text).Style(style.Font(nativeFontFamily("mono")), style.FontSize(size), style.TextColor(fg), style.LineHeight(1.5), style.Width(style.Fill))
			return
		}
		el := a.renderBlockTextFor(*b, family, size, lh, fg, accent, b.Kind == "heading", false)
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		el.FillWidth()
		return
	}
	// Tables and dividers fall back to the regular native block renderer.
	a.renderNativeBlock(pageFragment{block: *b, origIdx: idx}, 16*scale, family, lh, pageW, pageH, fg, muted, accent, false, blockImages, false)
}

// fixedImageDrawSize resolves CSS width/height constraints for a flow image
// on a fixed-layout page in scaled DIPs.
func fixedImageDrawSize(block render.NativeBlock, src ui.ImageSource, viewportW, viewportH, scale float32) (drawW, drawH float32) {
	rawW, rawH := ui.ImageSize(src)
	if rawW <= 0 || rawH <= 0 {
		return min(240*scale, viewportW*scale), min(160*scale, viewportH*scale)
	}
	var cssW, cssH float32
	hasW, hasH := false, false
	switch {
	case block.WidthPx > 0:
		cssW, hasW = block.WidthPx, true
	case block.WidthEm > 0:
		cssW, hasW = block.WidthEm*16, true
	case block.WidthPct > 0:
		cssW, hasW = viewportW*block.WidthPct/100, true
	}
	switch {
	case block.HeightPx > 0:
		cssH, hasH = block.HeightPx, true
	case block.HeightEm > 0:
		cssH, hasH = block.HeightEm*16, true
	case block.HeightPct > 0:
		cssH, hasH = viewportH*block.HeightPct/100, true
	}
	switch {
	case hasW && hasH:
		drawW, drawH = cssW*scale, cssH*scale
	case hasW:
		drawW = cssW * scale
		drawH = drawW * rawH / rawW
	case hasH:
		drawH = cssH * scale
		drawW = drawH * rawW / rawH
	default:
		drawW, drawH = rawW*scale, rawH*scale
	}
	return drawW, drawH
}

// fixedNextIndex returns the first linear spine index after the current
// fixed spread, or -1 at the end.
func (a *App) fixedNextIndex(session *render.Session, start int, plan fixedSpreadPlan) int {
	if session == nil {
		return -1
	}
	next := start + max(1, plan.Count)
	for next < session.Count && !session.Linear(next) {
		next++
	}
	if next >= session.Count {
		return -1
	}
	return next
}

// fixedPrevIndex walks backwards to the start of the previous spread.
func (a *App) fixedPrevIndex(session *render.Session, start int, rtl, landscape bool) int {
	if session == nil {
		return -1
	}
	j := start - 1
	for j >= 0 && !session.Linear(j) {
		j--
	}
	if j < 0 {
		return -1
	}
	if j > 0 {
		prev := fixedPairPlan(j-1, a.fixedMetaAt, rtl, landscape)
		if prev.Count == 2 && prev.contains(j) {
			return j - 1
		}
	}
	return j
}

// fixedLastIndex returns the start index of the last spread or chapter.
func (a *App) fixedLastIndex(session *render.Session, rtl, landscape bool) int {
	if session == nil {
		return -1
	}
	last, ok := session.LastLinear()
	if !ok || last < 0 {
		return -1
	}
	if meta, ok := a.fixedMetaAt(last); ok && meta.Fixed && last > 0 {
		prev := fixedPairPlan(last-1, a.fixedMetaAt, rtl, landscape)
		if prev.Count == 2 && prev.contains(last) {
			return last - 1
		}
	}
	return last
}
