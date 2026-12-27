package ui

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"strings"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func longSampleChapter() []render.NativeBlock {
	ornamentSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 180 90" width="160" height="80" fill="none" stroke="#333333" stroke-width="1.2"><polygon points="20,76 70,22 145,28 115,62"/><circle cx="132" cy="30" r="24" stroke="#777777" stroke-width="0.9"/><circle cx="20" cy="76" r="4" fill="#1d1d1f"/><circle cx="145" cy="28" r="3.5" fill="#1d1d1f"/></svg>`)
	diagramSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 380 120" width="380" height="120" fill="none" stroke="#222222" stroke-width="1.3"><path d="M20,30 L85,30 Q105,30 105,50 Q105,70 85,70 L20,70"/><path d="M20,30 Q35,50 20,70"/><line x1="105" y1="50" x2="210" y2="50"/><path d="M210,35 L250,35 Q275,35 275,55 Q275,75 250,75 L210,75 Z"/><line x1="275" y1="55" x2="345" y2="55"/><polyline points="120,95 190,95 190,65 210,65"/></svg>`)

	return []render.NativeBlock{
		{Kind: "heading", Level: 1, Align: "center", Text: "第一章\n机器学习革命", Spans: []render.NativeSpan{{Text: "第一章\n机器学习革命"}}},
		{Kind: "image", Align: "center", IsSVG: true, SVG: ornamentSVG, HasAlpha: true, Alt: "章节插图"},
		{
			Kind:   "paragraph",
			Indent: 2,
			Text:   "我们生活在算法的时代。一两代人以前，提到“算法”这个词，可能多数人会脑中一片空白。当今，文明社会的每个角落都存在算法，日常生活的每分每秒也都和算法有关。算法不仅存在于你的手机或笔记本电脑，还存在于你的汽车、房子、家电以及玩具当中。当人们进出银行时，银行系统就是由各种算法交织而成的庞大集合体。算法安排航班，也驾驶飞机。算法能经营工厂、进行交易、运输货物、处理现金收益，还能保存记录。如果所有算法都突然停止运转，那么就是人类的世界末日。",
			Spans: []render.NativeSpan{
				{Text: "我们生活在"},
				{Text: "算法的时代", Bold: true},
				{Text: "。一两代人以前，提到“算法”这个词，可能多数人会脑中一片空白。当今，文明社会的每个角落都存在算法，日常生活的每分每秒也都和算法有关。算法不仅存在于你的手机或笔记本电脑，还存在于你的汽车、房子、家电以及玩具当中。当人们进出银行时，银行系统就是由各种算法交织而成的庞大集合体。算法安排航班，也驾驶飞机。算法能经营工厂、进行交易、运输货物、处理现金收益，还能保存记录。如果所有算法都突然停止运转，那么就是人类的世界末日。"},
			},
		},
		{
			Kind:   "paragraph",
			Indent: 2,
			Text:   "算法就是一系列指令，告诉计算机该做什么。计算机是由几十亿个微小开关（称为晶体管）组成的，而算法能在一秒内打开并关闭这些开关几十亿次。最简单的算法是触动开关。一个晶体管的状态就是一个比特信息：如果开关打开，信息就是1；如果开关关闭，信息就是0。第二简单的算法是：把两个比特结合起来。克劳德·香农以“信息论之父”而为人所知，他第一个意识到晶体管的活动就是在运算，因为晶体管开了又关，是对其他晶体管的回应。如果A晶体管只有在B和C晶体管都打开时才打开，那么这时它就是在做小型的逻辑运算。利用不同的符号来代替“且”“或”“非”运算，简单的算法就可以用图表来表示，例如发烧可由感冒或者疟疾引起，那么你应该用泰诺来治疗发烧和头疼，如图1-1所示。",
			Spans: []render.NativeSpan{
				{Text: "算法就是一系列指令，告诉计算机该做什么。计算机是由几十亿个微小开关（称为晶体管）组成的，而算法能在一秒内打开并关闭这些开关几十亿次。最简单的算法是触动开关。一个晶体管的状态就是一个比特信息：如果开关打开，信息就是1；如果开关关闭，信息就是0。第二简单的算法是：把两个比特结合起来。克劳德·香农以“信息论之父”而为人所知，他第一个意识到晶体管的活动就是在运算，因为晶体管开了又关，是对其他晶体管的回应。如果A晶体管只有在B和C晶体管都打开时才打开，那么这时它就是在做小型的逻辑运算。利用不同的符号来代替"},
				{Text: "“且”“或”“非”", Italic: true},
				{Text: "运算，简单的算法就可以用图表来表示，例如发烧可由感冒或者疟疾引起，那么你应该用泰诺来治疗发烧和头疼，如图1-1所示。"},
			},
		},
		{Kind: "image", Align: "center", IsSVG: true, SVG: diagramSVG, HasAlpha: true, Alt: "逻辑门图"},
		{Kind: "caption", Align: "center", Text: "图1-1"},
		{
			Kind:   "paragraph",
			Indent: 2,
			Text:   "通过结合许多这样的逻辑运算，我们可以进行极其复杂的逻辑推理。人们往往认为计算机只和数字有关，其实并非如此，它完全关乎逻辑。数字和算术都是由逻辑构成的，而计算机的所有其他部分也是如此。想把两个数相加？可以由晶体管的组合体来完成。想赢得《危险边缘》智力比赛？也可以由晶体管的组合体来完成，当然，这个组合体庞大得多。",
		},
		{
			Kind:   "paragraph",
			Indent: 2,
			Text:   "即便如此，为了做不同的事而制造新的计算机代价过于昂贵。当然，现代计算机是各种晶体管的大集合，能做许多不同的事，这取决于哪些晶体管被激活。米开朗琪罗说过，他所做的一切，就是从大理石石块中看出雕像，然后将多余的石头刻掉，直到雕像的形状显现出来。同样，算法排除计算机中多余的晶体管，直到出现想要的功能，无论是客机的自动驾驶仪，还是皮克斯的新电影，原理都是这样。",
		},
		{
			Kind: "quote",
			Text: "每当一个看似复杂的问题被分解为简单的局部规则时，算法便悄然诞生。",
		},
		{
			Kind: "list",
			Text: "可计算性：任何明确的规则步骤都可以由足够简单的机器逐步执行。",
		},
		{
			Kind: "list",
			Text: "通用性：同一台硬件只需切换指令，就能模拟完全不同的信息处理过程。",
		},
		{
			Kind:   "paragraph",
			Indent: 2,
			Text:   "一种算法不仅是简单的一套指令，这些指令必须精确且不能模糊，这样计算机才能够执行。例如，食谱并不算一种算法，因为食谱没有明确说明“盐少许”究竟是多少克，也没有定义“炒至微黄”的具体颜色阈值。而在计算机科学中，每一步判断都必须给出无歧义的边界条件与终止条件，只有这样，成千上万条微小的运算才能在毫秒间可靠地汇聚为智能行为。",
		},
		{
			Kind:   "paragraph",
			Indent: 2,
			Text:   "机器学习之所以与众不同，在于它不再要求人类亲手写出每一条精确规则，而是让计算机从数据中自行归纳出这些规则。你不需要告诉算法“猫有两只尖耳朵和胡须”，只需给它展示足够多的照片，它便会在高维空间中逐渐雕琢出判别边界。算法在撰写更多算法，这正是信息时代最深刻的一次范式跃迁。",
		},
	}
}

