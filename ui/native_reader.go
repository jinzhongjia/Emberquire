package ui

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"emberquire/internal/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// readerPageColors resolves the reading surface colors. "auto" follows
// the app theme; explicit reader themes keep their own crisp paper/ink pairs.
func readerPageColors(t *ui.Theme, readerTheme string) (bg, fg, muted style.Color) {
	switch readerTheme {
	case "light":
		return style.Hex("#fcfcfb"), style.Hex("#1d1d1f"), style.Hex("#76767a")
	case "dark":
		return style.Hex("#141416"), style.Hex("#dcdce0"), style.Hex("#86868e")
	case "sepia":
		return style.Hex("#f7f1e3"), style.Hex("#3d3226"), style.Hex("#8a7965")
	case "eink":
		return style.Hex("#ffffff"), style.Hex("#000000"), style.Hex("#4a4a4a")
	}
	return t.Background, t.Text, t.TextMuted
}

// readerChromeColors harmonizes reader toolbars and borders with the active
// paper theme so Sepia, Dark, Light, E-Ink, and Auto all feel seamless.
func readerChromeColors(t *ui.Theme, readerTheme string) (barBg, border, controlHover style.Color) {
	switch readerTheme {
	case "light":
		return style.Hex("#f6f6f5"), style.RGBA(0, 0, 0, 0.08), style.RGBA(0, 0, 0, 0.06)
	case "dark":
		return style.Hex("#1c1c1f"), style.RGBA(255, 255, 255, 0.09), style.RGBA(255, 255, 255, 0.08)
	case "sepia":
		return style.Hex("#efe7d6"), style.RGBA(61, 50, 38, 0.12), style.RGBA(61, 50, 38, 0.07)
	case "eink":
		return style.Hex("#ffffff"), style.Hex("#d4d4d4"), style.RGBA(0, 0, 0, 0.06)
	}
	if t.Dark {
		return style.Hex("#1c1c1f"), style.RGBA(255, 255, 255, 0.09), style.RGBA(255, 255, 255, 0.08)
	}
	return style.Hex("#f7f7f8"), style.RGBA(0, 0, 0, 0.08), style.RGBA(0, 0, 0, 0.06)
}

// nativeFontFamily maps a reader font choice to a system family that has
// Chinese coverage on the current desktop platform.
func nativeFontFamily(name string) string {
	switch runtime.GOOS {
	case "windows":
		switch name {
		case "sans":
			return "Microsoft YaHei"
		case "kai":
			return "KaiTi"
		case "mono":
			return "Consolas"
		}
		return "SimSun"
	case "linux":
		switch name {
		case "sans":
			return "Noto Sans CJK SC"
		case "kai":
			return "AR PL UKai CN"
		case "mono":
			return "DejaVu Sans Mono"
		}
		return "Noto Serif CJK SC"
	}
	switch name {
	case "sans":
		return "PingFang SC"
	case "kai":
		return "Kaiti SC"
	case "mono":
		return "Menlo"
	}
	return "Songti SC"
}

func (a *App) drawerWidth() float32 {
	switch a.panel {
	case "toc":
		if a.reader != nil && len(a.reader.TOC) > 0 {
			return 269
		}
	case "marks":
		return 273
	case "find":
		return 297
	case "notes":
		return 305
	case "ai":
		return 341
	}
	return 0
}

func (a *App) readerCanvasSize() (viewW, viewH float32) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	winW, winH := c.Size()
	topBarH := max(float32(48), c.TitleBar().Height) + 1
	const bottomBarH = float32(43)
	viewW = max(float32(360), winW-a.drawerWidth())
	viewH = max(float32(200), winH-topBarH-bottomBarH)
	if a.readAloud != nil {
		viewH = max(float32(160), viewH-41)
	}
	return
}

func clampFontSize(px float64) float64 {
	if math.IsNaN(px) || px <= 0 {
		return 18
	}
	if px < 12 {
		return 12
	}
	if px > 36 {
		return 36
	}
	return math.Round(px*2) / 2
}

func clampFontScale(s float64) float64 {
	if math.IsNaN(s) || s < 0.6 || s > 2 {
		return 1
	}
	return s
}

func formatFontSize(px float64) string {
	return strconv.FormatFloat(clampFontSize(px), 'f', -1, 64)
}

func (a *App) resolvedFontSize() float64 {
	if a.fontSize >= 12 && a.fontSize <= 36 {
		return clampFontSize(a.fontSize)
	}
	if a.scale >= 0.6 && a.scale <= 2 {
		return clampFontSize(a.scale * 18)
	}
	return 18
}

func (a *App) readerStyleParams() (bg, fg, muted style.Color, isDarkPaper bool, scale, base float32, family string, leading float32) {
	c := ui.Current()
	t := c.Theme()
	bg, fg, muted = readerPageColors(t, a.theme)
	isDarkPaper = a.theme == "dark" || (a.theme == "" && t.Dark)
	px := a.resolvedFontSize()
	scale = float32(clampFontScale(px / 18.0))
	base = float32(px)
	family = nativeFontFamily(a.font)
	leading = float32(a.leading)
	if leading < 1.2 || leading > 3 {
		leading = 1.88
	}
	return
}

func textAlignFor(align string) style.Alignment {
	return textAlignForDir(align, false)
}

// textAlignForDir maps CSS physical text-align values to MyGo's logical
// alignment, compensating for an element laid out right to left.
func textAlignForDir(align string, rtl bool) style.Alignment {
	switch align {
	case "center":
		return style.Center
	case "right":
		if rtl {
			return style.Start
		}
		return style.End
	case "left":
		if rtl {
			return style.End
		}
		return style.Start
	default:
		return style.Start
	}
}

