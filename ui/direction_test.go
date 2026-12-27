package ui

import (
	"image"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/render"
	"github.com/egoist/mygo/ui"
)

func darkPixelsIn(img *image.RGBA, y0, y1 int) (left, right int) {
	b := img.Bounds()
	mid := (b.Min.X + b.Max.X) / 2
	for y := max(b.Min.Y, y0); y < min(b.Max.Y, y1); y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r+g+bl < 3*0x9000 {
				if x < mid {
					left++
				} else {
					right++
				}
			}
		}
	}
	return left, right
}

func renderDirectionPage(t *testing.T, blocks []render.NativeBlock) *ui.Tester {
	t.Helper()
	session := &render.Session{Book: core.Book{ID: "dir", Title: "dir", Format: "epub"}, Count: 1}
	a := &App{
		reader: session, theme: "light", font: "serif", scale: 1, fontSize: 22, columns: 1, leading: 1.85, status: "阅读视图已加载",
		page: render.NativePage{WritingMode: "horizontal-tb", PageDirection: "ltr", Blocks: blocks},
	}
	tt := ui.NewTester(func() { reactive(a.view) }, 800, 500)
	tt.Frame()
	return tt
}

func TestNativeReaderRTLAlignmentAndLang(t *testing.T) {
	rtlBlocks := []render.NativeBlock{
		{Kind: "paragraph", Text: "مرحبا بالعالم", Direction: "rtl", Lang: "ar"},
		{Kind: "paragraph", Text: "نص عربي مع OpenAI 2026", Direction: "rtl", Lang: "ar", Spans: []render.NativeSpan{
			{Text: "نص عربي مع ", Direction: "rtl", Lang: "ar"},
			{Text: "OpenAI 2026", Direction: "ltr", Lang: "en"},
		}},
	}
	tt := renderDirectionPage(t, rtlBlocks)
	if !tt.HasText("مرحبا بالعالم") || !tt.HasText("OpenAI 2026") {
		t.Fatalf("RTL/mixed text missing: %v", tt.Texts())
	}
	rect, ok := tt.Find("مرحبا بالعالم")
	if !ok {
		t.Fatalf("RTL paragraph label missing: %v", tt.Texts())
	}
	// Compare dark ink on the left and right halves of the first paragraph's
	// band. An RTL element aligns its start edge to the right.
	left, right := darkPixelsIn(tt.Image(), int(rect.Y), int(rect.Y+rect.H))
	if right <= left {
		t.Fatalf("RTL paragraph not right-aligned: dark left=%d right=%d rect=%+v", left, right, rect)
	}
	ltrTT := renderDirectionPage(t, []render.NativeBlock{
		{Kind: "paragraph", Text: "Hello world", Direction: "ltr", Lang: "en"},
	})
	lrect, ok := ltrTT.Find("Hello world")
	if !ok {
		t.Fatalf("LTR paragraph label missing: %v", ltrTT.Texts())
	}
	left, right = darkPixelsIn(ltrTT.Image(), int(lrect.Y), int(lrect.Y+lrect.H))
	if left <= right {
		t.Fatalf("LTR paragraph not left-aligned: dark left=%d right=%d rect=%+v", left, right, lrect)
	}
}