func testBitmapPage(fill color.RGBA) *render.NativePage {
	img := image.NewRGBA(image.Rect(0, 0, 420, 560))
	for y := 0; y < 560; y++ {
		for x := 0; x < 420; x++ {
			if x < 18 || x >= 402 || y < 18 || y >= 542 {
				img.SetRGBA(x, y, color.RGBA{R: 250, G: 250, B: 248, A: 255})
			} else if y%32 < 3 && x > 44 && x < 376 {
				img.SetRGBA(x, y, color.RGBA{R: 120, G: 125, B: 135, A: 255})
			} else {
				img.SetRGBA(x, y, fill)
			}
		}
	}
	return &render.NativePage{Image: img}
}

func TestEffectiveColumnsResponsive(t *testing.T) {
	cases := []struct {
		req  int
		w    float32
		want int
	}{
		{0, 1200, 1},
		{1, 1200, 1},
		{2, 500, 1},
		{2, 720, 2},
		{2, 1100, 2},
		{3, 500, 1},
		{3, 720, 2},
		{3, 959, 2},
		{3, 960, 3},
		{3, 1280, 3},
		{5, 1280, 3},
	}
	for _, tc := range cases {
		if got := effectiveColumns(tc.req, tc.w); got != tc.want {
			t.Fatalf("effectiveColumns(%d, %.0f) = %d, want %d", tc.req, tc.w, got, tc.want)
		}
	}
}