func needsFirstLineIndent(block render.NativeBlock) bool {
	if block.Kind != "paragraph" || block.Indent < 0.8 {
		return false
	}
	if block.Align == "center" || block.Align == "right" {
		return false
	}
	if strings.HasPrefix(block.Text, "\u3000") {
		return false
	}
	return true
}

func parseNativeColor(s string) (style.Color, bool) {
	s = strings.TrimSpace(s)
	if s == "" || !strings.HasPrefix(s, "#") {
		return style.Transparent, false
	}
	h := s[1:]
	parse := func(a, b int) (uint8, bool) {
		if a < 0 || b > len(h) || a >= b {
			return 0, false
		}
		v, err := strconv.ParseUint(h[a:b], 16, 8)
		return uint8(v), err == nil
	}
	switch len(h) {
	case 3, 4:
		r, ok1 := parse(0, 1)
		g, ok2 := parse(1, 2)
		b, ok3 := parse(2, 3)
		if !ok1 || !ok2 || !ok3 {
			return style.Transparent, false
		}
		a := uint8(255)
		if len(h) == 4 {
			av, ok := parse(3, 4)
			if !ok {
				return style.Transparent, false
			}
			a = av * 17
		}
		// TODO(mygo 1.0): style.Color{…} literals are ignored by style attributes in 1.0 (unexported set flag): use s.RGB, s.RGBA or s.Hex
		return style.Color{R: r * 17, G: g * 17, B: b * 17, A: a}, true
	case 6, 8:
		r, ok1 := parse(0, 2)
		g, ok2 := parse(2, 4)
		b, ok3 := parse(4, 6)
		if !ok1 || !ok2 || !ok3 {
			return style.Transparent, false
		}
		a := uint8(255)
		if len(h) == 8 {
			av, ok := parse(6, 8)
			if !ok {
				return style.Transparent, false
			}
			a = av
		}
		// TODO(mygo 1.0): style.Color{…} literals are ignored by style attributes in 1.0 (unexported set flag): use s.RGB, s.RGBA or s.Hex
		return style.Color{R: r, G: g, B: b, A: a}, true
	}
	return style.Transparent, false
}

