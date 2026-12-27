package ui

import (
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/render"
	"github.com/egoist/mygo/ui"
)

func TestNativeReaderCSSBlockAndTableRendering(t *testing.T) {
	session := &render.Session{
		Book:  core.Book{ID: "css", Title: "CSS 渲染", Format: "epub"},
		Count: 1,
	}
	app := &App{
		reader:   session,
		theme:    "light",
		font:     "serif",
		scale:    1,
		fontSize: 18,
		columns:  1,
		leading:  1.85,
		status:   "阅读视图已加载",
	}
	app.setNativePage(&render.NativePage{Blocks: []render.NativeBlock{
		{
			Kind: "table", Text: "H | H2\nleft | right1\nright2",
			Rows: [][]string{{"H", "H2"}, {"left", "right1"}, {"right2"}},
			Cells: [][]render.NativeTableCell{
				{{Text: "H", ColSpan: 2, Header: true}},
				{{Text: "left", RowSpan: 2}, {Text: "right1"}},
				{{Text: "right2"}},
			},
			HeaderRows: 1,
		},
		{Kind: "list", Text: "roman item", ListMarker: "IV.", ListStyleType: "upper-roman", OrderedList: true},
		{Kind: "list", Text: "hidden marker", ListMarker: "", ListStyleType: "none", OrderedList: false},
		{
			Kind: "paragraph", Text: "hello styled",
			Direction: "rtl", TextTransform: "uppercase", PaddingTop: 4, PaddingLeft: 6,
			BorderTopWidth: 2, BorderTopColor: "#224466", BackgroundColor: "#0b3d2e", TextColor: "#1a4d8f",
			LetterSpacing: 0.1,
		},
		{Kind: "paragraph", Text: "inline styled", Spans: []render.NativeSpan{
			{Text: "red", Color: "#cc0000", SmallCaps: true, TextTransform: "uppercase"},
			{Text: " plain"},
		}},
	}})
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.Frame()
	for _, want := range []string{"H", "left", "right1", "right2", "IV.", "HELLO STYLED", "RED"} {
		if !tt.HasText(want) {
			t.Fatalf("missing rendered %q: %v", want, tt.Texts())
		}
	}
}
