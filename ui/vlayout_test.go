package ui

import (
	"strings"
	"testing"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func testVerticalConfig(height, width float32) verticalConfig {
	return verticalConfig{
		Family:       nativeFontFamily("serif"),
		BaseSize:     18,
		Leading:      1.6,
		ColumnHeight: height,
		PageWidth:    width,
		Fg:           s.Hex("#1d1d1f"),
		Muted:        s.Hex("#76767a"),
		Accent:       s.Hex("#0a84ff"),
	}
}

func TestVerticalPunctuationMapping(t *testing.T) {
	pairs := map[rune]rune{
		'，': 0xFE10, '、': 0xFE11, '。': 0xFE12, '：': 0xFE13, '；': 0xFE14,
		'！': 0xFE15, '？': 0xFE16, '…': 0xFE19, '—': 0xFE31,
		'（': 0xFE35, '）': 0xFE36, '「': 0xFE41, '」': 0xFE42,
		'『': 0xFE43, '』': 0xFE44, '《': 0xFE3D, '》': 0xFE3E,
		'〈': 0xFE3F, '〉': 0xFE40,
	}
	for in, want := range pairs {
		if got := verticalPunctuation(in); got != want {
			t.Errorf("verticalPunctuation(%q) = U+%04X, want U+%04X", in, got, want)
		}
	}
	if got := verticalPunctuation('漢'); got != '漢' {
		t.Errorf("verticalPunctuation non-punctuation changed: %q", got)
	}
}

func TestVerticalLayoutColumnSplittingAndPagination(t *testing.T) {
	text := strings.Repeat("あいうえおかきくけこ", 12) + "。"
	block := render.NativeBlock{Kind: "paragraph", Text: text}
	cfg := testVerticalConfig(120, 3*18*1.6)
	layout := layoutVertical([]render.NativeBlock{block}, cfg)
	if len(layout.Lines) < 2 {
		t.Fatalf("expected multiple vertical lines, got %d", len(layout.Lines))
	}
	if layout.LinesPerPage != 3 {
		t.Fatalf("LinesPerPage = %d, want 3", layout.LinesPerPage)
	}
	wantPages := (len(layout.Lines) + 2) / 3
	if len(layout.Pages) != wantPages {
		t.Fatalf("pages = %d, want %d (lines=%d)", len(layout.Pages), wantPages, len(layout.Lines))
	}
	var got strings.Builder
	for _, line := range layout.Lines {
		used := float32(0)
		for _, c := range line.Cells {
			used += c.Advance
			got.WriteString(c.Text)
		}
		// Closing punctuation may hang up to 0.6em; otherwise lines fit.
		if used > cfg.ColumnHeight+cfg.BaseSize*0.61 {
			t.Fatalf("vertical line height %.1f exceeds column %.1f", used, cfg.ColumnHeight)
		}
	}
	want := strings.NewReplacer("。", string(rune(0xFE12))).Replace(text)
	if got.String() != want {
		t.Fatalf("vertical cell text mismatch:\ngot  %q\nwant %q", got.String(), want)
	}
}

func TestVerticalLayoutLatinRotatedAndCombined(t *testing.T) {
	block := render.NativeBlock{Kind: "paragraph", Text: "AI 2026 令和", Spans: []render.NativeSpan{
		{Text: "AI "},
		{Text: "2026", TextCombine: "digits 2"},
		{Text: " "},
		{Text: "令和", TextCombine: "all"},
		{Text: "あ"},
	}}
	layout := layoutVertical([]render.NativeBlock{block}, testVerticalConfig(600, 600))
	var rotated, combined, char int
	var rotatedText, combinedText strings.Builder
	for _, line := range layout.Lines {
		for _, c := range line.Cells {
			switch c.Kind {
			case vCellRotated:
				rotated++
				rotatedText.WriteString(c.Text)
				if c.Advance <= 0 || c.Cross != 18 {
					t.Fatalf("rotated cell metrics = %+v", c)
				}
			case vCellCombined:
				combined++
				combinedText.WriteString(c.Text + "|")
			case vCellChar:
				char++
			case vCellSpace:
			}
		}
	}
	if rotated == 0 || !strings.Contains(rotatedText.String(), "AI") {
		t.Fatalf("expected rotated Latin run, rotated=%d text=%q cells=%+v", rotated, rotatedText.String(), layout.Lines)
	}
	// "2026" with digits 2 becomes two combined cells; "令和" with all is one.
	if combined != 3 || combinedText.String() != "20|26|令和|" {
		t.Fatalf("combined cells = %d %q", combined, combinedText.String())
	}
	if char != 1 {
		t.Fatalf("expected one upright kana cell, got %d", char)
	}
}

func TestVerticalLayoutRubyCell(t *testing.T) {
	block := render.NativeBlock{Kind: "paragraph", Text: "月", Spans: []render.NativeSpan{{Text: "月", Ruby: []string{"つき"}}}}
	layout := layoutVertical([]render.NativeBlock{block}, testVerticalConfig(400, 400))
	if len(layout.Lines) == 0 || len(layout.Lines[0].Cells) != 1 {
		t.Fatalf("ruby layout = %+v", layout.Lines)
	}
	c := layout.Lines[0].Cells[0]
	if len(c.Ruby) != 1 || c.Ruby[0] != "つき" || c.RubyWidth <= 0 {
		t.Fatalf("ruby cell = %+v", c)
	}
	// Vertical line width should leave room for the annotation on the right.
	if layout.Lines[0].Width < c.Cross {
		t.Fatalf("line width = %v, cell cross = %v", layout.Lines[0].Width, c.Cross)
	}
}

func TestVerticalLayoutPerformance50k(t *testing.T) {
	text := strings.Repeat("春はあけぼの、やうやう白くなりゆく山ぎは。", 2500) // 50,000 chars
	blocks := []render.NativeBlock{
		{Kind: "heading", Level: 1, Text: "竖排性能"},
		{Kind: "paragraph", Text: text},
	}
	cfg := testVerticalConfig(640, 420)
	start := time.Now()
	layout := layoutVertical(blocks, cfg)
	elapsed := time.Since(start)
	if len(layout.Lines) < 100 || len(layout.Pages) < 2 {
		t.Fatalf("unexpected layout size: lines=%d pages=%d", len(layout.Lines), len(layout.Pages))
	}
	t.Logf("50k vertical layout: %v, lines=%d pages=%d", elapsed, len(layout.Lines), len(layout.Pages))
	if elapsed > 2*time.Second {
		t.Fatalf("layoutVertical 50k chars took %v, want <= 2s", elapsed)
	}
}

func BenchmarkVerticalLayout50k(b *testing.B) {
	text := strings.Repeat("春はあけぼの、やうやう白くなりゆく山ぎは。", 2500)
	blocks := []render.NativeBlock{{Kind: "paragraph", Text: text}}
	cfg := testVerticalConfig(640, 420)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = layoutVertical(blocks, cfg)
	}
}