func TestPaginateReflowableSplitIntegrity(t *testing.T) {
	blocks := longSampleChapter()
	blockImgs := map[int]ui.ImageSource{}
	for i, b := range blocks {
		if b.Kind == "image" && len(b.SVG) > 0 {
			if src, err := ui.ParseSVG(b.SVG); err == nil {
				blockImgs[i] = src
			}
		}
	}

	cols := paginateBlocks(blocks, blockImgs, 380, 520, 17.5, nativeFontFamily("serif"), 1.88, style.Hex("#1d1d1f"), style.Hex("#0a84ff"), false)
	if len(cols) < 2 {
		t.Fatalf("expected >= 2 columns for long chapter, got %d", len(cols))
	}

	stripNL := func(s string) string {
		s = strings.ReplaceAll(s, "\n", "")
		return s
	}

	var want strings.Builder
	for _, b := range blocks {
		if b.Kind == "image" || b.Kind == "divider" || b.Kind == "table" {
			continue
		}
		want.WriteString(stripNL(b.Text))
	}

	var got strings.Builder
	sawCont := false
	for _, col := range cols {
		for _, frag := range col.items {
			if frag.block.Kind == "image" || frag.block.Kind == "divider" || frag.block.Kind == "table" {
				continue
			}
			if frag.cont {
				sawCont = true
				if needsFirstLineIndent(frag.block) {
					t.Fatalf("continuation fragment must not re-indent: %q", frag.block.Text)
				}
			}
			got.WriteString(stripNL(frag.block.Text))
		}
	}

	if got.String() != want.String() {
		t.Fatalf("paginated text mismatch:\ngot  len=%d %q\nwant len=%d %q", got.Len(), got.String(), want.Len(), want.String())
	}
	if !sawCont {
		t.Log("note: chapter split cleanly at block boundaries without requiring mid-paragraph split at 380x520")
	}
}

func TestReaderMultiPageNavigation(t *testing.T) {
	// EPUB Aa popover displays layout selector in Chinese and English.
	session := &render.Session{
		Book:  core.Book{ID: "algo", Title: "终极算法", Format: "epub"},
		Count: 6,
	}
	a := &App{
		reader:       session,
		theme:        "light",
		font:         "serif",
		scale:        1.0,
		columns:      1,
		settingsOpen: true,
	}
	a.setNativePage(&render.NativePage{Blocks: longSampleChapter()})

	tt := ui.NewTester(func() { reactive(a.view) }, 1280, 780)
	for _, want := range []string{"页面布局", "单页", "双页", "三页", "1 / 6 章"} {
		if !tt.HasText(want) {
			t.Fatalf("EPUB reader missing %q in %v", want, tt.Texts())
		}
	}

	// Switch to 2-page spread.
	if err := tt.Click("双页"); err != nil {
		t.Fatalf("click 双页 failed: %v", err)
	}
	tt.Frame()
	if a.columns != 2 {
		t.Fatalf("expected columns=2 after clicking cols-2, got %d", a.columns)
	}
	if a.spreadTotal < 2 {
		t.Fatalf("expected spreadTotal >= 2 on long chapter, got %d", a.spreadTotal)
	}
	if !tt.HasText("1 / 6 章 · 1/") && !strings.Contains(strings.Join(tt.Texts(), " "), "1 / 6 章 · 1/") {
		t.Fatalf("expected spread indicator in bottom bar, got %v", tt.Texts())
	}

	// Step next spread within chapter.
	a.stepNext(2)
	tt.Frame()
	if a.spreadIdx != 1 {
		t.Fatalf("expected spreadIdx=1 after stepNext, got %d", a.spreadIdx)
	}

	// Step back to spread 0.
	a.stepPrev(2)
	tt.Frame()
	if a.spreadIdx != 0 {
		t.Fatalf("expected spreadIdx=0 after stepPrev, got %d", a.spreadIdx)
	}

	// Switch to English locale and verify Aa layout labels.
	tt.SetLocale("en")
	tt.Frame()
	for _, want := range []string{"Page Layout", "1 Page", "2 Pages", "3 Pages"} {
		if !tt.HasText(want) {
			t.Fatalf("EN reader missing %q in %v", want, tt.Texts())
		}
	}

	// PDF Aa popover ALSO shows layout selector and renders 2-page spread range.
	pdfSession := &render.Session{
		Book:  core.Book{ID: "pdf1", Title: "Sample PDF", Format: "pdf"},
		Count: 10,
	}
	pdfApp := &App{
		reader:       pdfSession,
		theme:        "light",
		scale:        1.0,
		columns:      2,
		settingsOpen: true,
	}
	pdfApp.setNativePages([]*render.NativePage{
		testBitmapPage(color.RGBA{R: 245, G: 242, B: 235, A: 255}),
		testBitmapPage(color.RGBA{R: 238, G: 243, B: 248, A: 255}),
	}, 0)
	pdfTT := ui.NewTester(func() { reactive(pdfApp.view) }, 1280, 780)
	pdfTT.Frame()
	for _, want := range []string{"页面布局", "单页", "双页", "三页", "缩放", "100%", "1–2 / 10 页"} {
		if !pdfTT.HasText(want) {
			t.Fatalf("PDF 2-page reader missing %q in %v", want, pdfTT.Texts())
		}
	}
}