func colorToHex(c style.Color) string {
	if c.A < 255 {
		return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
	}
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func transformNativeText(text, mode string) string {
	switch mode {
	case "uppercase":
		return strings.ToUpper(text)
	case "lowercase":
		return strings.ToLower(text)
	case "capitalize":
		var b strings.Builder
		b.Grow(len(text))
		atWord := true
		for _, r := range text {
			if r == ' ' || r == '\t' || r == '\n' || r == '\u3000' || r == '\r' {
				atWord = true
				b.WriteRune(r)
				continue
			}
			if atWord {
				b.WriteString(strings.ToUpper(string(r)))
				atWord = false
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	case "full-width":
		var b strings.Builder
		b.Grow(len(text))
		for _, r := range text {
			switch {
			case r == ' ':
				b.WriteRune('\u3000')
			case r >= '!' && r <= '~':
				b.WriteRune(r + 0xFEE0)
			default:
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	return text
}

func applyNativeSpanStyle(sp *ui.Span, s render.NativeSpan, size float32, fg, accent style.Color) {
	if c, ok := parseNativeColor(s.Color); ok {
		sp.Color = c
	}
	if c, ok := parseNativeColor(s.BackgroundColor); ok {
		sp.Background = c
	}
	if s.SmallCaps {
		if sp.Features == "" {
			sp.Features = "smcp"
		} else {
			sp.Features += ",smcp"
		}
	}
	if s.TextTransform != "" {
		sp.Text = transformNativeText(sp.Text, s.TextTransform)
	}
	if s.Lang != "" {
		sp.Lang = s.Lang
	}
	if s.LetterSpacing != 0 {
		sp.LetterSpacing = size * s.LetterSpacing
		sp.NoLetterSpacing = true
	}
	if s.Link {
		if s.Color == "" {
			sp.Color = accent
		}
		sp.Underline = true
	}
}

func buildUISpans(block render.NativeBlock, size float32, fg, accent style.Color) []ui.Span {
	return buildUISpansFor(block, size, fg, accent, false)
}

func parseBlockBorderColor(block render.NativeBlock, fallback style.Color) (width float32, col style.Color, ok bool) {
	widths := [4]float32{block.BorderTopWidth, block.BorderRightWidth, block.BorderBottomWidth, block.BorderLeftWidth}
	for _, w := range widths {
		if w > width {
			width = w
		}
	}
	if width <= 0 {
		return 0, style.Transparent, false
	}
	for _, s := range []string{block.BorderTopColor, block.BorderRightColor, block.BorderBottomColor, block.BorderLeftColor} {
		if c, valid := parseNativeColor(s); valid {
			return width, c, true
		}
	}
	return width, fallback.Alpha(0.22), true
}

func applyBlockTextDecor(el ui.Element, block render.NativeBlock, size float32, fallback style.Color) ui.Element {
	if c, ok := parseNativeColor(block.TextColor); ok {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		el.TextColor(c)
	}
	if c, ok := parseNativeColor(block.BackgroundColor); ok {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		el.Background(c)
	}
	if block.LineHeight > 0 {
		// TODO(mygo 1.0): .LineHeight is an attribute now: put s.LineHeight(…) in the element's Style, given a signal or a function of the state
		el.LineHeight(block.LineHeight)
	}
	if block.LetterSpacing != 0 {
		// TODO(mygo 1.0): .LetterSpacing is an attribute now: put s.LetterSpacing(…) in the element's Style, given a signal or a function of the state
		el.LetterSpacing(block.LetterSpacing * size)
	}
	if block.Direction == "rtl" {
		el.Direction(ui.RightToLeft)
	}
	if block.Lang != "" {
		el.Lang(block.Lang)
	}
	if block.MarginLeft != 0 {
		// TODO(mygo 1.0): .MarginLeft is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		el.MarginLeft(block.MarginLeft)
	}
	if block.MarginRight != 0 {
		// TODO(mygo 1.0): .MarginRight is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		el.MarginRight(block.MarginRight)
	}
	if w, c, ok := parseBlockBorderColor(block, fallback); ok {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		el.Border(w, c)
	}
	return el
}

func applyBlockPadding(el ui.Element, block render.NativeBlock, top, right, bottom, left float32) ui.Element {
	top += block.PaddingTop
	right += block.PaddingRight
	bottom += block.PaddingBottom
	left += block.PaddingLeft
	if top != 0 || right != 0 || bottom != 0 || left != 0 {
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		el.Padding(top, right, bottom, left)
	}
	return el
}

func blockHasLinks(block render.NativeBlock) bool {
	for _, s := range block.Spans {
		if s.Href != nil {
			return true
		}
	}
	return false
}

// interactiveRichText builds a RichText whose clickable spans are inline
// Link children, so each link keeps its own hit area and keyboard focus while
// wrapping with the paragraph. Ruby spans become inline objects drawn with
// DrawObjects.
func (a *App) interactiveRichText(block render.NativeBlock, family string, size float32, fg, accent style.Color, cont bool) ui.Element {
	mono := nativeFontFamily("mono")
	rt := ui.RichText(func() {})
	rubyMap := map[int]rubyRender{}
	runePos := 0
	rt.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !cont && needsFirstLineIndent(block) {
			ui.RichText(func() { ui.Text("\u3000\u3000") })
			runePos += 2
		}
		for _, s := range block.Spans {
			if s.Math != nil && s.Href == nil {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if obj, spec, ok := makeMathInlineRender(s, family, size, fg, accent); ok {
					specCopy := spec
					rubyMap[runePos] = rubyRender{math: &specCopy}
					ui.Spans([]ui.Span{obj})
					runePos++
					continue
				}
			}
			if len(s.Ruby) > 0 && s.Href == nil {
				obj, spec := makeRubyRender(s, family, size, fg, accent)
				rubyMap[runePos] = spec
				ui.Spans([]ui.Span{obj})
				runePos++
				continue
			}
			if s.Href != nil {
				text := transformNativeText(s.Text, s.TextTransform)
				link := ui.Link(text, "")
				linkFamily := family
				if s.FontFamily != "" {
					linkFamily = s.FontFamily
				}
				if s.Code {
					linkFamily = mono
				}
				// TODO(mygo 1.0): .Underline is an attribute now: put s.Underline(true) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Font is an attribute now: put s.Font(…) in the element's Style, given a signal or a function of the state
				link.Font(linkFamily).FontSize(size).TextColor(accent).Underline()
				if col, ok := parseNativeColor(s.Color); ok {
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					link.TextColor(col)
				}
				if bcol, ok := parseNativeColor(s.BackgroundColor); ok {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					link.Background(bcol)
				}
				if s.Bold {
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					link.FontWeight(700)
				}
				if s.Italic {
					// TODO(mygo 1.0): .Italic is an attribute now: put s.Italic(true) in the element's Style, given a signal or a function of the state
					link.Italic()
				}
				if s.Strikethrough {
					// TODO(mygo 1.0): .Strikethrough is an attribute now: put s.Strikethrough(true) in the element's Style, given a signal or a function of the state
					link.Strikethrough()
				}
				if s.Code {
					// TODO(mygo 1.0): .PaddingX is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
					link.FontSize(size * 0.86).Background(fg.Alpha(0.06)).Radius(4).PaddingX(4)
				}
				if s.Sup || s.Sub {
					// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
					link.FontSize(size * 0.74)
				}
				if s.LetterSpacing != 0 {
					// TODO(mygo 1.0): .LetterSpacing is an attribute now: put s.LetterSpacing(…) in the element's Style, given a signal or a function of the state
					link.LetterSpacing(size * s.LetterSpacing)
				}
				if s.SmallCaps {
					// TODO(mygo 1.0): .FontFeatures() is gone: s.Columns(…) or s.Rows(…) in the element's Style make it a grid
					link.FontFeatures("smcp")
				}
				if s.Lang != "" {
					link.Lang(s.Lang)
				}
				link.OnClick(func() {
					defer touch()
					a.handleLinkClick(s)
				})
				runePos += utf8.RuneCountInString(text)
				continue
			}
			// TODO(mygo 1.0): a ui.Span has no Lang in 1.0: set Lang on the RichText, which its runs take
			span := ui.Span{Text: s.Text, Lang: s.Lang}
			if s.FontFamily != "" {
				span.Font = s.FontFamily
			}
			if s.Bold {
				span.Weight = 700
			}
			if s.Italic {
				span.Italic = true
			}
			if s.Underline {
				span.Underline = true
			}
			if s.Strikethrough {
				span.Strikethrough = true
			}
			if s.Code {
				if s.FontFamily == "" {
					span.Font = mono
				}
				span.Size = size * 0.86
				span.Background = fg.Alpha(0.06)
				span.Radius = 4
				span.PaddingX = 4
			}
			if s.Sup {
				span.Size = size * 0.74
				span.BaselineShift = size * 0.32
			} else if s.Sub {
				span.Size = size * 0.74
				span.BaselineShift = -size * 0.18
			}
			if s.TextTransform == "" && block.TextTransform != "" && s.Href == nil {
				span.Text = transformNativeText(span.Text, block.TextTransform)
			}
			applyNativeSpanStyle(&span, s, size, fg, accent)
			runePos += utf8.RuneCountInString(span.Text)
			ui.Spans([]ui.Span{span})
		}
	})
	if len(rubyMap) > 0 {
		// TODO(mygo 1.0): DrawObjects is gone: make the object an element inside the RichText, where it stands among the words, as ui.Box().Style(s.Width(w), s.Height(h)).Draw(fn)
		rt.DrawObjects(rubyDrawCallback(rubyMap))
	}
	return rt
}
func effectiveBlockFamily(block render.NativeBlock, userFamily string) string {
	if block.FontFamily != "" {
		return block.FontFamily
	}
	return userFamily
}

func (a *App) renderBlockTextFor(block render.NativeBlock, family string, size, leading float32, fg, accent style.Color, bold, cont bool) ui.Element {
	family = effectiveBlockFamily(block, family)
	useRich := len(block.Spans) > 0 || (!cont && needsFirstLineIndent(block))
	var el ui.Element
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case blockHasLinks(block):
		el = a.interactiveRichText(block, family, size, fg, accent, cont)
	case useRich:
		spans, rubyMap := buildUISpansWithFamily(block, family, size, fg, accent, cont, true)
		el = ui.Spans(spans)
		if len(rubyMap) > 0 {
			// TODO(mygo 1.0): DrawObjects is gone: make the object an element inside the RichText, where it stands among the words, as ui.Box().Style(s.Width(w), s.Height(h)).Draw(fn)
			el.DrawObjects(rubyDrawCallback(rubyMap))
		}
	default:
		el = ui.Text(transformNativeText(block.Text, block.TextTransform))
	}
	if blockHasMath(block) && block.Kind != "math" {
		if label := mathLinearLabel(block); label != "" {
			el.Label(label)
		}
	}
	rtl := block.Direction == "rtl"
	// TODO(mygo 1.0): .TextAlign is an attribute now: put s.TextAlign(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .LineHeight is an attribute now: put s.LineHeight(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Font is an attribute now: put s.Font(…) in the element's Style, given a signal or a function of the state
	el.Font(family).FontSize(size).TextColor(fg).LineHeight(leading).FillWidth().TextAlign(textAlignForDir(block.Align, rtl))
	if bold || block.Bold {
		// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
		el.FontWeight(700)
	}
	if block.Italic {
		// TODO(mygo 1.0): .Italic is an attribute now: put s.Italic(true) in the element's Style, given a signal or a function of the state
		el.Italic()
	}
	el = applyBlockTextDecor(el, block, size, fg)
	return el
}

func (a *App) renderNativeBlock(frag pageFragment, base float32, family string, leading, colW, maxImgH float32, fg, muted, accent style.Color, isDarkPaper bool, blockImages map[int]ui.ImageSource, colTop bool) {
	block := frag.block
	highlight := a.readAloud != nil && a.reader != nil &&
		a.isReadAloudHighlighted(a.reader.Position(), frag.origIdx)
	if highlight && block.BackgroundColor == "" {
		block.BackgroundColor = colorToHex(accent.Alpha(0.18))
	}
	switch block.Kind {
	case "image":
		src := blockImages[frag.origIdx]
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if src == nil {
			if block.Alt != "" {
				// TODO(mygo 1.0): .TextAlign(textAlignFor(block.Align)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextAlign(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(block.Alt).Style(style.Font(family), style.FontSize(base*0.82), style.TextColor(muted), style.Width(style.Fill), style.TextAlign(textAlignFor(block.Align))).Label(block.Alt)
			}
			return
		}
		drawW, drawH := resolveImageDrawSize(block, src, colW, maxImgH, base)
		align := textAlignFor(block.Align)
		if block.Align == "" {
			align = style.Center
		}
		padTop := max(float32(8), block.MarginTop) + block.PaddingTop
		padBot := max(float32(6), block.MarginBottom) + block.PaddingBottom
		// TODO(mygo 1.0): .Justify(align) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Justify(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(padTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.Justify(align), style.Padding(padTop, block.PaddingRight, padBot, block.PaddingLeft)).Children(func() {
			renderImg := func() {
				// TODO(mygo 1.0): .Size(drawW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				el := ui.Image(src).Fit(ui.Contain).Style(style.Width(drawW), style.Height(drawH)).Role(ui.RoleImage)
				if block.Alt != "" {
					el.Tooltip(block.Alt).Label(block.Alt)
				}
				_ = el
			}
			if isDarkPaper && block.HasAlpha {
				ui.Box().Style(style.Padding(10), style.Radius(8), style.Background(style.Hex("#ececee"))).Children(renderImg)
			} else {
				renderImg()
			}
		})
	case "math":
		a.renderMathBlock(block, family, base, fg, muted, accent)
	case "audio", "video":
		if a.reader == nil || block.Media == nil {
			return
		}
		key := fmt.Sprintf("%s:%d:%d", a.reader.Token, a.reader.Position(), frag.origIdx)
		el := a.renderMediaBlock(a.reader, block, key, base, family, fg, muted, accent)
		if c2, ok := parseNativeColor(block.BackgroundColor); ok {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			el.Background(c2)
		}
	case "heading":
		factor := headingFactor(block)
		padTop := max(float32(16), block.MarginTop)
		if colTop {
			padTop = min(padTop, 8)
		}
		padBot := max(float32(4), block.MarginBottom)
		el := a.renderBlockTextFor(block, family, base*factor, 1.34, fg, accent, true, false)
		if block.LetterSpacing == 0 {
			// TODO(mygo 1.0): .LetterSpacing is an attribute now: put s.LetterSpacing(…) in the element's Style, given a signal or a function of the state
			el.LetterSpacing(-0.25)
		}
		el = applyBlockPadding(el, block, padTop, 0, padBot, 0)
	case "caption":
		size := base * 0.84
		if block.FontScale > 0 {
			size = base * block.FontScale
		}
		el := a.renderBlockTextFor(block, family, size, 1.45, muted, accent, false, frag.cont)
		el = applyBlockPadding(el, block, 0, 0, max(float32(6), block.MarginBottom), 0)
	case "quote":
		padTop := max(float32(4), block.MarginTop)
		if frag.cont {
			padTop = 0
		}
		padBot := max(float32(4), block.MarginBottom)
		if frag.hasMore {
			padBot = 0
		}
		padTop += block.PaddingTop
		padBot += block.PaddingBottom
		// TODO(mygo 1.0): .Padding(padTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(14), style.Align(style.Stretch), style.Width(style.Fill), style.Padding(padTop, block.PaddingRight, padBot, block.PaddingLeft)).Children(func() {
			// TODO(mygo 1.0): .Background(fg.Alpha(0.22)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(3), style.Background(fg.Alpha(0.22)), style.Radius(2))
			a.renderBlockTextFor(block, family, base*0.95, leading, muted, accent, false, frag.cont).Style(style.Italic(true), style.Grow(1))
		})
	case "list":
		marker := block.ListMarker
		if !block.OrderedList && block.ListStyleType == "" && block.ListMarker == "" {
			marker = "•"
		}
		// TODO(mygo 1.0): .Padding(block.PaddingTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(10), style.Align(style.Start), style.Width(style.Fill), style.Padding(block.PaddingTop, block.PaddingRight, block.PaddingBottom, block.PaddingLeft)).Children(func() {
			if frag.cont {
				ui.Box().Style(style.Width(8), style.NoShrink(true))
			} else if marker != "" {
				ui.Text(marker).Style(style.FontSize(base), style.TextColor(muted), style.NoShrink(true))
			} else {
				ui.Box().Style(style.Width(8), style.NoShrink(true))
			}
			a.renderBlockTextFor(block, family, base, leading, fg, accent, false, frag.cont).Style(style.Grow(1))
		})
	case "code":
		codeFamily := nativeFontFamily("mono")
		if block.FontFamily != "" {
			codeFamily = block.FontFamily
		}
		// TODO(mygo 1.0): .Font(codeFamily) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(14 + block.PaddingTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(fg.Alpha(0.05)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		code := ui.Text(block.Text).
			Style(style.Font(codeFamily), style.FontSize(base*0.82), style.TextColor(fg), style.LineHeight(1.55), style.Width(style.Fill), style.Padding(14+block.PaddingTop, 16+block.PaddingRight, 14+block.PaddingBottom, 16+block.PaddingLeft), style.Background(fg.Alpha(0.05)), style.Radius(8))
		applyBlockTextDecor(code, block, base*0.82, fg)
	case "table":
		// TODO(mygo 1.0): .Border(fg.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		tableCol := ui.Column().Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(fg.Alpha(0.14)), style.Radius(8), style.Overflow(style.Clip), style.Padding(0), style.Gap(0))
		if bg, ok := parseNativeColor(block.BackgroundColor); ok {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			tableCol.Background(bg)
		}
		if w, col, ok := parseBlockBorderColor(block, fg); ok {
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			tableCol.Border(w, col)
		}
		if block.PaddingTop != 0 || block.PaddingRight != 0 || block.PaddingBottom != 0 || block.PaddingLeft != 0 {
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			tableCol.Padding(block.PaddingTop, block.PaddingRight, block.PaddingBottom, block.PaddingLeft)
		}
		tableFamily := effectiveBlockFamily(block, family)
		tableCol.Children(func() {
			if len(block.Cells) > 0 {
				renderTableCellGrid(block, tableFamily, base, fg)
				return
			}
			for rIdx, row := range block.Rows {
				isHead := rIdx < block.HeaderRows
				rowBg := style.Transparent
				if isHead {
					rowBg = fg.Alpha(0.06)
				} else if (rIdx-block.HeaderRows)%2 == 1 {
					rowBg = fg.Alpha(0.025)
				}
				if rIdx > 0 {
					// TODO(mygo 1.0): .Background(fg.Alpha(0.10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(fg.Alpha(0.10)))
				}
				ui.Row().Style(style.Width(style.Fill), style.Background(rowBg)).Children(func() {
					for cIdx, cell := range row {
						if cIdx > 0 {
							// TODO(mygo 1.0): .Background(fg.Alpha(0.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(fg.Alpha(0.08)))
						}
						// TODO(mygo 1.0): .Font(tableFamily) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						txt := ui.Text(cell).Style(style.Font(tableFamily), style.FontSize(base*0.86), style.TextColor(fg), style.LineHeight(1.45), style.Grow(1), style.Padding(8, 10))
						if isHead {
							// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
							txt.FontWeight(600)
						}
					}
				})
			}
		})
	case "divider":
		// TODO(mygo 1.0): .Background(fg.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(fg.Alpha(0.12)), style.Margin(10, 0))
	default:
		size := base
		if block.FontScale > 0 {
			size = base * block.FontScale
		}
		el := a.renderBlockTextFor(block, family, size, leading, fg, accent, false, frag.cont)
		padTop := block.MarginTop
		if frag.cont {
			padTop = 0
		}
		padBot := block.MarginBottom
		if frag.hasMore {
			padBot = 0
		}
		el = applyBlockPadding(el, block, padTop, 0, padBot, 0)
	}
}

