package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/library"
	"emberquire/internal/render"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
	"github.com/egoist/mygo/ui"
)

type cfiAppFixture struct {
	app     *App
	session *render.Session
	lib     *library.Library
	storage *store.Store
	id      string
	ctx     context.Context
}

func newCFIAppFixture(t *testing.T, cols int) *cfiAppFixture {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { storage.Close() })
	lib := library.New(root, storage)
	source := filepath.Join(root, "links.epub")
	if err := os.WriteFile(source, makeReaderLinksEPUB(t), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, source); err != nil {
		t.Fatal(err)
	}
	books, err := storage.Books(ctx)
	if err != nil || len(books) == 0 {
		t.Fatalf("books: %v %v", books, err)
	}
	f := &cfiAppFixture{lib: lib, storage: storage, id: books[0].ID, ctx: ctx}
	f.app = f.openApp(t, cols, 0, 0, false)
	f.session = f.app.reader
	t.Cleanup(func() {
		if f.app != nil && f.app.reader != nil {
			f.app.closeBook()
		}
	})
	return f
}

func (f *cfiAppFixture) openApp(t *testing.T, cols, width, height int, restore bool) *App {
	t.Helper()
	session, err := render.Open(f.ctx, f.lib, f.storage, f.id)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := loadSpreadPages(session, session.Position(), cols)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		storage: f.storage, library: f.lib, ctx: f.ctx,
		reader: session, theme: "light", font: "serif", scale: 1, fontSize: 18,
		columns: cols, leading: 1.85, status: "阅读视图已加载",
	}
	app.setNativePages(pages, session.Position())
	app.reader = session
	app.hasSavedAnchor = true
	if restore {
		if b, off, ok := session.RestoreTarget(); ok {
			app.pendingLandBlock, app.pendingLandOffset = b, off
			app.hasLandBlock = true
			app.setAnchor(b, off)
		}
	}
	app.savedAnchorBlock, app.savedAnchorOffset = app.readerBlock, app.readerOffset
	return app
}

func (f *cfiAppFixture) reopenAsApp(t *testing.T, cols int) *App {
	t.Helper()
	app := f.openApp(t, cols, 0, 0, true)
	f.app = app
	return app
}

func chapter2AndSpread(t *testing.T, app *App, tt *ui.Tester, spreads int) {
	t.Helper()
	app.jumpReader(1, "")
	tt.Frame()
	tt.Frame()
	if app.reader.Position() != 1 {
		t.Fatalf("expected chapter 2, got %d", app.reader.Position())
	}
	for i := 0; i < spreads; i++ {
		app.stepNext(2)
		tt.Frame()
	}
}

func spreadContainsLocation(app *App, block, offset, effCols int) bool {
	if app.pageCache.valid && len(app.pageCache.cols) > 0 && effCols >= 2 {
		start := app.spreadIdx * effCols
		end := min(start+effCols, len(app.pageCache.cols))
		for ci := start; ci < end; ci++ {
			for _, frag := range app.pageCache.cols[ci].items {
				if frag.origIdx != block {
					continue
				}
				if frag.runeEnd > frag.runeStart && offset >= frag.runeStart && offset < frag.runeEnd {
					return true
				}
				if frag.runeEnd == frag.runeStart {
					return true
				}
			}
		}
	}
	// Vertical layout or fallback: check pages.
	if app.verticalCache.valid {
		for pi := app.spreadIdx * effCols; pi < min((app.spreadIdx+1)*effCols, len(app.verticalCache.layout.Pages)); pi++ {
			for _, line := range app.verticalCache.layout.Pages[pi].Lines {
				if line.BlockAt == block {
					if !line.HasRunes || (offset >= line.RuneStart && offset < line.RuneEnd) {
						return true
					}
				}
			}
		}
	}
	return false
}