func TestResolveImageDrawSize(t *testing.T) {
	raster := image.NewRGBA(image.Rect(0, 0, 400, 200))
	bmp := ui.NewBitmap(raster)
	svg, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="160" height="80" viewBox="0 0 160 80"><rect width="160" height="80"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	approx := func(got, want float32) bool {
		return math.Abs(float64(got-want)) < 0.5
	}

	// Natural Retina density on macOS halves raw bitmap pixels to crisp 1:1 physical pixels.
	wantNatW := float32(400)
	if runtime.GOOS == "darwin" {
		wantNatW = 200
	}
	w, h := resolveImageDrawSize(render.NativeBlock{Kind: "image"}, bmp, 600, 500, 18)
	if !approx(w, wantNatW) || !approx(h, wantNatW/2) {
		t.Fatalf("natural raster size = %.1fx%.1f, want %.1fx%.1f", w, h, wantNatW, wantNatW/2)
	}

	// Generic width: 100% on raster must NOT upscale beyond natural Retina size.
	w, h = resolveImageDrawSize(render.NativeBlock{Kind: "image", WidthPct: 100}, bmp, 600, 500, 18)
	if !approx(w, wantNatW) || !approx(h, wantNatW/2) {
		t.Fatalf("generic 100%% raster = %.1fx%.1f, want %.1fx%.1f", w, h, wantNatW, wantNatW/2)
	}

	// Explicit width: 35% scales proportionally to column width (capped at rawW).
	w, h = resolveImageDrawSize(render.NativeBlock{Kind: "image", WidthPct: 35}, bmp, 500, 500, 18)
	if !approx(w, 175) || !approx(h, 87.5) {
		t.Fatalf("width 35%% = %.1fx%.1f, want 175x87.5", w, h)
	}

	// Explicit width: 180px.
	w, h = resolveImageDrawSize(render.NativeBlock{Kind: "image", WidthPx: 180}, bmp, 500, 500, 18)
	if !approx(w, 180) || !approx(h, 90) {
		t.Fatalf("width 180px = %.1fx%.1f, want 180x90", w, h)
	}

	// max-height clamping preserves aspect ratio.
	w, h = resolveImageDrawSize(render.NativeBlock{Kind: "image", WidthPx: 300, MaxHeightPx: 100}, bmp, 500, 500, 18)
	if !approx(w, 200) || !approx(h, 100) {
		t.Fatalf("maxHeight 100 = %.1fx%.1f, want 200x100", w, h)
	}

	// Vector SVG always keeps logical DIP size (density=1).
	w, h = resolveImageDrawSize(render.NativeBlock{Kind: "image", IsSVG: true}, svg, 500, 500, 18)
	if !approx(w, 160) || !approx(h, 80) {
		t.Fatalf("svg natural = %.1fx%.1f, want 160x80", w, h)
	}
}

func TestCustomFontSize(t *testing.T) {
	session := &render.Session{
		Book:  core.Book{ID: "algo", Title: "终极算法", Format: "epub"},
		Count: 6,
	}
	a := &App{
		reader:       session,
		theme:        "light",
		font:         "serif",
		fontSize:     18,
		scale:        1.0,
		columns:      2,
		settingsOpen: true,
	}
	a.setNativePage(&render.NativePage{Blocks: longSampleChapter()})

	tt := ui.NewTester(func() { reactive(a.view) }, 1280, 780)
	if !tt.HasText("18 px") {
		t.Fatalf("expected '18 px' in Aa popover, got %v", tt.Texts())
	}
	if tt.HasText("100%") {
		t.Fatalf("reflowable Aa popover should show pixel size, not percentage: %v", tt.Texts())
	}

	if err := tt.Click("A+"); err != nil {
		t.Fatalf("click A+ failed: %v", err)
	}
	tt.Frame()
	if a.resolvedFontSize() != 19 || !tt.HasText("19 px") {
		t.Fatalf("expected fontSize 19 after A+, got %.1f texts=%v", a.resolvedFontSize(), tt.Texts())
	}

	a.setFontSize(24)
	tt.Frame()
	if a.resolvedFontSize() != 24 || !tt.HasText("24 px") {
		t.Fatalf("expected fontSize 24, got %.1f texts=%v", a.resolvedFontSize(), tt.Texts())
	}

	a.setFontSize(6)
	if a.resolvedFontSize() != 12 {
		t.Fatalf("expected lower clamp 12, got %.1f", a.resolvedFontSize())
	}
	a.setFontSize(60)
	if a.resolvedFontSize() != 36 {
		t.Fatalf("expected upper clamp 36, got %.1f", a.resolvedFontSize())
	}
}