type tableGridCell struct {
	cell    render.NativeTableCell
	phantom bool
	colSpan int
	rowSpan int
}

func renderTableCellGrid(block render.NativeBlock, family string, base float32, fg style.Color) {
	rows := len(block.Cells)
	type activeSpan struct {
		start int
		width int
		left  int
	}
	var active []activeSpan
	totalCols := 0
	for rIdx := 0; rIdx < rows; rIdx++ {
		row := block.Cells[rIdx]
		var draw []tableGridCell
		nextSpan := 0
		col := 0
		consumePhantoms := func() {
			for {
				found := -1
				for i := range active {
					if active[i].start == col {
						found = i
						break
					}
				}
				if found < 0 {
					return
				}
				a := active[found]
				draw = append(draw, tableGridCell{phantom: true, colSpan: a.width})
				col += a.width
				a.left--
				if a.left <= 0 {
					active = append(active[:found], active[found+1:]...)
				} else {
					active[found] = a
				}
			}
		}
		for nextSpan < len(row) {
			consumePhantoms()
			cell := row[nextSpan]
			nextSpan++
			cs := max(1, cell.ColSpan)
			rs := max(1, cell.RowSpan)
			draw = append(draw, tableGridCell{cell: cell, colSpan: cs, rowSpan: rs})
			if rs > 1 && rIdx+1 < rows {
				active = append(active, activeSpan{start: col, width: cs, left: rs - 1})
			}
			col += cs
		}
		consumePhantoms()
		if col > totalCols {
			totalCols = col
		}
		isHead := rIdx < block.HeaderRows
		rowBg := style.Transparent
		if isHead {
			rowBg = fg.Alpha(0.06)
		} else if (rIdx-block.HeaderRows)%2 == 1 {
			rowBg = fg.Alpha(0.025)
		}
		if rIdx > 0 {
			// TODO(mygo 1.0): .Background(fg.Alpha(0.10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(fg.Alpha(0.10)))
		}
		ui.Row().Style(style.Width(style.Fill), style.Background(rowBg), style.Align(style.Start)).Children(func() {
			first := true
			for _, d := range draw {
				if !first {
					// TODO(mygo 1.0): .Background(fg.Alpha(0.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(fg.Alpha(0.08)))
				}
				first = false
				if d.phantom {
					// TODO(mygo 1.0): .Grow(float32(d.colSpan)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Grow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Grow(float32(d.colSpan)), style.Padding(8, 10))
					continue
				}
				cell := d.cell
				// TODO(mygo 1.0): .Grow(float32(d.colSpan)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Grow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				txt := ui.Text(cell.Text).Style(style.Font(family), style.FontSize(base*0.86), style.TextColor(fg), style.LineHeight(1.45), style.Grow(float32(d.colSpan)), style.Padding(8, 10))
				if cell.Header || isHead {
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					txt.FontWeight(600)
				}
				switch strings.ToLower(cell.Align) {
				case "center":
					// TODO(mygo 1.0): .TextAlign is an attribute now: put s.TextAlign(…) in the element's Style, given a signal or a function of the state
					txt.TextAlign(style.Center)
				case "right":
					// TODO(mygo 1.0): .TextAlign is an attribute now: put s.TextAlign(…) in the element's Style, given a signal or a function of the state
					txt.TextAlign(style.End)
				}
				if d.rowSpan > 1 {
					txt.Tooltip(cell.Text)
				}
			}
		})
	}
	_ = totalCols
}