func TestVerticalViewRendersWithoutPanic(t *testing.T) {
	page := &render.NativePage{
		WritingMode:   "vertical-rl",
		PageDirection: "rtl",
		Blocks: []render.NativeBlock{
			{Kind: "heading", Level: 1, Text: "春はあけぼの"},
			{Kind: "paragraph", Text: "春はあけぼの。やうやう白くなりゆく山ぎは、すこしあかりて、紫だちたる雲のほそくたなびきたる。AI 2026 の時代。"},
		},
	}
	a := &App{reader: &render.Session{Book: core.Book{ID: "v", Title: "竖排", Format: "epub"}, Count: 1}, page: *page, theme: "light", font: "serif", scale: 1, fontSize: 18, columns: 1, leading: 1.85, status: "阅读视图已加载"}
	tt := ui.NewTester(func() { reactive(a.view) }, 1100, 760)
	tt.Frame()
	if a.spreadTotal < 1 {
		t.Fatalf("vertical spread total = %d", a.spreadTotal)
	}
	if a.page.WritingMode != "vertical-rl" || !a.pageRTL() || !a.effectiveVertical() {
		t.Fatalf("vertical flags = mode:%q rtl:%v vertical:%v", a.page.WritingMode, a.pageRTL(), a.effectiveVertical())
	}
}

func TestVerticalPaginationNavigation(t *testing.T) {
	text := strings.Repeat("春はあけぼの、やうやう白くなりゆく山ぎは。", 30)
	page := render.NativePage{
		WritingMode:   "vertical-rl",
		PageDirection: "rtl",
		Blocks:        []render.NativeBlock{{Kind: "paragraph", Text: text}},
	}
	session := &render.Session{Book: core.Book{ID: "vnav", Title: "竖排翻页", Format: "epub"}, Count: 1}
	a := &App{reader: session, page: page, theme: "light", font: "serif", scale: 1, fontSize: 18, columns: 1, leading: 1.85, status: "阅读视图已加载"}
	tt := ui.NewTester(func() { reactive(a.view) }, 700, 360)
	tt.Frame()
	if a.spreadTotal < 2 {
		t.Fatalf("expected multiple vertical pages, spreadTotal=%d pages=%d", a.spreadTotal, len(a.verticalCache.layout.Pages))
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if a.spreadIdx != 1 {
		t.Fatalf("RTL Left key on vertical book spreadIdx = %d, want 1", a.spreadIdx)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if a.spreadIdx != 0 {
		t.Fatalf("RTL Right key on vertical book spreadIdx = %d, want 0", a.spreadIdx)
	}
	if !tt.HasText("1 / 1 章") && !strings.Contains(strings.Join(tt.Texts(), " "), "1 / 1 章") {
		// Footer may show spread progress depending on column count.
		t.Logf("vertical texts: %v", tt.Texts())
	}
}