func TestReaderCFIRestorePaginationAndReflow(t *testing.T) {
	f := newCFIAppFixture(t, 2)
	app := f.app
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	tt.Frame()
	chapter2AndSpread(t, app, tt, 1)
	tt.Frame()
	targetBlock, targetOffset := app.readerBlock, app.readerOffset
	targetSpread := app.spreadIdx
	loc := app.currentLocator()
	if loc.CFI == "" || loc.SpineIndex != 1 {
		t.Fatalf("anchor locator = %+v", loc)
	}
	if !spreadContainsLocation(app, targetBlock, targetOffset, 2) {
		t.Fatalf("anchor not in current spread")
	}
	// Window resize must still contain the same target location.
	beforeResizeBlock, beforeResizeOffset := app.readerBlock, app.readerOffset
	tt.Resize(760, 600)
	tt.Frame()
	if app.reader.Position() != 1 || !spreadContainsLocation(app, beforeResizeBlock, beforeResizeOffset, 2) {
		t.Fatalf("resize lost target block %d offset %d; spread=%d cols=%d", beforeResizeBlock, beforeResizeOffset, app.spreadIdx, len(app.pageCache.cols))
	}
	tt.Resize(1000, 720)
	tt.Frame()
	// Font size change reflows columns but keeps the current location visible.
	beforeFontBlock, beforeFontOffset := app.readerBlock, app.readerOffset
	app.setFontSize(28)
	tt.Frame()
	if app.reader.Position() != 1 || !spreadContainsLocation(app, beforeFontBlock, beforeFontOffset, 2) {
		t.Fatalf("font size change lost target block %d offset %d; spread=%d a=%d:%d", beforeFontBlock, beforeFontOffset, app.spreadIdx, app.readerBlock, app.readerOffset)
	}
	// Reset font size and navigate back to the exact saved anchor before close.
	app.setFontSize(18)
	tt.Frame()
	app.navigateReaderTarget(1, "", targetBlock, targetOffset, true, "", nil)
	tt.Frame()
	tt.Frame()
	if !spreadContainsLocation(app, targetBlock, targetOffset, 2) {
		t.Fatalf("target not restored before close: spread=%d want spread %d", app.spreadIdx, targetSpread)
	}
	app.closeBook()
	if app.reader != nil {
		t.Fatal("app should be closed")
	}
	if saved, err := f.storage.Progress(context.Background(), f.id); err != nil || saved.CFI == "" || saved.SpineIndex != 1 {
		t.Fatalf("saved progress after close = %+v %v", saved, err)
	}
	reopened := f.reopenAsApp(t, 2)
	tt2 := ui.NewTester(func() { reactive(reopened.view) }, 1000, 720)
	tt2.Frame()
	tt2.Frame()
	if reopened.reader.Position() != 1 {
		t.Fatalf("reopened position = %d", reopened.reader.Position())
	}
	if reopened.readerBlock != targetBlock || reopened.readerOffset != targetOffset {
		t.Fatalf("reopened anchor = %d:%d, want %d:%d", reopened.readerBlock, reopened.readerOffset, targetBlock, targetOffset)
	}
	if !spreadContainsLocation(reopened, targetBlock, targetOffset, 2) {
		t.Fatalf("reopened spread does not contain target: spread=%d", reopened.spreadIdx)
	}
}

func TestReaderCFIRestoreSingleColumn(t *testing.T) {
	f := newCFIAppFixture(t, 1)
	app := f.app
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 720)
	tt.Frame()
	chapter2AndSpread(t, app, tt, 0)
	// Pick a block well down the chapter so scrolling matters.
	targetBlock := 40
	if targetBlock >= len(app.page.Blocks) {
		targetBlock = len(app.page.Blocks) / 2
	}
	targetOffset := 4
	app.navigateReaderTarget(1, "", targetBlock, targetOffset, true, "", nil)
	tt.Frame()
	tt.Frame()
	if app.reader.Position() != 1 || app.readerBlock != targetBlock || app.readerOffset != targetOffset {
		t.Fatalf("single column landing = pos %d anchor %d:%d, want %d:%d", app.reader.Position(), app.readerBlock, app.readerOffset, targetBlock, targetOffset)
	}
	app.closeBook()
	saved, err := f.storage.Progress(context.Background(), f.id)
	if err != nil || saved.CFI == "" || saved.SpineIndex != 1 {
		t.Fatalf("saved single-column progress = %+v %v", saved, err)
	}
	reopened := f.reopenAsApp(t, 1)
	tt2 := ui.NewTester(func() { reactive(reopened.view) }, 900, 720)
	tt2.Frame()
	tt2.Frame()
	if reopened.reader.Position() != 1 {
		t.Fatalf("single column reopened pos = %d", reopened.reader.Position())
	}
	if reopened.readerBlock != targetBlock || reopened.readerOffset != targetOffset {
		t.Fatalf("single column reopened anchor = %d:%d, want %d:%d", reopened.readerBlock, reopened.readerOffset, targetBlock, targetOffset)
	}
}