func (a *App) ensurePagination(viewW, viewH float32, effCols int) []pageColumn {
	_, fg, _, isDarkPaper, _, base, family, leading := a.readerStyleParams()
	_, _, _, _, _, colW, colH := spreadGeometry(viewW, viewH, effCols)
	key := pageCacheKey{
		pageGen:    a.pageGen,
		blockCount: len(a.page.Blocks),
		colW:       int(math.Round(float64(colW))),
		colH:       int(math.Round(float64(colH))),
		baseSize:   int(math.Round(float64(base * 10))),
		leading:    int(math.Round(float64(leading * 100))),
		font:       family,
		dark:       isDarkPaper,
	}
	var cols []pageColumn
	if a.pageCache.valid && a.pageCache.key == key {
		cols = a.pageCache.cols
	} else {
		cols = paginateBlocks(a.page.Blocks, a.blockImages, colW, colH, base, family, leading, fg, style.Palette.Accent, isDarkPaper)
		a.pageCache = pagePaginationCache{
			valid: true,
			key:   key,
			cols:  cols,
		}
	}
	spreadCount := max(1, (len(cols)+effCols-1)/effCols)
	if a.landAtEnd {
		a.spreadIdx = spreadCount - 1
		a.landAtEnd = false
	}
	if a.hasPendingSpread {
		a.spreadIdx = max(0, min(a.pendingSpread, spreadCount-1))
		a.hasPendingSpread = false
		a.hasPendingScroll = false
	} else if a.hasLandBlock {
		a.spreadIdx = 0
		if spread, ok := spreadForBlockOffset(cols, a.pendingLandBlock, a.pendingLandOffset, effCols); ok {
			a.spreadIdx = spread
		}
		a.hasLandBlock = false
		a.pendingLandOffset = 0
		a.hasPendingScroll = false
	}
	if a.spreadIdx >= spreadCount {
		a.spreadIdx = spreadCount - 1
	}
	if a.spreadIdx < 0 {
		a.spreadIdx = 0
	}
	a.spreadTotal = spreadCount
	return cols
}

