package render

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"emberquire/internal/epubcfi"
	"emberquire/internal/library"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
)

func makeCFIEPUB(t *testing.T, body string) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
 <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
  <dc:identifier id="id">urn:uuid:render-cfi</dc:identifier>
  <dc:title>精确位置</dc:title>
  <dc:language>zh-CN</dc:language>
 </metadata>
 <manifest><item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/></manifest>
 <spine><itemref id="ref1" idref="c1"/></spine>
</package>`
	chapter := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body>` + body + `</body></html>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OPS/content.opf":        opf,
		"OPS/ch1.xhtml":          chapter,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func openCFISession(t *testing.T, data []byte) *Session {
	t.Helper()
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", data)
	_ = storage
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func TestNativeBlockCFIAndResolveRoundTrip(t *testing.T) {
	body := `<h1 id="h">标题</h1>
<p id="p1">第一段<strong>重点</strong>结尾😀。</p>
<ul><li>列表项一</li><li>列表项二</li></ul>
<aside epub:type="footnote" id="fn"><p>脚注内容不应进入正文。</p></aside>
<p id="p2">第二段。</p>`
	session := openCFISession(t, makeCFIEPUB(t, body))
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Blocks) < 5 {
		t.Fatalf("blocks = %+v", page.Blocks)
	}
	for i, b := range page.Blocks {
		if strings.Contains(b.Text, "脚注内容") {
			t.Fatalf("footnote aside leaked into block %d: %q", i, b.Text)
		}
		if b.CFI == "" || !strings.HasPrefix(b.CFI, "epubcfi(/6/2") {
			t.Fatalf("block %d CFI = %q", i, b.CFI)
		}
		if !strings.Contains(b.CFI, "!") {
			t.Fatalf("text block %d CFI lacks indirection: %q", i, b.CFI)
		}
	}
	// Round-trip every rune offset of a rich paragraph, including the emoji
	// surrogate pair and offsets across inline element boundaries.
	for bi, b := range page.Blocks {
		if b.Kind == "paragraph" && strings.HasPrefix(b.Text, "第一段") {
			runes := utf8.RuneCountInString(b.Text)
			for off := 0; off < runes; off++ {
				loc := session.LocatorAt(bi, off)
				if loc.CFI == "" || loc.SpineIndex != 0 || loc.Href == "" {
					t.Fatalf("LocatorAt(%d,%d) = %+v", bi, off, loc)
				}
				spine, block, gotOff, err := session.Resolve(loc.CFI)
				if err != nil {
					t.Fatalf("Resolve(%q) for block %d off %d: %v", loc.CFI, bi, off, err)
				}
				if spine != 0 || block != bi || gotOff != off {
					t.Fatalf("roundtrip block=%d off=%d -> CFI %s -> (%d,%d,%d)", bi, off, loc.CFI, spine, block, gotOff)
				}
			}
			// CFI must encode a UTF-16 offset for the emoji surrogate pair.
			emojiOff := utf8.RuneCountInString(strings.Split(b.Text, "😀")[0])
			loc := session.LocatorAt(bi, emojiOff)
			if !strings.Contains(loc.CFI, ":") {
				t.Fatalf("emoji CFI missing char offset: %q", loc.CFI)
			}
		}
	}
	// List block text excludes generated list markers; offset 0 points at the
	// first item character.
	for bi, b := range page.Blocks {
		if b.Kind == "list" && strings.Contains(b.Text, "列表项一") {
			loc := session.LocatorAt(bi, 0)
			spine, block, off, err := session.Resolve(loc.CFI)
			if err != nil || spine != 0 || block != bi || off != 0 {
				t.Fatalf("list roundtrip = %d,%d,%d %v cf=%s", spine, block, off, err, loc.CFI)
			}
		}
	}
	// Percent is character based and monotonic across a single chapter.
	first := session.LocatorAt(1, 0).Percent
	mid := session.LocatorAt(1, 4).Percent
	lastBlock := len(page.Blocks) - 1
	last := session.LocatorAt(lastBlock, 0).Percent
	if !(first > 0 && mid > first && last > mid && last <= 1) {
		t.Fatalf("percent progression: first=%v mid=%v last=%v", first, mid, last)
	}
}

func TestCFIIDAssertionCorrectionAndFallback(t *testing.T) {
	session := openCFISession(t, makeCFIEPUB(t, `<p>新插入的第一段。</p><p id="target">原目标段落。</p><p>尾段。</p>`))
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	target := -1
	for i, b := range page.Blocks {
		if strings.HasPrefix(b.Text, "原目标段落") {
			target = i
		}
	}
	if target < 0 {
		t.Fatalf("target block missing: %+v", page.Blocks)
	}
	valid := session.LocatorAt(target, 2)
	cfi := epubcfi.MustParse(valid.CFI)
	content := cfi.Path.Indirection.Path
	if content == nil {
		t.Fatalf("missing content path: %q", valid.CFI)
	}
	// Simulate stale step numbering after a paragraph insertion: keep the ID
	// assertion but change its step index.
	changed := false
	for i := range content.Steps {
		if content.Steps[i].Assertion != nil && content.Steps[i].Assertion.AssertionID() == "target" {
			content.Steps[i].Index = 2
			changed = true
		}
	}
	if !changed {
		t.Fatalf("id assertion missing in %q", valid.CFI)
	}
	spine, block, off, err := session.Resolve(cfi.String())
	if err != nil {
		t.Fatalf("ID correction failed for %s: %v", cfi.String(), err)
	}
	if spine != 0 || block != target || off != 2 {
		t.Fatalf("corrected resolve = (%d,%d,%d), want (0,%d,2)", spine, block, off, target)
	}
	// Unknown ID assertion fails so the UI can fall back to spineIndex.
	content.Steps[0].Index = 2
	content.Steps[1].Assertion = &epubcfi.Assertion{Text: []string{"does-not-exist"}}
	if _, _, _, err := session.Resolve(cfi.String()); err == nil {
		t.Fatal("resolve with missing ID succeeded")
	}
}

func TestCFIMappingRuby(t *testing.T) {
	session := openCFISession(t, testutil.RubyEPUB(t))
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	tested := 0
	for bi, b := range page.Blocks {
		if !strings.Contains(b.Text, "漢字") && !strings.Contains(b.Text, "日本") {
			continue
		}
		runes := utf8.RuneCountInString(b.Text)
		for off := 0; off < runes; off++ {
			loc := session.LocatorAt(bi, off)
			spine, block, gotOff, err := session.Resolve(loc.CFI)
			if err != nil || spine != 0 || block != bi || gotOff != off {
				t.Fatalf("ruby roundtrip block=%d off=%d cfi=%s -> %d,%d,%d err=%v", bi, off, loc.CFI, spine, block, gotOff, err)
			}
		}
		tested++
	}
	if tested == 0 {
		t.Fatalf("no ruby blocks matched: %+v", page.Blocks)
	}
}

func TestCFIMappingMath(t *testing.T) {
	session := openCFISession(t, testutil.MultimediaEPUB(t))
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for bi, b := range page.Blocks {
		if b.Kind != "math" {
			continue
		}
		found = true
		if b.CFI == "" {
			t.Fatalf("math block has no CFI")
		}
		runes := utf8.RuneCountInString(b.Text)
		if runes == 0 {
			continue
		}
		// Every offset must at least resolve back to the math block without
		// error; DOM-backed offsets round-trip exactly, generated linearized
		// symbols map to the math element start.
		for off := 0; off < runes; off++ {
			loc := session.LocatorAt(bi, off)
			spine, block, gotOff, err := session.Resolve(loc.CFI)
			if err != nil || spine != 0 || block != bi || gotOff < 0 || gotOff >= runes {
				t.Fatalf("math roundtrip block=%d off=%d cfi=%s -> %d,%d,%d err=%v", bi, off, loc.CFI, spine, block, gotOff, err)
			}
		}
	}
	if !found {
		t.Fatal("no math block found")
	}
}

func TestCFIMappingTableAndFootnote(t *testing.T) {
	body := `<table><tr><th>列一</th><th>列二</th></tr><tr><td id="cell">表格内容</td><td>第二格</td></tr></table>
