package render

import (
	"context"
	"strings"
	"testing"

	"emberquire/internal/testutil"
)

func TestRubyParsingAndFallbackDropping(t *testing.T) {
	doc := `<html><body>
<p><ruby>漢<rp>（</rp><rt>かん</rt><rp>）</rp>字<rp>（</rp><rt>じ</rt><rp>）</rp></ruby>の読み方。</p>
<p><ruby><rb>東</rb><rb>京</rb><rtc><rt>とう</rt><rt>きょう</rt></rtc></ruby></p>
<p><ruby>日<rt>にち</rt><rt>ひ</rt></ruby>と<ruby>本<rt>ほん</rt></ruby></p>
<p>前<span><ruby><strong>光</strong><rt>ひかり</rt></ruby></span>後</p>
<p><ruby>漢<rt>かん</rt><ruby>字<rt>じ</rt></ruby></ruby></p>
</body></html>`
	blocks := extractBlocksWith([]byte(doc), "", nil)
	if len(blocks) != 5 {
		t.Fatalf("blocks = %+v", blocks)
	}
	var spans []NativeSpan
	for _, b := range blocks {
		spans = append(spans, b.Spans...)
	}
	findSpan := func(text string) *NativeSpan {
		for i := range spans {
			if spans[i].Text == text {
				return &spans[i]
			}
		}
		return nil
	}
	han := findSpan("漢")
	if han == nil || len(han.Ruby) != 1 || han.Ruby[0] != "かん" {
		t.Fatalf("漢 ruby = %+v (spans %+v)", han, spans)
	}
	ji := findSpan("字")
	if ji == nil || len(ji.Ruby) != 1 || ji.Ruby[0] != "じ" {
		t.Fatalf("字 ruby = %+v", ji)
	}
	for _, b := range blocks {
		if strings.Contains(b.Text, "（") || strings.Contains(b.Text, "）") {
			t.Fatalf("rp fallback leaked into text: %+v", b)
		}
	}
	tou := findSpan("東")
	kyou := findSpan("京")
	if tou == nil || len(tou.Ruby) != 1 || tou.Ruby[0] != "とう" || kyou == nil || len(kyou.Ruby) != 1 || kyou.Ruby[0] != "きょう" {
		t.Fatalf("rtc pairing = 東:%+v 京:%+v", tou, kyou)
	}
	ni := findSpan("日")
	if ni == nil || len(ni.Ruby) != 2 || ni.Ruby[0] != "にち" || ni.Ruby[1] != "ひ" {
		t.Fatalf("multiple rt = %+v", ni)
	}
	// Nested inline formatting inside a ruby base must keep the ruby and style.
	ko := findSpan("光")
	if ko == nil || len(ko.Ruby) != 1 || ko.Ruby[0] != "ひかり" || !ko.Bold {
		t.Fatalf("nested ruby base = %+v", ko)
	}
	// Adjacent plain text around the nested ruby stays in the same paragraph.
	if !strings.Contains(blocks[3].Text, "前") || !strings.Contains(blocks[3].Text, "後") {
		t.Fatalf("nested paragraph text = %q", blocks[3].Text)
	}
	// Nested ruby elements keep both base/annotation pairs.
	inner := findSpan("字")
	if inner == nil || len(inner.Ruby) != 1 || inner.Ruby[0] != "じ" {
		t.Fatalf("nested ruby = %+v", inner)
	}
}

