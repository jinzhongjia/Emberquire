package ui

import (
	"strings"

	"emberquire/internal/mathml"
	"emberquire/internal/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// mathBox is a laid-out formula fragment with a baseline and a draw callback.
type mathBox struct {
	w, ascent, descent float32
	draw               func(p *ui.Painter, x, baseline float32, color style.Color)
}

func (b *mathBox) height() float32 {
	if b == nil {
		return 0
	}
	return b.ascent + b.descent
}

type mathRender struct {
	layout *mathBox
	color  style.Color
}

func scaleFont(f ui.Font, factor float32) ui.Font {
	f.Size *= factor
	return f
}

func mathTextBox(text string, f ui.Font) *mathBox {
	if text == "" {
		return &mathBox{}
	}
	ascent, descent := fontMetricsOr(f, f.Size)
	w := shapeRunWidth(text, f)
	if w <= 0 {
		w = f.Size * float32(len([]rune(text))) * 0.5
	}
	return &mathBox{
		w:       w,
		ascent:  ascent,
		descent: descent,
		draw: func(p *ui.Painter, x, baseline float32, color style.Color) {
			glyphs := ui.Shape(text, f)
			if len(glyphs) > 0 {
				p.Glyphs(glyphs, x, baseline, color)
			}
		},
	}
}

func mathFallbackBox(n *mathml.Node, f ui.Font) *mathBox {
	if n == nil {
		return nil
	}
	return mathTextBox(mathml.LinearizeNode(n), f)
}

func hconcat(boxes []*mathBox) *mathBox {
	var nonNil []*mathBox
	var w, ascent, descent float32
	for _, b := range boxes {
		if b == nil {
			continue
		}
		nonNil = append(nonNil, b)
		w += b.w
		if b.ascent > ascent {
			ascent = b.ascent
		}
		if b.descent > descent {
			descent = b.descent
		}
	}
	if len(nonNil) == 0 {
		return &mathBox{}
	}
	return &mathBox{
		w:       w,
		ascent:  ascent,
		descent: descent,
		draw: func(p *ui.Painter, x, baseline float32, color style.Color) {
			cx := x
			for _, b := range nonNil {
				if b.draw != nil {
					b.draw(p, cx, baseline, color)
				}
				cx += b.w
			}
		},
	}
}

func mathSpaceBox(w, ascent, descent float32) *mathBox {
	return &mathBox{w: w, ascent: ascent, descent: descent}
}

// layoutMathNode performs a compact two-dimensional layout for rows,
// fractions, scripts, roots, fences, limits and tables. Constructs outside
// that subset fall back to linear text boxes.
func layoutMathNode(n *mathml.Node, f ui.Font, depth int) *mathBox {
	if n == nil {
		return nil
	}
	if depth > 40 {
		return mathFallbackBox(n, f)
	}
	child := func(i int) *mathBox {
		if i < 0 || i >= len(n.Children) {
			return &mathBox{}
		}
		return layoutMathNode(n.Children[i], f, depth+1)
	}
	switch n.Kind {
	case "mi":
		font := f
		font.Italic = true
		return mathTextBox(n.Text, font)
	case "mn", "mo", "mtext":
		return mathTextBox(n.Text, f)
	case "ms":
		return mathTextBox(`"`+n.Text+`"`, f)
	case "mspace":
		ascent, descent := fontMetricsOr(f, f.Size)
		return mathSpaceBox(f.Size*0.35, ascent, descent)
	case "row":
		boxes := make([]*mathBox, 0, len(n.Children))
		for _, c := range n.Children {
			b := layoutMathNode(c, f, depth+1)
			if b != nil {
				boxes = append(boxes, b)
			}
		}
		return hconcat(boxes)
	case "frac":
		num := layoutMathNodeAt(n.Children, 0, scaleFont(f, 0.9), depth+1)
		den := layoutMathNodeAt(n.Children, 1, scaleFont(f, 0.9), depth+1)
		if len(n.Children) < 2 {
			boxes := make([]*mathBox, 0, len(n.Children))
			for _, c := range n.Children {
				boxes = append(boxes, layoutMathNode(c, f, depth+1))
			}
			return hconcat(boxes)
		}
		pad := f.Size * 0.12
		gap := f.Size * 0.12
		barThick := max(float32(1), f.Size*0.055)
		axis := -f.Size * 0.28 // bar relative to baseline
		numBaseline := axis - gap - num.descent
		denBaseline := axis + gap + den.ascent
		width := max(num.w, den.w) + 2*pad
		ascent := -(numBaseline - num.ascent)
		if ascent < 0 {
			ascent = 0
		}
		descent := denBaseline + den.descent
		if descent < 0 {
			descent = 0
		}
		return &mathBox{
			w:       width,
			ascent:  ascent,
			descent: descent,
			draw: func(p *ui.Painter, x, baseline float32, color style.Color) {
				if num.draw != nil {
					num.draw(p, x+(width-num.w)/2, baseline+numBaseline, color)
				}
				p.Line(x+pad*0.3, baseline+axis, x+width-pad*0.3, baseline+axis, barThick, color)
				if den.draw != nil {
					den.draw(p, x+(width-den.w)/2, baseline+denBaseline, color)
				}
			},
		}
	case "sup", "sub", "subsup":
		if len(n.Children) < 2 {
			return mathFallbackBox(n, f)
		}
		base := child(0)
		scriptFont := scaleFont(f, 0.68)
		supIdx, subIdx := 1, 1
		hasSup, hasSub := false, false
		switch n.Kind {
		case "sup":
			hasSup = true
		case "sub":
			hasSub = true
		default:
			hasSup, hasSub = true, true
			subIdx = 1
			supIdx = 2
		}
		var sup, sub *mathBox
		if hasSup && supIdx < len(n.Children) {
			sup = layoutMathNode(n.Children[supIdx], scriptFont, depth+1)
		}
		if hasSub && subIdx < len(n.Children) {
			sub = layoutMathNode(n.Children[subIdx], scriptFont, depth+1)
		}
		shiftUp := f.Size * 0.42
		shiftDown := f.Size * 0.26
		scriptW := float32(0)
		if sup != nil && sup.w > scriptW {
			scriptW = sup.w
		}
		if sub != nil && sub.w > scriptW {
			scriptW = sub.w
		}
		width := base.w + scriptW + f.Size*0.03
		ascent := base.ascent
		if sup != nil {
			if h := shiftUp + sup.ascent; h > ascent {
				ascent = h
			}
		}
		descent := base.descent
		if sub != nil {
			if d := shiftDown + sub.descent; d > descent {
				descent = d
			}
		}
		return &mathBox{
			w:       width,
			ascent:  ascent,
			descent: descent,
			draw: func(p *ui.Painter, x, baseline float32, color style.Color) {
				if base.draw != nil {
					base.draw(p, x, baseline, color)
				}
				if sup != nil && sup.draw != nil {
					sup.draw(p, x+base.w, baseline-shiftUp, color)
				}
				if sub != nil && sub.draw != nil {
					sub.draw(p, x+base.w, baseline+shiftDown, color)
				}
			},
		}
	case "sqrt":
		content := mathFallbackBox(&mathml.Node{Kind: "row", Children: n.Children}, f)
		if len(n.Children) == 0 {
			content = &mathBox{}
		} else if len(n.Children) == 1 {
			content = child(0)
		}
		radical := mathTextBox("√", f)
		pad := f.Size * 0.2
		thick := max(float32(1), f.Size*0.045)
		width := radical.w + content.w + pad + f.Size*0.08
		ascent := max(content.ascent+f.Size*0.16, radical.ascent)
		descent := max(content.descent, radical.descent)
		return &mathBox{
			w:       width,
			ascent:  ascent,
			descent: descent,
			draw: func(p *ui.Painter, x, baseline float32, color style.Color) {
				if radical.draw != nil {
					radical.draw(p, x, baseline, color)
				}
				cx := x + radical.w
				if content.draw != nil {
					content.draw(p, cx, baseline, color)
				}
				lineY := baseline - content.ascent - f.Size*0.10
				p.Line(cx, lineY, cx+content.w+pad, lineY, thick, color)
			},
		}
	case "root":
		if len(n.Children) < 2 {
			return mathFallbackBox(n, f)
		}
		base := layoutMathNode(n.Children[0], f, depth+1)
		index := layoutMathNode(n.Children[1], scaleFont(f, 0.5), depth+1)
		radical := mathTextBox("√", f)
		pad := f.Size * 0.2
		thick := max(float32(1), f.Size*0.045)
		width := max(index.w*0.75+radical.w, radical.w) + base.w + pad + f.Size*0.08
		ascent := max(base.ascent+f.Size*0.16, radical.ascent)
		descent := max(base.descent, radical.descent)
		if h := index.height() + f.Size*0.35; h > ascent {
			ascent = h
		}
		return &mathBox{
			w:       width,
			ascent:  ascent,
			descent: descent,
			draw: func(p *ui.Painter, x, baseline float32, color style.Color) {
				rx := x + index.w*0.65
				if index.draw != nil {
					index.draw(p, x, baseline-radical.ascent-index.descent*0.5, color)
				}
				if radical.draw != nil {
					radical.draw(p, rx, baseline, color)
				}
				cx := rx + radical.w
				if base.draw != nil {
					base.draw(p, cx, baseline, color)
				}
				lineY := baseline - base.ascent - f.Size*0.10
				p.Line(cx, lineY, cx+base.w+pad, lineY, thick, color)
			},
		}
	case "fenced":
		var parts []*mathBox
		if n.Open != "" {
			parts = append(parts, mathTextBox(n.Open, f))
		}
		for i, c := range n.Children {
			if i > 0 {
				sep := ","
				if n.Sep != "" {
					sep = string([]rune(n.Sep)[0])
				}
				parts = append(parts, mathTextBox(sep+" ", f))
			}
			parts = append(parts, layoutMathNode(c, f, depth+1))
		}
		if n.Close != "" {
			parts = append(parts, mathTextBox(n.Close, f))
		}
		return hconcat(parts)
	case "under", "over", "underover":
		if len(n.Children) < 2 {
			return mathFallbackBox(n, f)
		}
		base := child(0)
		scriptFont := scaleFont(f, 0.68)
		var under, over *mathBox
		switch n.Kind {
		case "under":
			under = layoutMathNodeAt(n.Children, 1, scriptFont, depth+1)
		case "over":
			over = layoutMathNodeAt(n.Children, 1, scriptFont, depth+1)
		default:
			under = layoutMathNodeAt(n.Children, 1, scriptFont, depth+1)
			over = layoutMathNodeAt(n.Children, 2, scriptFont, depth+1)
		}
		gap := f.Size * 0.1
		width := base.w
		if over != nil && over.w > width {
			width = over.w
		}
		if under != nil && under.w > width {
			width = under.w
		}
		ascent := base.ascent
		descent := base.descent
		if over != nil {
			ascent = base.ascent + gap + over.height()
		}
		if under != nil {
			descent = base.descent + gap + under.height()
		}
		return &mathBox{
			w:       width,
			ascent:  ascent,
			descent: descent,
			draw: func(p *ui.Painter, x, baseline float32, color style.Color) {
				if base.draw != nil {
					base.draw(p, x+(width-base.w)/2, baseline, color)
				}
				if over != nil && over.draw != nil {
					overBaseline := baseline - base.ascent - gap - over.descent
					over.draw(p, x+(width-over.w)/2, overBaseline, color)
				}
				if under != nil && under.draw != nil {
					underBaseline := baseline + base.descent + gap + under.ascent
					under.draw(p, x+(width-under.w)/2, underBaseline, color)
				}
			},
		}
	default:
		return mathFallbackBox(n, f)
	}
}

func layoutMathNodeAt(children []*mathml.Node, idx int, f ui.Font, depth int) *mathBox {
	if idx < 0 || idx >= len(children) {
		return &mathBox{}
	}
	b := layoutMathNode(children[idx], f, depth)
	if b == nil {
		return &mathBox{}
	}
	return b
}

func layoutMathInline(node *mathml.Node, family string, size float32) *mathBox {
	if node == nil {
		return nil
	}
	return layoutMathNode(node, ui.Font{Family: family, Size: size}, 0)
}

func layoutMathDisplay(block render.NativeBlock, family string, size float32) *mathBox {
	if block.Math == nil {
		return nil
	}
	family = effectiveBlockFamily(block, family)
	return layoutMathNode(block.Math, ui.Font{Family: family, Size: size}, 0)
}

// makeMathInlineRender builds an inline object span for a NativeSpan with a
// MathML tree. It falls back to plain linear text when layout is unavailable.
func makeMathInlineRender(s render.NativeSpan, family string, size float32, fg, accent style.Color) (ui.Span, mathRender, bool) {
	if s.Math == nil {
		return ui.Span{}, mathRender{}, false
	}
	fam := family
	if s.FontFamily != "" {
		fam = s.FontFamily
	}
	if s.Italic {
		// The tree's identifiers are already italic; the surrounding style
		// does not override the math font.
	}
	box := layoutMathInline(s.Math, fam, size*1.02)
	if box == nil || box.w <= 0 || box.height() <= 0 {
		return ui.Span{}, mathRender{}, false
	}
	color := spanTextColor(s, fg, accent)
	const pad = float32(1.5)
	// TODO(mygo 1.0): a ui.Span has no Lang in 1.0: set Lang on the RichText, which its runs take
	obj := ui.Span{
		Text:          "\uFFFC",
		ObjectWidth:   box.w + pad*2,
		ObjectHeight:  box.ascent,
		ObjectDescent: box.descent,
		Lang:          s.Lang,
	}
	return obj, mathRender{layout: box, color: color}, true
}

func drawMathObject(p *ui.Painter, r ui.Rect, spec mathRender) {
	if spec.layout == nil || spec.layout.draw == nil {
		return
	}
	baseline := r.Y + spec.layout.ascent
	spec.layout.draw(p, r.X+(r.W-spec.layout.w)/2, baseline, spec.color)
}

// renderMathBlock draws a display math block (centered when requested) and
// exposes the linearized formula as its accessible label.
func (a *App) renderMathBlock(block render.NativeBlock, family string, base float32, fg, muted, accent style.Color) ui.Element {
	size := base * 1.04
	box := layoutMathDisplay(block, family, size)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if box == nil || box.w <= 0 {
		return ui.Text(block.Text).
			Style(style.Font(effectiveBlockFamily(block, family)), style.FontSize(base), style.TextColor(fg), style.Width(style.Fill)).Label(block.Text).
			Role(ui.RoleImage)

	}
	padTop := max(float32(4), block.MarginTop)
	padBot := max(float32(4), block.MarginBottom)
	align := style.Center
	switch block.Align {
	case "left":
		align = style.Start
	case "right":
		align = style.End
	case "center", "":
		align = style.Center
	}
	boxW := box.w + base*0.5
	boxH := box.height() + base*0.4
	// TODO(mygo 1.0): .Padding(padTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	el := ui.Row().Style(style.Width(style.Fill), style.Justify(align), style.Padding(padTop, 0, padBot, 4)).Children(func() {
		// TODO(mygo 1.0): .Width(boxW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Height(boxH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(boxW), style.Height(boxH)).Label(block.Text).Role(ui.RoleImage).Draw(func(p *ui.Painter, r ui.Rect) {
			if box.draw == nil {
				return
			}
			baseline := r.Y + base*0.2 + box.ascent
			box.draw(p, r.X+(r.W-box.w)/2, baseline, fg)
		})
	})
	if bg, ok := parseNativeColor(block.BackgroundColor); ok {
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		el.Background(bg).Radius(8)
	}
	return el
}

// mathBlockHeight returns the display formula height used by pagination.
func mathBlockHeight(block render.NativeBlock, family string, base float32) float32 {
	box := layoutMathDisplay(block, family, base*1.04)
	if box == nil {
		return base * 1.6
	}
	return box.height() + base*0.4 + max(float32(4), block.MarginTop) + max(float32(4), block.MarginBottom)
}

func blockHasMath(block render.NativeBlock) bool {
	if block.Math != nil {
		return true
	}
	for _, s := range block.Spans {
		if s.Math != nil {
			return true
		}
	}
	return false
}

func mathLinearLabel(block render.NativeBlock) string {
	if strings.TrimSpace(block.Text) != "" {
		return block.Text
	}
	if block.Math != nil {
		return mathml.LinearizeNode(block.Math)
	}
	return ""
}
