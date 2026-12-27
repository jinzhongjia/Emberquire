package ui

import (
	"context"
	"math"
	"strings"
	"testing"

	"emberquire/internal/render"
	"emberquire/internal/testutil"
	"github.com/egoist/mygo/ui"
)

func fixedMetaTable(defs ...fixedPageMeta) func(int) (fixedPageMeta, bool) {
	return func(index int) (fixedPageMeta, bool) {
		if index < 0 || index >= len(defs) {
			return fixedPageMeta{}, false
		}
		return defs[index], true
	}
}

func TestFixedUsesSpread(t *testing.T) {
	cases := []struct {
		spread    string
		landscape bool
		want      bool
	}{
		{"none", true, false},
		{"none", false, false},
		{"landscape", true, true},
		{"landscape", false, false},
		{"portrait", true, false},
		{"portrait", false, true},
		{"both", true, true},
		{"both", false, true},
		{"auto", true, true},
		{"auto", false, false},
		{"", true, true},
		{"", false, false},
		{"AUTO", true, true},
	}
	for _, tc := range cases {
		if got := fixedUsesSpread(tc.spread, tc.landscape); got != tc.want {
			t.Fatalf("fixedUsesSpread(%q, landscape=%v) = %v, want %v", tc.spread, tc.landscape, got, tc.want)
		}
	}
}

