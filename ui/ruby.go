package ui

import (
	"unicode/utf8"

	"emberquire/internal/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rubyRender describes one inline ruby object drawn by DrawObjects. The base
// text and its annotations live in a single MyGo inline object so the line
// reserves the annotation height automatically.
type rubyRender struct {
	base        string
	notes       []string
	baseFont    ui.Font
	noteFont    ui.Font
	baseColor   style.Color
	noteColor   style.Color
	objectAbove float32
	objectBelow float32
	math        *mathRender
}

func shapeRunWidth(text string, f ui.Font) float32 {
	glyphs := ui.Shape(text, f)
	var w float32
	for _, g := range glyphs {
		if end := g.X + g.Advance; end > w {
			w = end
		}
	}
	if w <= 0 && text != "" {
		w = f.Size * float32(len([]rune(text)))
	}
	return w
}

func fontMetricsOr(f ui.Font, size float32) (ascent, descent float32) {
	m := f.Metrics()
	ascent, descent = m.Ascent, m.Descent
	if descent < 0 {
		descent = -descent
	}
	if ascent <= 0 || ascent > size*2 {
		ascent = size * 0.88
	}
	if descent <= 0 || descent > size {
		descent = size * 0.22
	}
	return ascent, descent
}

func spanTextColor(s render.NativeSpan, fg, accent style.Color) style.Color {
	c := fg
	if s.Link {
		c = accent
	}
	if col, ok := parseNativeColor(s.Color); ok {
		c = col
	}
	return c
}

// makeRubyRender builds the inline-object span and draw description for a
// NativeSpan carrying ruby annotations.
func makeRubyRender(s render.NativeSpan, family string, size float32, fg, accent style.Color) (ui.Span, rubyRender) {
	fam := family
	if s.FontFamily != "" {
		fam = s.FontFamily
	}
	weight := 0
	if s.Bold {
		weight = 700
	}
	baseFont := ui.Font{Family: fam, Size: size, Weight: weight, Italic: s.Italic, Lang: s.Lang}
	noteSize := max(float32(8), size*0.5)
	noteFont := ui.Font{Family: fam, Size: noteSize, Weight: weight, Lang: s.Lang}
	baseColor := spanTextColor(s, fg, accent)
	noteColor := fg.Alpha(0.68)
	if s.Link {
		noteColor = accent.Alpha(0.78)
	}
	baseW := shapeRunWidth(s.Text, baseFont)
	noteW := float32(0)
	for _, note := range s.Ruby {
		if w := shapeRunWidth(note, noteFont); w > noteW {
			noteW = w
		}
	}
	width := max(baseW, noteW) + 2
	layers := float32(len(s.Ruby))
	if layers < 1 {
		layers = 1
	}
	lineH := noteSize * 1.16
	rubyH := layers * lineH
	ascent, descent := fontMetricsOr(baseFont, size)
	above := rubYHeightForLine(rubyH, ascent, size)
	below := max(descent, size*0.2)
	obj := ui.Span{
		Text:          "\uFFFC",
		ObjectWidth:   width,
		ObjectHeight:  above,
		ObjectDescent: below,
	}
	spec := rubyRender{
		base:        s.Text,
		notes:       append([]string(nil), s.Ruby...),
		baseFont:    baseFont,
		noteFont:    noteFont,
		baseColor:   baseColor,
		noteColor:   noteColor,
		objectAbove: above,
		objectBelow: below,
	}
	return obj, spec
}

func rubYHeightForLine(rubyH, ascent, size float32) float32 {
	// RubYHeight includes room above the base's ascent plus a small gap.
	return rubyH + ascent + size*0.04
}

func drawRubyObject(p *ui.Painter, r ui.Rect, spec rubyRender) {
	baseBaseline := r.Y + spec.objectAbove
	noteLineH := spec.noteFont.Size * 1.16
	n := len(spec.notes)
	for i, note := range spec.notes {
		layerFromTop := n - 1 - i
		baseline := r.Y + float32(layerFromTop+1)*noteLineH - spec.noteFont.Size*0.22
		drawCenteredGlyphs(p, note, spec.noteFont, r.X, r.W, baseline, spec.noteColor)
	}
	drawCenteredGlyphs(p, spec.base, spec.baseFont, r.X, r.W, baseBaseline, spec.baseColor)
}

func drawCenteredGlyphs(p *ui.Painter, text string, f ui.Font, x, width, baseline float32, color style.Color) {
	if text == "" {
		return
	}
	glyphs := ui.Shape(text, f)
	w := shapeRunWidth(text, f)
	start := x + (width-w)/2
	p.Glyphs(glyphs, start, baseline, color)
}

// nativeTextSpan builds the styled run of a plain (not ruby, not math) span.
func nativeTextSpan(block render.NativeBlock, s render.NativeSpan, size float32, fg, accent style.Color) ui.Span {
	mono := nativeFontFamily("mono")
	attrs := []style.Attr{
		style.Italic(s.Italic),
		style.Underline(s.Underline),
		style.Strikethrough(s.Strikethrough),
	}
	if s.FontFamily != "" {
		attrs = append(attrs, style.Font(s.FontFamily))
	}
	if s.Bold {
		attrs = append(attrs, style.FontWeight(700))
	}
	if s.Code {
		if s.FontFamily == "" {
			attrs = append(attrs, style.Font(mono))
		}
		attrs = append(attrs, style.FontSize(size*0.86), style.Background(fg.Alpha(0.06)), style.Radius(4), style.PaddingX(float32(4)))
	}
	if s.Sup {
		attrs = append(attrs, style.FontSize(size*0.74), style.BaselineShift(size*0.32))
	} else if s.Sub {
		attrs = append(attrs, style.FontSize(size*0.74), style.BaselineShift(-size*0.18))
	}
	sp := ui.Span{Text: s.Text, Style: style.Of(attrs...)}
	if s.TextTransform == "" && block.TextTransform != "" && s.Href == nil {
		sp.Text = transformNativeText(sp.Text, block.TextTransform)
	}
	applyNativeSpanStyle(&sp, s, size, fg, accent)
	return sp
}

// emitInlineObject makes the element standing in a RichText for an inline
// object (ruby or math): a box of the object's size on the baseline, lowered
// by its descent, painted by the spec.
func emitInlineObject(obj ui.Span, spec rubyRender) {
	below := obj.ObjectDescent
	ui.Box().Style(style.Width(obj.ObjectWidth), style.Height(obj.ObjectHeight+below), style.BaselineShift(-below)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if spec.math != nil {
				drawMathObject(p, r, *spec.math)
			} else {
				drawRubyObject(p, r, spec)
			}
		})
}

