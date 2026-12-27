package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/formats/epub"
	"emberquire/internal/render"
	esync "emberquire/internal/sync"
	"emberquire/internal/testutil"
	"github.com/egoist/mygo/ui"
)

func saveTestPNG(t *testing.T, dir, name string, tt *ui.Tester) {
	t.Helper()
	if dir == "" {
		return
	}
	img := tt.Image()
	if img == nil {
		t.Fatalf("nil image for %s", name)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func sampleLibraryApp(t *testing.T) *App {
	t.Helper()
	bitmap, err := ui.DecodeBitmap(testutil.CoverPNG)
	if err != nil {
		t.Fatal(err)
	}
	books := []core.Book{
		{ID: "b1", Title: "设计心理学", Author: "唐纳德·诺曼", Format: "epub", Path: "b1.epub", Cover: "covers/b1.png"},
		{ID: "b2", Title: "深入理解计算机系统", Author: "Randal E. Bryant", Format: "pdf", Path: "b2.pdf"},
		{ID: "b3", Title: "百年孤独", Author: "加西亚·马尔克斯", Format: "epub", Path: "b3.epub"},
		{ID: "b4", Title: "沙丘", Author: "弗兰克·赫伯特", Format: "mobi", Path: ""},
		{ID: "b5", Title: "人类简史", Author: "尤瓦尔·赫拉利", Format: "txt", Path: "b5.txt"},
		{ID: "b6", Title: "代码简洁之道", Author: "Robert C. Martin", Format: "epub", Path: "b6.epub"},
	}
	return &App{
		books:       books,
		covers:      map[string]ui.ImageSource{"b1": bitmap},
		shelves:     []core.Shelf{{ID: "s1", Name: "经典文学"}, {ID: "s2", Name: "技术书单"}},
		shelfByBook: map[string]string{"b1": "s2", "b2": "s2", "b3": "s1", "b4": "s1"},
		progressBy:  map[string]float64{"b1": 0.42, "b2": 0.18, "b3": 1.0, "b5": 0.65},
		progressAt:  map[string]int64{"b1": 200, "b2": 100, "b3": 50, "b5": 150},
		tagNames:    []string{"设计", "系统", "科幻"},
		tagsBy:      map[string][]string{"b1": {"设计"}, "b2": {"系统"}, "b4": {"科幻"}},
		account:     "reader@emberquire.app",
		lastSync:    "12-21 00:25",
		uploadBooks: true,
	}
}

func sampleReaderApp(theme, panel string, settingsOpen bool) *App {
	session := &render.Session{
		Book:  core.Book{ID: "b1", Title: "设计心理学", Author: "唐纳德·诺曼", Format: "epub"},
		Count: 12,
		TOC: []epub.TOCEntry{
			{Label: "第一章 日用品中的心理学", Index: 0},
			{Label: "示能与意符", Index: 1, Depth: 1},
			{Label: "概念模型", Index: 2, Depth: 1},
			{Label: "第二章 日常操作心理学", Index: 3},
			{Label: "行动的七个阶段", Index: 4, Depth: 1},
		},
	}
	return &App{
		reader:       session,
		theme:        theme,
		font:         "serif",
		scale:        1.0,
		leading:      1.85,
		panel:        panel,
		settingsOpen: settingsOpen,
		status:       "阅读视图已加载",
		page: render.NativePage{
			Blocks: []render.NativeBlock{
				{Kind: "heading", Level: 1, Text: "第一章 日用品中的心理学"},
				{Kind: "paragraph", Text: "好的设计实际上比糟糕的设计更难被注意到，部分原因在于好的设计契合了我们的需求，从而让我们在不知不觉中完成工作。"},
				{Kind: "quote", Text: "每当你在开门时推错了方向，或是找不到开关时，问题往往不在于你，而在于设计本身。"},
				{Kind: "paragraph", Text: "优秀的产品设计依托两个核心特征：可发现性（Discoverability）和可理解性（Understanding）。可发现性回答的是“现在能做什么”，可理解性回答的是“该怎样使用它”。"},
				{Kind: "heading", Level: 2, Text: "示能与意符"},
				{Kind: "list", Text: "示能（Affordance）是物体属性与行动主体能力之间的关系。"},
				{Kind: "list", Text: "意符（Signifier）则向使用者传达恰当的行动发生位置。"},
			},
		},
		marks: []core.Bookmark{
			{ID: "m1", BookID: "b1", Label: "第 1 章 · 示能定义", Locator: core.Locator{SpineIndex: 0}},
			{ID: "m2", BookID: "b1", Label: "第 3 章 · 概念模型", Locator: core.Locator{SpineIndex: 2}},
		},
		notes: []core.Annotation{
			{ID: "n1", BookID: "b1", Color: "yellow", Note: "好的设计应该是隐形的，不打扰用户达成目标。"},
			{ID: "n2", BookID: "b1", Color: "blue", Source: "ai", Note: "本章围绕可发现性、意符与概念模型展开，强调人因视角。"},
		},
		chat: []core.Message{
			{ID: "c1", Role: "user", Content: "示能和意符有什么本质区别？"},
			{ID: "c2", Role: "assistant", Content: "示能是物体与人之间真实存在的互动可能性；意符则是用来提示这些可能性的信号或标记。", Citations: []core.Citation{{ChunkID: "1", Title: "示能与意符"}}},
		},
	}
}

func TestVisualViews(t *testing.T) {
	outDir := os.Getenv("EMBERQUIRE_VISUAL_DIR")
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	// Library Light & Dark
	for _, tc := range []struct {
		name string
		dark bool
	}{{"library-light.png", false}, {"library-dark.png", true}} {
		a := sampleLibraryApp(t)
		tt := ui.NewTester(func() { reactive(a.view) }, 1180, 760)
		tt.SetScale(2)
		tt.SetDark(tc.dark)
		tt.Frame()
		if !tt.HasText("设计心理学") || !tt.HasText("百年孤独") {
			t.Fatalf("%s missing books: %v", tc.name, tt.Texts())
		}
		saveTestPNG(t, outDir, tc.name, tt)
	}

	// Empty library
	empty := &App{}
	tt := ui.NewTester(func() { reactive(empty.view) }, 1180, 760)
	tt.SetScale(2)
	tt.Frame()
	saveTestPNG(t, outDir, "library-empty.png", tt)

	// Reader Light (with TOC + Aa popover)
	rLight := sampleReaderApp("light", "toc", true)
	tt = ui.NewTester(func() { reactive(rLight.view) }, 1180, 760)
	tt.SetScale(2)
	tt.Frame()
	if !tt.HasText("第一章 日用品中的心理学") {
		t.Fatalf("reader light missing heading: %v", tt.Texts())
	}
	saveTestPNG(t, outDir, "reader-light-aa.png", tt)

	// Reader Sepia (with AI drawer)
	rSepia := sampleReaderApp("sepia", "ai", false)
	tt = ui.NewTester(func() { reactive(rSepia.view) }, 1180, 760)
	tt.SetScale(2)
	tt.Frame()
	saveTestPNG(t, outDir, "reader-sepia-ai.png", tt)

	// Reader Dark (focused reading)
	rDark := sampleReaderApp("dark", "", false)
	tt = ui.NewTester(func() { reactive(rDark.view) }, 1180, 760)
	tt.SetScale(2)
	tt.SetDark(true)
	tt.Frame()
	saveTestPNG(t, outDir, "reader-dark.png", tt)

	// Reader Notes drawer
	rNotes := sampleReaderApp("light", "notes", false)
	tt = ui.NewTester(func() { reactive(rNotes.view) }, 1180, 760)
	tt.SetScale(2)
	tt.Frame()
	saveTestPNG(t, outDir, "reader-notes.png", tt)

	// Account & Settings Light & Dark
	for _, tc := range []struct {
		name string
		dark bool
	}{{"account-light.png", false}, {"account-dark.png", true}} {
		acct := sampleLibraryApp(t)
		acct.screen = "account"
		acct.syncServer = "https://sync.emberquire.app/v1"
		acct.e2eeChecked = true
		acct.e2eeEnabled = true
		acct.syncKey = &esync.Key{}
		acct.aiBase = "https://api.openai.com/v1"
		acct.aiModel = "gpt-4o-mini"
		acct.devices = []esync.Device{
			{ID: "d1", Name: "MacBook Pro", Platform: "darwin", LastSeenAt: 1766246400000, Current: true},
			{ID: "d2", Name: "iPhone 16 Pro", Platform: "ios", LastSeenAt: 1766200000000, Current: false},
		}
		tt := ui.NewTester(func() { reactive(acct.view) }, 1180, 760)
		tt.SetScale(2)
		tt.SetDark(tc.dark)
		tt.Frame()
		if !tt.HasText("设置与同步") || !tt.HasText("MacBook Pro") {
			t.Fatalf("%s missing settings content: %v", tc.name, tt.Texts())
		}
		saveTestPNG(t, outDir, tc.name, tt)
	}

	// Custom MyGo Confirm Dialog Light & Dark
	for _, tc := range []struct {
		name string
		dark bool
	}{{"dialog-light.png", false}, {"dialog-dark.png", true}} {
		dlgApp := sampleLibraryApp(t)
		dlgApp.deleteBook(core.Book{ID: "b4", Title: "Maple Tree Algorithm Notes", Format: "md"})
		tt := ui.NewTester(func() { reactive(dlgApp.view) }, 1180, 760)
		tt.SetScale(2)
		tt.SetDark(tc.dark)
		tt.Frame()
		if !tt.HasText("删除《Maple Tree Algorithm Notes》？") {
			t.Fatalf("%s missing dialog title: %v", tc.name, tt.Texts())
		}
		saveTestPNG(t, outDir, tc.name, tt)
	}

	// English UI visual verification renders
	enLib := sampleLibraryApp(t)
	tt = ui.NewTester(func() { reactive(enLib.view) }, 1180, 760)
	tt.SetScale(2)
	tt.SetLocale("en")
	tt.Frame()
	saveTestPNG(t, outDir, "library-en.png", tt)

	enReader := sampleReaderApp("light", "toc", true)
	tt = ui.NewTester(func() { reactive(enReader.view) }, 1180, 760)
	tt.SetScale(2)
	tt.SetLocale("en")
	tt.Frame()
	saveTestPNG(t, outDir, "reader-en.png", tt)

	enAcct := sampleLibraryApp(t)
	enAcct.screen = "account"
	enAcct.syncServer = "https://sync.emberquire.app/v1"
	enAcct.e2eeChecked = true
	enAcct.e2eeEnabled = true
	enAcct.syncKey = &esync.Key{}
	enAcct.aiBase = "https://api.openai.com/v1"
	enAcct.aiModel = "gpt-4o-mini"
	enAcct.appAccent = "ember"
	enAcct.devices = []esync.Device{
		{ID: "d1", Name: "MacBook Pro", Platform: "darwin", LastSeenAt: 1766246400000, Current: true},
		{ID: "d2", Name: "iPhone 16 Pro", Platform: "ios", LastSeenAt: 1766200000000, Current: false},
	}
	tt = ui.NewTester(func() { reactive(enAcct.view) }, 1180, 760)
	tt.SetScale(2)
	tt.SetLocale("en")
	tt.Frame()
	saveTestPNG(t, outDir, "account-en.png", tt)

	// Rich EPUB rendering (centered multi-line heading, SVG ornament, 2em indent, diagram PNG + caption)
	ornamentSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 180 90" width="160" height="80" fill="none" stroke="#333333" stroke-width="1.2"><polygon points="20,76 70,22 145,28 115,62"/><circle cx="132" cy="30" r="24" stroke="#777777" stroke-width="0.9"/><circle cx="20" cy="76" r="4" fill="#1d1d1f"/><circle cx="145" cy="28" r="3.5" fill="#1d1d1f"/></svg>`)
	diagramSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 380 120" width="380" height="120" fill="none" stroke="#222222" stroke-width="1.3"><path d="M20,30 L85,30 Q105,30 105,50 Q105,70 85,70 L20,70"/><path d="M20,30 Q35,50 20,70"/><line x1="105" y1="50" x2="210" y2="50"/><path d="M210,35 L250,35 Q275,35 275,55 Q275,75 250,75 L210,75 Z"/><line x1="275" y1="55" x2="345" y2="55"/><polyline points="120,95 190,95 190,65 210,65"/></svg>`)
	for _, tc := range []struct {
		name  string
		theme string
		dark  bool
	}{
		{"reader-rich-epub.png", "light", false},
		{"reader-rich-epub-dark.png", "dark", true},
	} {
		session := &render.Session{
			Book:  core.Book{ID: "algo", Title: "终极算法", Format: "epub"},
			Count: 6,
		}
		richApp := &App{
			reader: session,
			theme:  tc.theme,
			font:   "serif",
			scale:  1.0,
			status: "阅读视图已加载",
		}
		richApp.setNativePage(&render.NativePage{
			Blocks: []render.NativeBlock{
				{Kind: "heading", Level: 1, Align: "center", Text: "第一章\n机器学习革命", Spans: []render.NativeSpan{{Text: "第一章\n机器学习革命"}}},
				{Kind: "image", Align: "center", IsSVG: true, SVG: ornamentSVG, HasAlpha: true, Alt: "章节插图"},
				{Kind: "paragraph", Indent: 2, Text: "我们生活在算法的时代。一两代人以前，提到“算法”这个词，可能多数人会脑中一片空白。如今，文明社会的每个角落都存在算法，日常生活的每分每秒也都和算法有关。", Spans: []render.NativeSpan{
					{Text: "我们生活在"}, {Text: "算法", Bold: true}, {Text: "的时代。一两代人以前，提到“算法”这个词，可能多数人会脑中一片空白。如今，文明社会的每个角落都存在算法，日常生活的每分每秒也都和算法有关。"},
				}},
				{Kind: "paragraph", Indent: 2, Text: "算法就是一系列指令，告诉计算机该做什么。利用不同的符号来代替且、或、非运算，简单的算法就可以用图表来表示，如图1-1所示。", Spans: []render.NativeSpan{
					{Text: "算法就是一系列指令，告诉计算机该做什么。利用不同的符号来代替"}, {Text: "“且”“或”“非”", Italic: true}, {Text: "运算，简单的算法就可以用图表来表示，如图1-1所示。"},
				}},
				{Kind: "image", Align: "center", IsSVG: true, SVG: diagramSVG, HasAlpha: true, Alt: "逻辑门图"},
				{Kind: "caption", Align: "center", Text: "图1-1"},
			},
		})
		tt = ui.NewTester(func() { reactive(richApp.view) }, 1180, 760)
		tt.SetScale(2)
		tt.SetDark(tc.dark)
		tt.Frame()
		saveTestPNG(t, outDir, tc.name, tt)
	}

	// 2-page & 3-page reflowable book spreads
	for _, tc := range []struct {
		name    string
		w, h    int
		columns int
		theme   string
		dark    bool
	}{
		{"reader-spread-2p.png", 1280, 780, 2, "light", false},
		{"reader-spread-3p.png", 1380, 780, 3, "sepia", false},
	} {
		session := &render.Session{
			Book:  core.Book{ID: "algo", Title: "终极算法", Format: "epub"},
			Count: 6,
		}
		spreadApp := &App{
			reader:  session,
			theme:   tc.theme,
			font:    "serif",
			scale:   1.0,
			columns: tc.columns,
			status:  "阅读视图已加载",
		}
		spreadApp.setNativePage(&render.NativePage{Blocks: longSampleChapter()})
		tt = ui.NewTester(func() { reactive(spreadApp.view) }, float32(tc.w), float32(tc.h))
		tt.SetScale(2)
		tt.SetDark(tc.dark)
		tt.Frame()
		saveTestPNG(t, outDir, tc.name, tt)
	}

	// 2-page PDF bitmap spread
	pdfSpreadSession := &render.Session{
		Book:  core.Book{ID: "pdf-spread", Title: "深入理解计算机系统", Format: "pdf"},
		Count: 12,
	}
	pdfSpreadApp := &App{
		reader:  pdfSpreadSession,
		theme:   "light",
		scale:   1.0,
		columns: 2,
		status:  "阅读视图已加载",
	}
	pdfSpreadApp.setNativePages([]*render.NativePage{
		testBitmapPage(color.RGBA{R: 247, G: 244, B: 238, A: 255}),
		testBitmapPage(color.RGBA{R: 242, G: 246, B: 250, A: 255}),
	}, 0)
	tt = ui.NewTester(func() { reactive(pdfSpreadApp.view) }, 1280, 780)
	tt.SetScale(2)
	tt.Frame()
	saveTestPNG(t, outDir, "reader-pdf-2p.png", tt)

	// Raster EPUB ornament + diagram crisp Retina scaling check
	ornamentPNG := image.NewNRGBA(image.Rect(0, 0, 320, 140))
	for y := 0; y < 140; y++ {
		for x := 0; x < 320; x++ {
			if y == 68 || y == 70 || (x > 100 && x < 220 && (y == 30 || y == 110)) || ((x == 100 || x == 220) && y >= 30 && y <= 110) {
				ornamentPNG.SetNRGBA(x, y, color.NRGBA{R: 30, G: 30, B: 34, A: 255})
			}
		}
	}
	rasterApp := &App{
		reader: &render.Session{
			Book:  core.Book{ID: "raster", Title: "终极算法", Format: "epub"},
			Count: 6,
		},
		theme:   "light",
		font:    "serif",
		scale:   1.0,
		columns: 2,
		status:  "阅读视图已加载",
	}
	rasterBlocks := append([]render.NativeBlock{
		{Kind: "heading", Level: 1, Align: "center", Text: "第一章\n机器学习革命", Spans: []render.NativeSpan{{Text: "第一章\n机器学习革命"}}},
		{Kind: "image", Align: "center", Image: ornamentPNG, HasAlpha: true, Alt: "PNG插图"},
	}, longSampleChapter()[2:]...)
	rasterApp.setNativePage(&render.NativePage{Blocks: rasterBlocks})
	tt = ui.NewTester(func() { reactive(rasterApp.view) }, 1280, 780)
	tt.SetScale(2)
	tt.Frame()
	saveTestPNG(t, outDir, "reader-spread-raster.png", tt)
}
