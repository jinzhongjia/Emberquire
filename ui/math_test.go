package ui

import (
	"testing"

	"emberquire/internal/mathml"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMathLayoutConstructs(t *testing.T) {
	font := ui.Font{Family: nativeFontFamily("serif"), Size: 18}
	x := &mathml.Node{Kind: "mi", Text: "x"}
	two := &mathml.Node{Kind: "mn", Text: "2"}
	base := layoutMathNode(x, font, 0)
	if base == nil || base.w <= 0 || base.height() <= 0 {
		t.Fatalf("base box = %+v", base)
	}
	frac := layoutMathNode(&mathml.Node{Kind: "frac", Children: []*mathml.Node{x, two}}, font, 0)
	if frac == nil || frac.height() <= base.height() || frac.w <= 0 {
		t.Fatalf("frac box = %+v base=%+v", frac, base)
	}
	sup := layoutMathNode(&mathml.Node{Kind: "sup", Children: []*mathml.Node{x, two}}, font, 0)
	if sup == nil || sup.ascent <= base.ascent {
		t.Fatalf("sup ascent = %v base = %v", sup, base.ascent)
	}
	sub := layoutMathNode(&mathml.Node{Kind: "sub", Children: []*mathml.Node{x, two}}, font, 0)
	if sub == nil || sub.descent <= base.descent {
		t.Fatalf("sub descent = %v base = %v", sub, base.descent)
	}
	subsup := layoutMathNode(&mathml.Node{Kind: "subsup", Children: []*mathml.Node{x, two, two}}, font, 0)
	if subsup == nil || subsup.ascent <= base.ascent || subsup.descent <= base.descent {
		t.Fatalf("subsup box = %+v", subsup)
	}
	sqrt := layoutMathNode(&mathml.Node{Kind: "sqrt", Children: []*mathml.Node{x}}, font, 0)
	if sqrt == nil || sqrt.w <= base.w || sqrt.ascent <= base.ascent {
		t.Fatalf("sqrt box = %+v base=%+v", sqrt, base)
	}
	root := layoutMathNode(&mathml.Node{Kind: "root", Children: []*mathml.Node{x, &mathml.Node{Kind: "mn", Text: "3"}}}, font, 0)
	if root == nil || root.w <= base.w || root.height() <= 0 {
		t.Fatalf("root box = %+v", root)
	}
	fenced := layoutMathNode(&mathml.Node{Kind: "fenced", Open: "[", Close: "]", Sep: ",", Children: []*mathml.Node{x, two}}, font, 0)
	if fenced == nil || fenced.w <= base.w {
		t.Fatalf("fenced box = %+v", fenced)
	}
	underover := layoutMathNode(&mathml.Node{Kind: "underover", Children: []*mathml.Node{{Kind: "mo", Text: "∑"}, two, x}}, font, 0)
	if underover == nil || underover.height() <= base.height() {
		t.Fatalf("underover box = %+v", underover)
	}
	// Unsupported constructs fall back to linear text boxes.
	fallback := layoutMathNode(&mathml.Node{Kind: "table", Children: []*mathml.Node{{Kind: "row", Children: []*mathml.Node{{Kind: "row", Children: []*mathml.Node{x, two}}}}}}, font, 0)
	if fallback == nil || fallback.w <= 0 {
		t.Fatalf("table fallback = %+v", fallback)
	}
	// Draw each construct into a real painter and check ink is produced.
	for name, box := range map[string]*mathBox{"frac": frac, "sup": sup, "sub": sub, "subsup": subsup, "sqrt": sqrt, "root": root, "underover": underover} {
		box := box
		tt := ui.NewTester(func() {
			// TODO(mygo 1.0): .Size(box.w + 16) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(box.w+16), s.Height(box.height()+16)).Draw(func(p *ui.Painter, r ui.Rect) {
				box.draw(p, r.X+8, r.Y+8+box.ascent, s.Hex("#101010"))
			})
		}, 120, 80)
		tt.Frame()
		img := tt.Image()
		if img == nil {
			t.Fatalf("%s produced no image", name)
		}
		dark := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				if img.RGBAAt(x, y).R < 100 && img.RGBAAt(x, y).G < 100 {
					dark++
				}
			}
		}
		if dark == 0 {
			t.Fatalf("%s draw produced no ink", name)
		}
	}
}