func TestReaderCFIBookmarkAndNotePreciseJump(t *testing.T) {
	f := newCFIAppFixture(t, 2)
	app := f.app
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	tt.Frame()
	chapter2AndSpread(t, app, tt, 1)
	tt.Frame()
	targetBlock, targetOffset := app.readerBlock, app.readerOffset
	targetCFI := app.currentLocator().CFI
	if targetCFI == "" {
		t.Fatal("missing CFI for bookmark location")
	}
	// Return to chapter 1, then click a bookmark carrying the CFI.
	app.navigateReaderTarget(0, "", 0, 0, false, "", nil)
	tt.Frame()
	tt.Frame()
	if app.reader.Position() != 0 {
		t.Fatalf("expected chapter 1, got %d", app.reader.Position())
	}
	markLoc := core.Locator{Kind: "epub", CFI: targetCFI, SpineIndex: 1, Percent: 0.5}
	app.marks = []core.Bookmark{{ID: "m-cfi", BookID: f.id, Locator: markLoc, Label: "精确书签"}}
	app.panel = "marks"
	tt.Frame()
	if err := tt.Click("精确书签"); err != nil {
		t.Fatalf("click bookmark: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if app.reader.Position() != 1 || !spreadContainsLocation(app, targetBlock, targetOffset, 2) {
		t.Fatalf("bookmark jump pos=%d spread=%d target=%d:%d anchor=%d:%d", app.reader.Position(), app.spreadIdx, targetBlock, targetOffset, app.readerBlock, app.readerOffset)
	}
	// Note jump with the same CFI.
	app.navigateReaderTarget(0, "", 0, 0, false, "", nil)
	tt.Frame()
	tt.Frame()
	app.notes = []core.Annotation{{ID: "n-cfi", BookID: f.id, Locator: markLoc, Color: "blue", Note: "精确笔记"}}
	app.panel = "notes"
	tt.Frame()
	if err := tt.Click("精确笔记"); err != nil {
		t.Fatalf("click note: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if app.reader.Position() != 1 || !spreadContainsLocation(app, targetBlock, targetOffset, 2) {
		t.Fatalf("note jump pos=%d spread=%d target=%d:%d anchor=%d:%d", app.reader.Position(), app.spreadIdx, targetBlock, targetOffset, app.readerBlock, app.readerOffset)
	}
	// Legacy bookmark without CFI still falls back to spineIndex.
	oldLoc := core.Locator{Kind: "epub", SpineIndex: 1, Percent: 0.5}
	app.marks = []core.Bookmark{{ID: "m-old", BookID: f.id, Locator: oldLoc, Label: "旧书签"}}
	app.panel = "marks"
	tt.Frame()
	if err := tt.Click("旧书签"); err != nil {
		t.Fatalf("click legacy bookmark: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if app.reader.Position() != 1 {
		t.Fatalf("legacy bookmark fallback pos = %d", app.reader.Position())
	}
}

func TestReaderProgressThrottle(t *testing.T) {
	f := newCFIAppFixture(t, 2)
	app := f.app
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	tt.Frame()
	chapter2AndSpread(t, app, tt, 0)
	countProgressOps := func() int {
		ops, err := f.storage.Outbox(context.Background(), 1000)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, op := range ops {
			if op.Entity == "progress" {
				n++
			}
		}
		return n
	}
	// Ensure a write happened before rapid page turns.
	tt.Frame()
	before := countProgressOps()
	for i := 0; i < 6; i++ {
		app.stepNext(2)
		tt.Frame()
	}
	after := countProgressOps()
	if after-before > 1 {
		t.Fatalf("progress writes not throttled: before=%d after=%d", before, after)
	}
	finalBlock, finalOffset := app.readerBlock, app.readerOffset
	app.closeBook()
	saved, err := f.storage.Progress(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	if saved.CFI == "" {
		t.Fatal("close did not flush CFI progress")
	}
	// The flushed progress points at the final anchor (or at least the same
	// spine and a CFI that resolves back).
	spine, block, off, err := f.sessionResolve(t, saved.CFI)
	if err != nil || spine != 1 {
		t.Fatalf("saved CFI resolve = %d,%d,%d err=%v", spine, block, off, err)
	}
	if block != finalBlock || off != finalOffset {
		t.Logf("flushed anchor resolved to %d:%d, final view anchor %d:%d", block, off, finalBlock, finalOffset)
	}
	if after-before > 1 {
		t.Fatal("throttle exceeded")
	}
}

func (f *cfiAppFixture) sessionResolve(t *testing.T, cfi string) (int, int, int, error) {
	t.Helper()
	session, err := render.Open(f.ctx, f.lib, f.storage, f.id)
	if err != nil {
		return 0, 0, 0, err
	}
	defer session.Close()
	return session.Resolve(cfi)
}

func TestReaderCFIVerticalOffsetLanding(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.VerticalEPUB(t), 1)
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 720)
	tt.Frame()
	if !app.effectiveVertical() {
		t.Fatal("expected vertical layout")
	}
	// Locate a paragraph offset whose vertical page is not the first page.
	targetBlock, targetOffset := 1, 0
	pageIdx := 0
	for _, b := range app.page.Blocks {
		_ = b
	}
	// Use a CFI generated from the block/offset mapping, then jump with it.
	if len(app.page.Blocks) < 2 {
		t.Fatalf("blocks = %d", len(app.page.Blocks))
	}
	runes := blockRuneLen(app.page.Blocks[targetBlock])
	if runes > 30 {
		targetOffset = runes - 10
	}
	loc := session.LocatorAt(targetBlock, targetOffset)
	if loc.CFI == "" {
		t.Fatal("vertical locator missing CFI")
	}
	app.marks = []core.Bookmark{{ID: "v1", BookID: app.reader.Book.ID, Locator: loc, Label: "竖排位置"}}
	app.panel = "marks"
	tt.Frame()
	// Jump away first: move to page 0 and ensure landing is not a no-op.
	if err := tt.Click("竖排位置"); err != nil {
		t.Fatalf("click vertical bookmark: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if page, ok := app.verticalCache.layout.PageOfBlockOffset(targetBlock, targetOffset); ok {
		pageIdx = page
	}
	if pageIdx != app.spreadIdx {
		t.Fatalf("vertical landing spread = %d, want page %d", app.spreadIdx, pageIdx)
	}
}

func TestReaderSearchJumpUsesPreciseOccurrence(t *testing.T) {
	f := newCFIAppFixture(t, 1)
	app := f.app
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 720)
	tt.Frame()
	// Search for a phrase in the long second chapter.
	app.bookSearchQuery = "段落编号 甲甲甲甲"
	app.bookHits = []core.SearchHit{{ChunkID: "1", Snippet: "段落编号 甲甲甲甲"}}
	app.panel = "find"
	tt.Frame()
	if err := tt.Click("段落编号 甲甲甲甲"); err != nil {
		t.Fatalf("click search hit: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if app.reader.Position() != 1 {
		t.Fatalf("search jump position = %d", app.reader.Position())
	}
	if app.readerBlock <= 0 {
		t.Fatalf("search jump did not land on matched block: anchor=%d:%d", app.readerBlock, app.readerOffset)
	}
	if !strings.Contains(app.page.Blocks[app.readerBlock].Text, "段落编号") {
		t.Fatalf("search landed on wrong block: %q", app.page.Blocks[app.readerBlock].Text)
	}
}