<aside epub:type="footnote" id="fn1"><p>脚注内容</p></aside>
<p id="after">表后段落。</p>`
	session := openCFISession(t, makeCFIEPUB(t, body))
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	tableIdx, afterIdx := -1, -1
	for i, b := range page.Blocks {
		if b.Kind == "table" {
			tableIdx = i
		}
		if strings.HasPrefix(b.Text, "表后段落") {
			afterIdx = i
		}
		if strings.Contains(b.Text, "脚注内容") {
			t.Fatalf("footnote aside leaked: %q", b.Text)
		}
	}
	if tableIdx < 0 || afterIdx < 0 {
		t.Fatalf("blocks = %+v", page.Blocks)
	}
	tb := page.Blocks[tableIdx]
	cellStart := strings.Index(tb.Text, "表格内容")
	cellRuneStart := utf8.RuneCountInString(tb.Text[:cellStart])
	for _, off := range []int{cellRuneStart, cellRuneStart + 2, cellRuneStart + 3} {
		loc := session.LocatorAt(tableIdx, off)
		spine, block, got, err := session.Resolve(loc.CFI)
		if err != nil || spine != 0 || block != tableIdx || got != off {
			t.Fatalf("table off=%d cfi=%s -> %d,%d,%d err=%v", off, loc.CFI, spine, block, got, err)
		}
	}
	// Footnote aside CFI cannot resolve to a body block, leaving callers to
	// fall back to the spine index.
	loc := session.LocatorAt(afterIdx, 0)
	spine, block, off, err := session.Resolve(loc.CFI)
	if err != nil || spine != 0 || block != afterIdx || off != 0 {
		t.Fatalf("after block roundtrip = %d,%d,%d err=%v", spine, block, off, err)
	}
}

func TestCFIMappingFixedAndVertical(t *testing.T) {
	// Fixed-layout page: CFI points at the spine item only.
	fixed := openCFISession(t, testutil.ComicFXLEPUB(t))
	page, err := fixed.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Fixed == nil {
		t.Fatal("expected fixed-layout page")
	}
	loc := fixed.LocatorAt(0, 0)
	if loc.CFI == "" || strings.Contains(loc.CFI, "!") {
		t.Fatalf("fixed page CFI = %q, want spine-item CFI", loc.CFI)
	}
	spine, block, off, err := fixed.Resolve(loc.CFI)
	if err != nil || spine != 0 || block != 0 || off != 0 {
		t.Fatalf("fixed resolve = %d,%d,%d err=%v", spine, block, off, err)
	}
	// A fixed page with flow blocks also carries the page CFI on blocks.
	picture := openCFISession(t, testutil.PictureBookFXLEPUB(t))
	ppage, err := picture.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if ppage.Fixed == nil || len(ppage.Blocks) == 0 || ppage.Blocks[0].CFI == "" {
		t.Fatalf("fixed text page blocks = %+v", ppage.Blocks)
	}

	// Vertical writing mode still exposes block/rune mapping.
	vertical := openCFISession(t, testutil.VerticalEPUB(t))
	vpage, err := vertical.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if vpage.WritingMode != "vertical-rl" {
		t.Fatalf("writing mode = %q", vpage.WritingMode)
	}
	for bi, b := range vpage.Blocks {
		if b.Kind != "paragraph" || strings.TrimSpace(b.Text) == "" {
			continue
		}
		runes := utf8.RuneCountInString(b.Text)
		off := min(runes-1, 5)
		loc := vertical.LocatorAt(bi, off)
		spine, block, got, err := vertical.Resolve(loc.CFI)
		if err != nil || spine != 0 || block != bi || got != off {
			t.Fatalf("vertical roundtrip block=%d off=%d cfi=%s -> %d,%d,%d err=%v", bi, off, loc.CFI, spine, block, got, err)
		}
	}
}

func TestCFISessionRestoreFallback(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, storage)
	source := filepath.Join(t.TempDir(), "book.epub")
	if err := os.WriteFile(source, testutil.EPUB(t), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, source); err != nil {
		t.Fatal(err)
	}
	books, err := storage.Books(ctx)
	if err != nil || len(books) == 0 {
		t.Fatalf("books: %v %v", books, err)
	}
	id := books[0].ID
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	targetBlock := 0
	for i, b := range page.Blocks {
		if strings.HasPrefix(b.Text, "本地优先") {
			targetBlock = i
		}
	}
	loc := session.LocatorAt(targetBlock, 3)
	if loc.CFI == "" {
		t.Fatal("missing CFI")
	}
	// Save progress with CFI, close and reopen: RestoreTarget resolves the
	// block and offset rather than only the spine index.
	if err := storage.SaveProgress(ctx, id, loc); err != nil {
		t.Fatal(err)
	}
	_ = session.Close()
	reopened, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.Position() != 0 {
		t.Fatalf("position = %d", reopened.Position())
	}
	if b, off, ok := reopened.RestoreTarget(); !ok || b != targetBlock || off != 3 {
		t.Fatalf("RestoreTarget = %d,%d,%v want %d,3", b, off, ok, targetBlock)
	}
	// A malformed/stale CFI falls back to the saved spine index.
	stale := loc
	stale.CFI = "epubcfi(/6/2!/4/99/1:0)"
	if err := storage.SaveProgress(ctx, id, stale); err != nil {
		t.Fatal(err)
	}
	_ = reopened.Close()
	fallback, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer fallback.Close()
	if fallback.Position() != 0 {
		t.Fatalf("fallback position = %d", fallback.Position())
	}
	if _, _, ok := fallback.RestoreTarget(); ok {
		t.Fatal("stale CFI should fall back to spine index")
	}
	_ = bytes.MinRead
}
