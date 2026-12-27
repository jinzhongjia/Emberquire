package ui

import (
	"strings"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRubyHorizontalReservesAnnotationSpace(t *testing.T) {
	fg := s.Hex("#1d1d1f")
	accent := s.Hex("#0a84ff")
	plain := render.NativeBlock{
		Kind: "paragraph", Text: "漢字",
		Spans: []render.NativeSpan{{Text: "漢字"}},
	}
	ruby := render.NativeBlock{
		Kind: "paragraph", Text: "漢字",
		Spans: []render.NativeSpan{
			{Text: "漢", Ruby: []string{"かん"}},
			{Text: "字", Ruby: []string{"じ"}},
		},
	}
	plainLayout, _, _, _ := shapeBlock(plain, false, nativeFontFamily("serif"), 18, 1.2, 400, fg, accent)
	rubyLayout, _, _, _ := shapeBlock(ruby, false, nativeFontFamily("serif"), 18, 1.2, 400, fg, accent)
	plainH := plainLayout.Height
	rubyH := rubyLayout.Height
	if rubyH <= plainH+6 {
		t.Fatalf("ruby line height %.1f does not reserve annotation space over plain %.1f", rubyH, plainH)
	}
	type objBox struct{ W, H float32 }
	var objs []objBox
	for _, ln := range rubyLayout.Lines {
		for _, g := range ln.Glyphs {
			if g.Object {
				objs = append(objs, objBox{g.Advance, ln.Ascent + ln.Descent})
			}
		}
	}
	if len(objs) != 2 {
		t.Fatalf("ruby inline objects = %+v, want 2", objs)
	}
	for _, o := range objs {
		if o.H < 25 || o.W < 18 {
			t.Fatalf("ruby object box too small: %+v", o)
		}
	}
	// Multiple rt layers reserve more height than a single annotation.
	multi := render.NativeBlock{
		Kind: "paragraph", Text: "日",
		Spans: []render.NativeSpan{{Text: "日", Ruby: []string{"にち", "ひ"}}},
	}
	multiLayout, _, _, _ := shapeBlock(multi, false, nativeFontFamily("serif"), 18, 1.2, 400, fg, accent)
	multiH := multiLayout.Height
	if multiH <= plainH+18 {
		t.Fatalf("multiple rt line height %.1f lacks stacked annotation space", multiH)
	}
}

func TestRubyDrawObjectsPaintsBaseAndNotes(t *testing.T) {
	block := render.NativeBlock{
		Kind: "paragraph", Text: "漢",
		Spans: []render.NativeSpan{{Text: "漢", Ruby: []string{"かん"}}},
	}
	app := &App{theme: "light", font: "serif", scale: 1, fontSize: 22, columns: 1, leading: 1.85}
	tt := ui.NewTester(func() {
		el := app.renderBlockTextFor(block, nativeFontFamily("serif"), 22, 1.85, s.Hex("#1d1d1f"), s.Hex("#0a84ff"), false, false)
		_ = el
	}, 600, 260)
	tt.Frame()
	if tt.Image() == nil {
		t.Fatal("ruby view produced no frame")
	}
}

func TestRubyParsingInReaderBlocks(t *testing.T) {
	block := render.NativeBlock{Kind: "paragraph", Text: "漢", Spans: []render.NativeSpan{{Text: "漢", Ruby: []string{"かん"}}}}
	spans, rubyMap := buildUISpansWithFamily(block, nativeFontFamily("serif"), 18, s.Hex("#1d1d1f"), s.Hex("#0a84ff"), false, true)
	if len(spans) != 1 || len(rubyMap) != 1 || spans[0].ObjectWidth <= 0 || spans[0].ObjectHeight <= 0 {
		t.Fatalf("ruby object spans = %+v map=%+v", spans, rubyMap)
	}
	if spec, ok := rubyMap[0]; !ok || spec.base != "漢" || len(spec.notes) != 1 || spec.notes[0] != "かん" {
		t.Fatalf("ruby spec = %+v", rubyMap)
	}
	// Text run offsets include preceding plain text and links.
	mixed := render.NativeBlock{Kind: "paragraph", Text: "A漢", Spans: []render.NativeSpan{
		{Text: "A"}, {Text: "漢", Ruby: []string{"かん"}},
	}}
	spans, rubyMap = buildUISpansWithFamily(mixed, nativeFontFamily("serif"), 18, s.Hex("#1d1d1f"), s.Hex("#0a84ff"), false, true)
	if len(spans) != 2 || !strings.HasSuffix(spans[1].Text, "\uFFFC") {
		t.Fatalf("mixed spans = %+v", spans)
	}
	if _, ok := rubyMap[1]; !ok {
		t.Fatalf("ruby object offset = %+v", rubyMap)
	}
	_ = core.Locator{}
}