// emitSpan adds a run to the RichText being made; a run in a language of its
// own goes in a RichText that sets it.
func emitSpan(sp ui.Span, lang string) {
	if lang == "" {
		ui.Spans([]ui.Span{sp})
		return
	}
	ui.RichText(func() { ui.Spans([]ui.Span{sp}) }).Lang(lang)
}

// richTextOf makes the RichText of spans built by buildUISpansLang: inline
// objects become elements drawn by their entry of rubyMap.
func richTextOf(spans []ui.Span, rubyMap map[int]rubyRender, langs []string) ui.Element {
	return ui.RichText(func() {
		pos := 0
		for i, sp := range spans {
			if sp.ObjectWidth > 0 {
				if spec, ok := rubyMap[pos]; ok {
					emitInlineObject(sp, spec)
					pos++
					continue
				}
			}
			lang := ""
			if i < len(langs) {
				lang = langs[i]
			}
			emitSpan(sp, lang)
			pos += utf8.RuneCountInString(sp.Text)
		}
	})
}

func buildUISpansWithFamily(block render.NativeBlock, family string, size float32, fg, accent style.Color, cont bool, ruby bool) ([]ui.Span, map[int]rubyRender) {
	spans, rubyMap, _ := buildUISpansLang(block, family, size, fg, accent, cont, ruby)
	return spans, rubyMap
}

// buildUISpansLang builds inline spans for a block, replacing ruby spans
// with inline objects and returning the draw map keyed by rune offset, and
// the language of each span ("" when it has none of its own).
func buildUISpansLang(block render.NativeBlock, family string, size float32, fg, accent style.Color, cont bool, ruby bool) ([]ui.Span, map[int]rubyRender, []string) {
	var spans []ui.Span
	var langs []string
	var rubyMap map[int]rubyRender
	if ruby {
		rubyMap = map[int]rubyRender{}
	}
	add := func(sp ui.Span, lang string) {
		spans = append(spans, sp)
		langs = append(langs, lang)
	}
	runePos := 0
	if !cont && needsFirstLineIndent(block) {
		add(ui.Span{Text: "\u3000\u3000"}, "")
		runePos += 2
	}
	if len(block.Spans) == 0 {
		text := transformNativeText(block.Text, block.TextTransform)
		add(ui.Span{Text: text}, block.Lang)
		return spans, rubyMap, langs
	}
	for _, s := range block.Spans {
		if ruby && s.Math != nil && s.Href == nil {
			if obj, spec, ok := makeMathInlineRender(s, family, size, fg, accent); ok {
				specCopy := spec
				if rubyMap != nil {
					rubyMap[runePos] = rubyRender{math: &specCopy}
				}
				add(obj, "")
				runePos++
				continue
			}
		}
		if ruby && len(s.Ruby) > 0 && s.Href == nil {
			obj, spec := makeRubyRender(s, family, size, fg, accent)
			if rubyMap != nil {
				rubyMap[runePos] = spec
			}
			add(obj, "")
			runePos++
			continue
		}
		sp := nativeTextSpan(block, s, size, fg, accent)
		runePos += utf8.RuneCountInString(sp.Text)
		add(sp, s.Lang)
	}
	return spans, rubyMap, langs
}

func buildUISpansFor(block render.NativeBlock, size float32, fg, accent style.Color, cont bool) []ui.Span {
	family := effectiveBlockFamily(block, "")
	spans, _ := buildUISpansWithFamily(block, family, size, fg, accent, cont, false)
	return spans
}