func TestFixedPairPlanTable(t *testing.T) {
	page := func(marker, spread string) fixedPageMeta {
		return fixedPageMeta{Fixed: true, PageSpread: marker, Spread: spread}
	}
	type want struct {
		left, right, center, count int
	}
	cases := []struct {
		name      string
		pages     []fixedPageMeta
		start     int
		rtl       bool
		landscape bool
		want      want
	}{
		{
			name:  "ltr first page right stays alone leaving left blank",
			pages: []fixedPageMeta{page("right", "both"), page("left", "both")},
			start: 0, rtl: false, landscape: true,
			want: want{-1, 0, -1, 1},
		},
		{
			name:  "ltr unmarked pair left then right",
			pages: []fixedPageMeta{page("", "both"), page("", "both")},
			start: 0, rtl: false, landscape: true,
			want: want{0, 1, -1, 2},
		},
		{
			name:  "ltr left/right markers pair",
			pages: []fixedPageMeta{page("left", "both"), page("right", "both")},
			start: 0, rtl: false, landscape: true,
			want: want{0, 1, -1, 2},
		},
		{
			name:  "ltr left/left conflict makes single on left",
			pages: []fixedPageMeta{page("left", "both"), page("left", "both")},
			start: 0, rtl: false, landscape: true,
			want: want{0, -1, -1, 1},
		},
		{
			name:  "ltr next center breaks pair and centers first",
			pages: []fixedPageMeta{page("", "both"), page("center", "both"), page("", "both")},
			start: 0, rtl: false, landscape: true,
			want: want{-1, -1, 0, 1},
		},
		{
			name:  "center page is single centered",
			pages: []fixedPageMeta{page("center", "both"), page("left", "both")},
			start: 0, rtl: false, landscape: true,
			want: want{-1, -1, 0, 1},
		},
		{
			name:  "spread none is single",
			pages: []fixedPageMeta{page("left", "none"), page("right", "none")},
			start: 0, rtl: false, landscape: true,
			want: want{-1, -1, 0, 1},
		},
		{
			name:  "spread landscape pairs in landscape",
			pages: []fixedPageMeta{page("", "landscape"), page("", "landscape")},
			start: 0, rtl: false, landscape: true,
			want: want{0, 1, -1, 2},
		},
		{
			name:  "spread landscape single in portrait",
			pages: []fixedPageMeta{page("", "landscape"), page("", "landscape")},
			start: 0, rtl: false, landscape: false,
			want: want{-1, -1, 0, 1},
		},
		{
			name:  "spread portrait pairs in portrait",
			pages: []fixedPageMeta{page("", "portrait"), page("", "portrait")},
			start: 0, rtl: false, landscape: false,
			want: want{0, 1, -1, 2},
		},
		{
			name:  "spread portrait single in landscape",
			pages: []fixedPageMeta{page("", "portrait"), page("", "portrait")},
			start: 0, rtl: false, landscape: true,
			want: want{-1, -1, 0, 1},
		},
		{
			name:  "spread auto landscape pairs",
			pages: []fixedPageMeta{page("", "auto"), page("", "auto")},
			start: 0, rtl: false, landscape: true,
			want: want{0, 1, -1, 2},
		},
		{
			name:  "spread auto portrait single",
			pages: []fixedPageMeta{page("", "auto"), page("", "auto")},
			start: 0, rtl: false, landscape: false,
			want: want{-1, -1, 0, 1},
		},
		{
			name:  "rtl pair places first page on right",
			pages: []fixedPageMeta{page("right", "both"), page("left", "both")},
			start: 0, rtl: true, landscape: true,
			want: want{1, 0, -1, 2},
		},
		{
			name:  "rtl unmarked pair first page right",
			pages: []fixedPageMeta{page("", "both"), page("", "both")},
			start: 0, rtl: true, landscape: true,
			want: want{1, 0, -1, 2},
		},
		{
			name:  "rtl first page left stays alone leaving right blank",
			pages: []fixedPageMeta{page("left", "both"), page("right", "both")},
			start: 0, rtl: true, landscape: true,
			want: want{0, -1, -1, 1},
		},
		{
			name:  "rtl right marker single stays on right",
			pages: []fixedPageMeta{page("right", "both"), page("right", "both")},
			start: 0, rtl: true, landscape: true,
			want: want{-1, 0, -1, 1},
		},
		{
			name:  "next reflowable page breaks spread",
			pages: []fixedPageMeta{page("", "both"), {Fixed: false}},
			start: 0, rtl: false, landscape: true,
			want: want{-1, -1, 0, 1},
		},
		{
			name:  "last page has no partner",
			pages: []fixedPageMeta{page("", "both")},
			start: 0, rtl: false, landscape: true,
			want: want{-1, -1, 0, 1},
		},
		{
			name:  "start from later index pairs forward",
			pages: []fixedPageMeta{page("right", "both"), page("left", "both"), page("right", "both"), page("left", "both")},
			start: 2, rtl: true, landscape: true,
			want: want{3, 2, -1, 2},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := fixedPairPlan(tc.start, fixedMetaTable(tc.pages...), tc.rtl, tc.landscape)
			if got.Left != tc.want.left || got.Right != tc.want.right || got.Center != tc.want.center || got.Count != tc.want.count {
				t.Fatalf("plan = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestFixedFitScaleCalculations(t *testing.T) {
	closeEnough := func(a, b float32) bool { return math.Abs(float64(a-b)) < 0.001 }
	// Fit page: min(availW/pageW, availH/pageH).
	if got := fixedPageScale("page", 1000, 700, 800, 700); !closeEnough(got, 0.8) {
		t.Fatalf("fit page scale = %v, want 0.8", got)
	}
	if got := fixedPageScale("page", 600, 900, 1200, 600); !closeEnough(got, 600.0/900.0) {
		t.Fatalf("fit page height-limited scale = %v, want %v", got, 600.0/900.0)
	}
	// Fit width ignores height.
	if got := fixedPageScale("width", 1000, 2000, 800, 500); !closeEnough(got, 0.8) {
		t.Fatalf("fit width scale = %v, want 0.8", got)
	}
	// Single slot inside a two-page spread layout.
	if got := fixedSlotScale("page", 600, 900, 400, 600); !closeEnough(got, 2.0/3.0) {
		t.Fatalf("slot fit page scale = %v, want 2/3", got)
	}
	if got := fixedSlotScale("width", 600, 900, 400, 600); !closeEnough(got, 2.0/3.0) {
		t.Fatalf("slot fit width scale = %v, want 2/3", got)
	}
	// Common spread scale for two equal pages.
	if got := fixedSpreadScale("page", []float32{600, 600}, []float32{900, 900}, 1200, 700, 16); !closeEnough(got, min((1200.0-16.0)/2.0/600.0, 700.0/900.0)) {
		t.Fatalf("spread fit page scale = %v", got)
	}
	if got := fixedSpreadScale("width", []float32{600, 600}, []float32{900, 900}, 1200, 300, 16); !closeEnough(got, (1200.0-16.0)/1200.0) {
		t.Fatalf("spread fit width scale = %v, want %v", got, (1200.0-16.0)/1200.0)
	}
	if got := fixedSpreadScale("page", []float32{1000}, []float32{700}, 800, 700, 16); !closeEnough(got, 0.8) {
		t.Fatalf("single spread scale = %v, want 0.8", got)
	}
}

func TestFixedComicSpreadPagingWithTester(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.ComicFXLEPUB(t), 1)
	pages, err := loadSpreadPages(session, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 {
		t.Fatalf("loadSpreadPages loaded %d pages, want 2 spread candidates", len(pages))
	}
	app.setNativePages(pages, 0)
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	tt.Frame()
	if app.page.Fixed == nil || app.page.Fixed.Width != 600 || app.page.Fixed.Height != 900 {
		t.Fatalf("fixed page = %+v", app.page.Fixed)
	}
	if app.fixedPlan.Count != 2 || app.fixedPlan.Right != 0 || app.fixedPlan.Left != 1 {
		t.Fatalf("initial RTL spread plan = %+v, want right=0 left=1 count=2", app.fixedPlan)
	}
	if len(app.fixedPages) != 2 {
		t.Fatalf("fixed page models = %d, want 2", len(app.fixedPages))
	}
	// RTL progression: Left key advances, by spread (0,1 -> 2,3).
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if session.Position() != 2 {
		t.Fatalf("after Left key position = %d, want 2 (advance whole spread)", session.Position())
	}
	if app.fixedPlan.Count != 2 || app.fixedPlan.Right != 2 || app.fixedPlan.Left != 3 {
		t.Fatalf("second spread plan = %+v, want right=2 left=3", app.fixedPlan)
	}
	// Next spread is the page-spread-center page 4, which is single.
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if session.Position() != 4 {
		t.Fatalf("after second Left key position = %d, want 4", session.Position())
	}
	if app.fixedPlan.Count != 1 || app.fixedPlan.Center != 4 {
		t.Fatalf("center page plan = %+v, want center=4 single", app.fixedPlan)
	}
	// Left tap zone also advances in RTL, to the final single page 5.
	tt.ClickAt(ui.Point{X: 12, Y: 300})
	tt.Frame()
	tt.Frame()
	if session.Position() != 5 {
		t.Fatalf("left tap zone position = %d, want 5", session.Position())
	}
	// Right key (previous) returns to center page 4, then previous spread 2/3.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if session.Position() != 4 {
		t.Fatalf("Right key from 5 = %d, want 4", session.Position())
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if session.Position() != 2 {
		t.Fatalf("Right key from 4 = %d, want previous spread start 2", session.Position())
	}
}

func TestFixedGeneralPageRendersAndToggleFit(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.PictureBookFXLEPUB(t), 1)
	app.settingsOpen = true
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.Frame()
	if session.Position() != 0 || app.page.Fixed == nil {
		t.Fatalf("initial page fixed=%+v pos=%d", app.page.Fixed, session.Position())
	}
	for _, want := range []string{"月光下的绘本", "固定版式的绘本页面", "适应页面", "适应宽度"} {
		if !tt.HasText(want) && !containsTextContaining(tt.Texts(), want) {
			t.Fatalf("missing %q in texts %v", want, tt.Texts())
		}
	}
	if app.fixedPlan.Center != 0 || app.fixedPlan.Count != 1 {
		t.Fatalf("picture book spread=none plan = %+v, want centered single", app.fixedPlan)
	}
	if err := tt.Click("适应宽度"); err != nil {
		t.Fatalf("click fit width: %v", err)
	}
	tt.Frame()
	if app.fixedFitMode() != "width" {
		t.Fatalf("fixedFit = %q, want width", app.fixedFitMode())
	}
	if got, err := app.storage.Setting(context.Background(), "reader.fixed_fit"); err != nil || got != "width" {
		t.Fatalf("persisted reader.fixed_fit = %q err=%v", got, err)
	}
	ops, err := app.storage.Outbox(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	synced := false
	for _, op := range ops {
		if op.Entity == "setting" && op.EntityID == "reader.fixed_fit" {
			synced = true
			if !strings.Contains(string(op.Payload), `"width"`) {
				t.Fatalf("outbox fixed_fit payload = %s", op.Payload)
			}
		}
	}
	if !synced {
		t.Fatalf("reader.fixed_fit was not enqueued for sync: %+v", ops)
	}
	// Single-page navigation advances one spine item and switches to page 2.
	app.settingsOpen = false
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if session.Position() != 1 {
		t.Fatalf("after Right key position = %d, want 1", session.Position())
	}
	if app.page.Fixed == nil || app.page.Fixed.Width != 800 || app.page.Fixed.Height != 600 {
		t.Fatalf("page 2 fixed = %+v", app.page.Fixed)
	}
}

func TestFixedFitAppliesRemoteSyncedSetting(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.PictureBookFXLEPUB(t), 1)
	pages, err := loadSpreadPages(session, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	app.setNativePages(pages, 0)
	if app.fixedFitMode() != "page" {
		t.Fatalf("initial fixed fit = %q, want page", app.fixedFitMode())
	}
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.Frame()
	if app.page.Fixed == nil {
		t.Fatal("open book should be a fixed-layout page")
	}
	applyRemoteSetting(t, app, "reader.fixed_fit", "width", 1)
	app.applySyncedStyle()
	if app.fixedFitMode() != "width" {
		t.Fatalf("after remote fixed_fit=width mode = %q, want width", app.fixedFitMode())
	}
	if got, err := app.storage.Setting(context.Background(), "reader.fixed_fit"); err != nil || got != "width" {
		t.Fatalf("stored remote reader.fixed_fit = %q err=%v", got, err)
	}
	tt.Frame()
	if app.page.Fixed == nil {
		t.Fatalf("fixed page lost after remote fit change: %+v", app.page.Fixed)
	}
	if !containsTextContaining(tt.Texts(), "月光下的绘本") {
		t.Fatalf("fixed page content missing after remote fit change: %v", tt.Texts())
	}
	applyRemoteSetting(t, app, "reader.fixed_fit", "page", 2)
	app.applySyncedStyle()
	if app.fixedFitMode() != "page" {
		t.Fatalf("after remote fixed_fit=page mode = %q, want page", app.fixedFitMode())
	}
	tt.Frame()
}

func TestFixedMixedChaptersSwitchModes(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.MixedFXLEPUB(t), 1)
	pages, err := loadSpreadPages(session, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	app.setNativePages(pages, 0)
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	tt.Frame()
	if app.page.Fixed == nil || !containsTextContaining(tt.Texts(), "固定第一页") {
		t.Fatalf("first fixed page missing: fixed=%+v texts=%v", app.page.Fixed, tt.Texts())
	}
	if app.fixedPlan.Count != 1 {
		t.Fatalf("fixed chapter plan = %+v, want single (spread none)", app.fixedPlan)
	}
	// Next chapter is reflowable: switching happens at the chapter boundary.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if session.Position() != 1 {
		t.Fatalf("position after first step = %d, want 1", session.Position())
	}
	if app.page.Fixed != nil || !containsTextContaining(tt.Texts(), "流式章节") {
		t.Fatalf("second chapter should be reflowable: fixed=%+v texts=%v", app.page.Fixed, tt.Texts())
	}
	if app.fixedPlan.Count != 0 || len(app.fixedPages) != 0 {
		t.Fatalf("reflowable chapter kept fixed state: plan=%+v models=%d", app.fixedPlan, len(app.fixedPages))
	}
	// Third chapter is fixed again.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if session.Position() != 2 {
		t.Fatalf("position after second step = %d, want 2", session.Position())
	}
	if app.page.Fixed == nil || !containsTextContaining(tt.Texts(), "固定第三页") {
		t.Fatalf("third fixed chapter missing: fixed=%+v texts=%v", app.page.Fixed, tt.Texts())
	}
	if app.fixedPlan.Count != 1 {
		t.Fatalf("third chapter fixed plan = %+v", app.fixedPlan)
	}
	// Going back lands on reflowable chapter 1, then fixed chapter 0.
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if session.Position() != 1 || app.page.Fixed != nil {
		t.Fatalf("back to reflowable failed: pos=%d fixed=%+v", session.Position(), app.page.Fixed)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if session.Position() != 0 || app.page.Fixed == nil {
		t.Fatalf("back to fixed failed: pos=%d fixed=%+v", session.Position(), app.page.Fixed)
	}
}

func TestFixedNavigationInternalLinkAndTOC(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.PictureBookFXLEPUB(t), 1)
	pages, err := loadSpreadPages(session, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	app.setNativePages(pages, 0)
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.Frame()
	if !containsTextContaining(tt.Texts(), "翻到第二页") {
		t.Fatalf("internal link missing: %v", tt.Texts())
	}
	if err := tt.Click("翻到第二页"); err != nil {
		t.Fatalf("click internal link: %v", err)
	}
	tt.Frame()
	if session.Position() != 1 {
		t.Fatalf("internal link position = %d, want 1", session.Position())
	}
	if app.page.Fixed == nil || app.page.Fixed.Width != 800 || app.page.Fixed.Height != 600 {
		t.Fatalf("linked fixed page = %+v", app.page.Fixed)
	}
	if !containsTextContaining(tt.Texts(), "第二页标题") {
		t.Fatalf("second fixed page content missing: %v", tt.Texts())
	}
	// TOC jump back to the first fixed page.
	app.panel = "toc"
	tt.Frame()
	if err := tt.Click("第一页"); err != nil {
		t.Fatalf("click TOC entry: %v", err)
	}
	tt.Frame()
	if session.Position() != 0 {
		t.Fatalf("TOC jump position = %d, want 0", session.Position())
	}
	if !containsTextContaining(tt.Texts(), "月光下的绘本") {
		t.Fatalf("first fixed page not restored after TOC jump: %v", tt.Texts())
	}
}

func TestFixedSVGPageParsedForRendering(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.SVGFXLEPUB(t), 1)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Fixed == nil || !page.Fixed.SVG {
		t.Fatalf("SVG fixed layout missing: %+v", page.Fixed)
	}
	app.setNativePages([]*render.NativePage{page}, 0)
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 700)
	tt.Frame()
	if app.page.Fixed == nil || !app.page.Fixed.SVG {
		t.Fatalf("app page lost SVG fixed metadata: %+v", app.page.Fixed)
	}
	if len(app.fixedPages) != 1 || app.fixedPages[0].blockImages[0] == nil {
		t.Fatalf("SVG block image source not bound: %+v", app.fixedPages)
	}
}

func containsTextContaining(texts []string, sub string) bool {
	for _, s := range texts {
		if len(s) >= len(sub) {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
		}
	}
	return false
}