func spreadForBlock(cols []pageColumn, blockIdx, effCols int) (int, bool) {
	return spreadForBlockOffset(cols, blockIdx, 0, effCols)
}

// spreadForBlockOffset finds the spread containing the fragment of blockIdx
// that covers runeOffset (falling back to the first/last fragment carrying
// that block when the offset lies outside the recorded ranges).
func spreadForBlockOffset(cols []pageColumn, blockIdx, runeOffset, effCols int) (int, bool) {
	if effCols < 1 {
		effCols = 1
	}
	found := false
	lastSpread := 0
	for colIdx, col := range cols {
		for _, frag := range col.items {
			if frag.origIdx != blockIdx {
				continue
			}
			spread := colIdx / effCols
			if !found {
				found = true
				lastSpread = spread
			}
			if frag.runeEnd > frag.runeStart {
				if runeOffset >= frag.runeStart && runeOffset < frag.runeEnd {
					return spread, true
				}
				if runeOffset == frag.runeStart && frag.runeEnd == frag.runeStart {
					return spread, true
				}
			} else if runeOffset <= 0 {
				return spread, true
			}
			lastSpread = spread
		}
	}
	return lastSpread, found
}

func renderBitmapSheet(src ui.ImageSource, availW, availH float32, shadowCol, borderCol style.Color) {
	imgW, imgH := ui.ImageSize(src)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if imgW > 0 && imgH > 0 {
		fit := min(availW/imgW, availH/imgH)
		drawW, drawH := imgW*fit, imgH*fit
		// TODO(mygo 1.0): .Size(drawW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(drawW), style.Height(drawH), style.Radius(4), style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 28, Spread: -2, Color: shadowCol})).Children(func() {
			// TODO(mygo 1.0): .Size(drawW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(drawW), style.Height(drawH), style.Radius(4), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(borderCol)).Children(func() {
				// TODO(mygo 1.0): .Size(drawW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Image(src).Fit(ui.FillBox).Style(style.Width(drawW), style.Height(drawH))
			})
		})
		return
	}
	ui.Image(src).Fit(ui.Contain).Style(style.MaxWidth(availW), style.MaxHeight(availH))
}