func TestDirLangAndWritingModePropagation(t *testing.T) {
	doc := `<html lang="ar" dir="rtl"><head><style>
		.ltr { direction: ltr; }
		.vertical { writing-mode: vertical-rl; }
		.tcy { text-combine-upright: digits 2; }
	</style></head><body>
	<p lang="ar" dir="rtl">مرحبا <span lang="en" dir="ltr">Hello</span></p>
	<p dir="auto">שלום עולם</p>
	<p dir="auto">Plain English</p>
	<p class="ltr" lang="fr">Bonjour</p>
	<p class="vertical tcy">縦書き 2026</p>
	<p xml:lang="he" dir="rtl">שלום</p>
	</body></html>`
	blocks := extractBlocksWith([]byte(doc), "", nil)
	if len(blocks) != 6 {
		t.Fatalf("blocks = %+v", blocks)
	}
	if blocks[0].Direction != "rtl" || blocks[0].Lang != "ar" {
		t.Fatalf("rtl block dir/lang = %q/%q", blocks[0].Direction, blocks[0].Lang)
	}
	var sawEn bool
	for _, sp := range blocks[0].Spans {
		if strings.TrimSpace(sp.Text) == "Hello" {
			sawEn = true
			if sp.Direction != "ltr" || sp.Lang != "en" {
				t.Fatalf("span dir/lang = %q/%q", sp.Direction, sp.Lang)
			}
		}
	}
	if !sawEn {
		t.Fatalf("missing Hello span: %+v", blocks[0].Spans)
	}
	if blocks[1].Direction != "rtl" {
		t.Fatalf("dir=auto Hebrew = %q", blocks[1].Direction)
	}
	if blocks[2].Direction != "ltr" {
		t.Fatalf("dir=auto English = %q", blocks[2].Direction)
	}
	if blocks[3].Direction != "ltr" || blocks[3].Lang != "fr" {
		t.Fatalf("CSS direction override = %q/%q", blocks[3].Direction, blocks[3].Lang)
	}
	if blocks[4].WritingMode != "vertical-rl" || blocks[4].TextCombine != "digits 2" {
		t.Fatalf("writing-mode/text-combine = %q/%q", blocks[4].WritingMode, blocks[4].TextCombine)
	}
	if blocks[5].Lang != "he" || blocks[5].Direction != "rtl" {
		t.Fatalf("xml:lang propagation = %q/%q", blocks[5].Lang, blocks[5].Direction)
	}
	// Spans inherit the paragraph language/direction (the nested ltr span
	// overrides both).
	for _, sp := range blocks[0].Spans {
		if strings.TrimSpace(sp.Text) == "Hello" {
			if sp.Lang != "en" || sp.Direction != "ltr" {
				t.Fatalf("nested span dir/lang = %q/%q", sp.Direction, sp.Lang)
			}
		} else if sp.Lang != "ar" || sp.Direction != "rtl" {
			t.Fatalf("inherited span dir/lang = %q/%q (%q)", sp.Direction, sp.Lang, sp.Text)
		}
	}
}

func TestWritingModeAndPageProgressionDecision(t *testing.T) {
	cases := []struct {
		name      string
		bookDir   string
		writing   string
		direction string
		wantDir   string
	}{
		{"horizontal default ltr", "", "", "", "ltr"},
		{"explicit rtl", "rtl", "horizontal-tb", "", "rtl"},
		{"explicit ltr wins over vertical-rl", "ltr", "vertical-rl", "", "ltr"},
		{"vertical-rl defaults rtl", "", "vertical-rl", "", "rtl"},
		{"vertical-lr defaults ltr", "", "vertical-lr", "", "ltr"},
		{"direction rtl fallback", "", "horizontal-tb", "rtl", "rtl"},
	}
	s := &Session{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, writing, dir := s.presented(nil, nativePresentation{WritingMode: tc.writing, Direction: tc.direction}, tc.bookDir)
			if writing != tc.writing && !(tc.writing == "" && writing == "horizontal-tb") {
				t.Fatalf("writing mode = %q, want %q", writing, tc.writing)
			}
			if dir != tc.wantDir {
				t.Fatalf("page direction = %q, want %q", dir, tc.wantDir)
			}
		})
	}

	ctx := context.Background()
	lib, storage, id := imported(t, "epub", testutil.VerticalEPUB(t))
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.WritingMode != "vertical-rl" || page.PageDirection != "rtl" {
		t.Fatalf("vertical EPUB native page presentation = %q/%q", page.WritingMode, page.PageDirection)
	}
}

func TestLinearSpineSkipping(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", testutil.LinearSkipEPUB(t))
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Linear(0) != true || session.Linear(1) != false || session.Linear(2) != true || session.Linear(3) != true {
		t.Fatalf("linear flags: %v %v %v %v", session.Linear(0), session.Linear(1), session.Linear(2), session.Linear(3))
	}
	if next, ok := session.NextLinear(0, 1); !ok || next != 2 {
		t.Fatalf("NextLinear(0,+1) = %d,%v want 2,true", next, ok)
	}
	if prev, ok := session.NextLinear(2, -1); !ok || prev != 0 {
		t.Fatalf("NextLinear(2,-1) = %d,%v want 0,true", prev, ok)
	}
	if first, ok := session.FirstLinear(); !ok || first != 0 {
		t.Fatalf("FirstLinear = %d,%v", first, ok)
	}
	if last, ok := session.LastLinear(); !ok || last != 3 {
		t.Fatalf("LastLinear = %d,%v", last, ok)
	}
	// Non-linear chapter is still readable via direct Move (link/TOC target).
	if err := session.Move(ctx, 1); err != nil {
		t.Fatalf("Move to non-linear chapter: %v", err)
	}
	page, err := session.NativePage(1)
	if err != nil || !strings.Contains(page.Blocks[0].Text, "非线章节") {
		t.Fatalf("non-linear chapter page = %+v err=%v", page, err)
	}
}