// pageTapZones adds invisible left and right tap regions over the reading
// canvas. Their actions follow the book's page progression direction.
func (a *App) pageTapZones(viewW float32, effCols int) {
	if a.reader == nil {
		return
	}
	// Keep tap zones inside the page margins so they do not cover the
	// outermost text column or inline links.
	zoneW := min(float32(32), max(float32(20), viewW*0.035))
	rtl := a.pageRTL()
	zone := func(key string, left bool, next bool) {
		if left {
			z := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(zoneW))
			if next {
				z.OnClick(func() {
					defer touch()
					if !a.busy {
						a.stepNext(effCols)
					}
				})
			} else {
				z.OnClick(func() {
					defer touch()
					if !a.busy {
						a.stepPrev(effCols)
					}
				})
			}
			return
		}
		z := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Right(0), style.Top(0), style.Bottom(0), style.Width(zoneW))
		if next {
			z.OnClick(func() {
				defer touch()
				if !a.busy {
					a.stepNext(effCols)
				}
			})
		} else {
			z.OnClick(func() {
				defer touch()
				if !a.busy {
					a.stepPrev(effCols)
				}
			})
		}
	}
	zone("page-zone-left", true, rtl)
	zone("page-zone-right", false, !rtl)
}

// nativePageView draws the current page edge-to-edge with native MyGo widgets:
// text formats become styled typographic blocks (1-column scroll or 2/3-page
// book spread), while PDF and comic pages are rendered as shadowed matte bitmaps.
func (a *App) nativePageView() {
	bg, fg, muted, isDarkPaper, _, base, family, leading := a.readerStyleParams()
	viewW, viewH := a.readerCanvasSize()
	effCols := effectiveColumns(a.columns, viewW)

	// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Grow(1), style.Height(style.Fill), style.Overflow(style.Clip), style.Background(bg)).Children(func() {
		if a.page.Fixed != nil && len(a.fixedPages) > 0 {
			a.hasLandBlock = false
			a.renderFixedView(viewW, viewH, effCols, bg, fg, muted, isDarkPaper, family, leading)
			a.pageTapZones(viewW, effCols)
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.pageImage != nil {
			matteBg := bg.Mix(fg, 0.04)
			shadowCol := style.RGBA(0, 0, 0, 0.16)
			borderCol := style.RGBA(0, 0, 0, 0.06)
			if isDarkPaper {
				matteBg = style.Hex("#0e0e10")
				shadowCol = style.RGBA(0, 0, 0, 0.55)
				borderCol = style.RGBA(255, 255, 255, 0.08)
			}
			imgs := a.spreadPages
			if len(imgs) == 0 {
				imgs = []ui.ImageSource{a.pageImage}
			}
			show := min(effCols, len(imgs))
			availW := max(float32(120), viewW-48)
			availH := max(float32(120), viewH-48)

			// TODO(mygo 1.0): .Background(matteBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Align(style.Center), style.Justify(style.Center), style.Background(matteBg)).Children(func() {
				if show <= 1 {
					renderBitmapSheet(imgs[0], availW, availH, shadowCol, borderCol)
					return
				}
				gap := float32(16)
				if show == 3 {
					gap = 14
				}
				slotW := max(float32(80), (availW-gap*float32(show-1))/float32(show))
				ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					rtl := a.pageRTL()
					for i := 0; i < show; i++ {
						idx := i
						if rtl {
							idx = show - 1 - i
						}
						renderBitmapSheet(imgs[idx], slotW, availH, shadowCol, borderCol)
					}
				})
			})
			a.pageTapZones(viewW, effCols)
			return
		}

		if a.effectiveVertical() {
			a.renderVerticalContent(bg, fg, muted, base, family, leading, viewW, viewH, effCols)
			a.pageTapZones(viewW, effCols)
			return
		}

		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if effCols >= 2 {
			cols := a.ensurePagination(viewW, viewH, effCols)
			outerX, gutter, padTop, padBot, footerH, colW, _ := spreadGeometry(viewW, viewH, effCols)
			maxImgH := max(float32(120), (viewH-padTop-padBot-footerH)*0.70)
			dividerColor := fg.Alpha(0.08)
			if isDarkPaper {
				dividerColor = fg.Alpha(0.10)
			}

			// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(padTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(bg), style.Padding(padTop, outerX, padBot, outerX)).Children(func() {
				ui.Row().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Stretch)).Children(func() {
					for slot := 0; slot < effCols; slot++ {
						if slot > 0 {
							// TODO(mygo 1.0): .Width(gutter) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Padding(footerH + 8) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(style.Width(gutter), style.Height(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Padding(8, 0, footerH+8, 0)).Children(func() {
								// TODO(mygo 1.0): .Background(dividerColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(dividerColor))
							})
						}
						colIdx := a.spreadIdx*effCols + slot
						if a.pageRTL() {
							colIdx = a.spreadIdx*effCols + (effCols - 1 - slot)
						}
						// TODO(mygo 1.0): .Width(colW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Style(style.Width(colW), style.Height(style.Fill), style.NoShrink(true)).Children(func() {
							ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Overflow(style.Clip), style.Gap(10)).Children(func() {
								if len(a.page.Blocks) == 0 {
									if slot == 0 {
										// TODO(mygo 1.0): .Font(family) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										// TODO(mygo 1.0): .FontSize(base * 0.85) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										ui.Text(a.m().ReaderLoadingPage()).Style(style.Font(family), style.FontSize(base*0.85), style.TextColor(muted))
									}
									return
								}
								if colIdx >= len(cols) {
									return
								}
								for j, frag := range cols[colIdx].items {
									a.renderNativeBlock(frag, base, family, leading, colW, maxImgH, fg, muted, style.Palette.Accent, isDarkPaper, a.blockImages, j == 0)
								}
							})
							// TODO(mygo 1.0): .Height(footerH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(style.Height(footerH), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								if len(a.page.Blocks) > 0 && colIdx < len(cols) {
									// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Textf("%d / %d", colIdx+1, len(cols)).
										Style(style.FontSize(11), style.TextColor(muted), style.Opacity(0.65))
								}
							})
						})
					}
				})
			})
			a.pageTapZones(viewW, effCols)
			return
		}

		// Single-column continuous vertical reading flow.
		padH := (viewW - 680) / 2
		if padH < 40 {
			padH = 40
		}
		if padH > 220 {
			padH = 220
		}
		contentW := max(float32(280), viewW-2*padH)
		if a.hasPendingScroll {
			a.readerScroll.Y = a.pendingScrollY
			a.hasPendingScroll = false
		}
		landBlock := -1
		landOffset := 0
		if a.hasLandBlock {
			landBlock = a.pendingLandBlock
			landOffset = a.pendingLandOffset
			a.pendingLandOffset = 0
			a.hasLandBlock = false
			// Re-issue the reveal once on the following frame when the
			// navigation was queued by a headless click; the immediate
			// post-input pass can commit without applying reveals.
			a.retryLandBlock = landBlock
			a.retryLandOffset = landOffset
		} else if a.retryLandBlock > 0 {
			if a.readerScroll.Y == 0 {
				landBlock = a.retryLandBlock
				landOffset = a.retryLandOffset
			}
			a.retryLandBlock = 0
			a.retryLandOffset = 0
		}
		if landBlock >= 0 {
			a.setAnchor(landBlock, landOffset)
			a.lastScrollAnchor = a.readerScroll.Y
			a.hasLastScrollAnchor = true
			a.preserveLandAnchor = true
		} else if a.preserveLandAnchor {
			if a.readerScroll.Y != a.lastScrollAnchor {
				a.lastScrollAnchor = a.readerScroll.Y
			}
			a.preserveLandAnchor = false
		} else if !a.hasLastScrollAnchor || a.readerScroll.Y != a.lastScrollAnchor {
			block, off := a.scrollAnchor(viewW, base, family, leading, fg, muted, style.Palette.Accent, isDarkPaper)
			a.setAnchor(block, off)
			a.lastScrollAnchor = a.readerScroll.Y
			a.hasLastScrollAnchor = true
		}
		a.scheduleProgress(false)

		ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).TrackScroll(&a.readerScroll).Children(func() {
			// TODO(mygo 1.0): .Padding(padH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Gap(12), style.Padding(44, padH, 56, padH), style.Width(style.Fill)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(a.page.Blocks) == 0 {
					// TODO(mygo 1.0): .Font(family) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .FontSize(base * 0.85) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.m().ReaderLoadingPage()).Style(style.Font(family), style.FontSize(base*0.85), style.TextColor(muted))
					return
				}
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, block := range a.page.Blocks {
					if i == landBlock {
						anchor := ui.Column().Key("reader-land-block").Style(style.Width(style.Fill))
						anchor.Children(func() {
							a.renderNativeBlock(pageFragment{block: block, origIdx: i}, base, family, leading, contentW, 520, fg, muted, style.Palette.Accent, isDarkPaper, a.blockImages, false)
						})
						anchor.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start})
						continue
					}
					a.renderNativeBlock(pageFragment{block: block, origIdx: i}, base, family, leading, contentW, 520, fg, muted, style.Palette.Accent, isDarkPaper, a.blockImages, false)
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.reader != nil {
					// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf("%d / %d", a.reader.Position()+1, a.reader.Count).
						Style(style.FontSize(11.5), style.TextColor(muted), style.Opacity(0.75), style.AlignSelf(style.Center), style.Padding(24, 0, 8, 0))
				}
			})
		})
		a.pageTapZones(viewW, effCols)
	})
}
