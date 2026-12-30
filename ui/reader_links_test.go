package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"emberquire/internal/library"
	"emberquire/internal/render"
	"emberquire/internal/store"
	"github.com/egoist/mygo/ui"
)

func makeReaderLinksEPUB(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	write("mimetype", "application/epub+zip")
	write("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	write("OPS/content.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:ui-links-epub</dc:identifier>
    <dc:title>链接与脚注</dc:title>
    <dc:language>zh-CN</dc:language>
  </metadata>
  <manifest>
    <item id="c1" href="Text/ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="Text/ch2.xhtml" media-type="application/xhtml+xml"/>
    <item id="c3" href="Text/ch3.xhtml" media-type="application/xhtml+xml"/>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
  </manifest>
  <spine><itemref idref="c1"/><itemref idref="c2"/><itemref idref="c3"/></spine>
</package>`)
	write("OPS/nav.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol>
  <li><a href="Text/ch1.xhtml">第一章</a></li>
  <li><a href="Text/ch2.xhtml">第二章</a></li>
  <li><a href="Text/ch2.xhtml#target">第二章 目标锚点</a></li>
  <li><a href="Text/ch3.xhtml">第三章</a></li>
</ol></nav></body></html>`)
	write("OPS/Text/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body>
  <h1>第一章</h1>
  <p>点击<a href="ch2.xhtml#target">跳转目标</a>看跨章锚点。</p>
  <p>点击<a href="https://example.com/path">外部链接</a>需要确认。</p>
  <p>点击<a href="javascript:alert(1)">危险链接</a>应当无效。</p>
  <p>正文脚注<a epub:type="noteref" href="#fn1"><sup>[1]</sup></a>和跨章脚注<a href="ch3.xhtml#fn2"><sup>[2]</sup></a>。</p>
  <aside epub:type="footnote" id="fn1"><p>本地脚注内容：这是第一章的脚注。</p></aside>
</body></html>`)
	var ch2 strings.Builder
	ch2.WriteString(`<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><body><h1>第二章</h1>`)
	for i := 0; i < 90; i++ {
		ch2.WriteString(`<p>这是一段用于撑开分页的正文内容，讨论链接、锚点和脚注在原生阅读器中的行为。我们继续写很多很多文字来确保这一章会分成多个页面和跨栏页面。段落编号 `)
		ch2.WriteString(strings.Repeat("甲", 8))
		ch2.WriteString(`。</p>`)
	}
	ch2.WriteString(`<h2 id="target">目标锚点标题</h2><p>目标锚点正文内容，应该在跳转后可见。</p></body></html>`)
	write("OPS/Text/ch2.xhtml", ch2.String())
	write("OPS/Text/ch3.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body>
  <h1>第三章</h1>
  <p>第三章正文。</p>
  <aside epub:type="footnote" id="fn2"><p>跨章脚注内容：来自第三章。</p></aside>
</body></html>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func openReaderLinksApp(t *testing.T, columns int) *App {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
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
	session, err := render.Open(ctx, lib, storage, books[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		storage:  storage,
		library:  lib,
		ctx:      ctx,
		reader:   session,
		theme:    "light",
		font:     "serif",
		scale:    1,
		fontSize: 18,
		columns:  columns,
		leading:  1.85,
	}
	app.setNativePage(page)
	app.status = "阅读视图已加载"
	t.Cleanup(func() {
		_ = session.Close()
		_ = storage.Close()
	})
	return app
}

func TestReaderInternalLinkNavigationAndBack(t *testing.T) {
	app := openReaderLinksApp(t, 2)
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	if !tt.HasText("跳转目标") {
		t.Fatalf("link text missing: %v", tt.Texts())
	}
	if err := tt.Click("跳转目标"); err != nil {
		t.Fatalf("click internal link: %v", err)
	}
	frame(tt)
	if app.reader.Position() != 1 {
		t.Fatalf("position after link = %d, want 1", app.reader.Position())
	}
	if len(app.readerHistory) != 1 {
		t.Fatalf("history = %+v", app.readerHistory)
	}
	if app.spreadIdx <= 0 {
		t.Fatalf("expected target anchor to land on a later spread, got %d", app.spreadIdx)
	}
	if !tt.HasText("目标锚点正文内容") {
		t.Fatalf("target anchor block not visible: %v", tt.Texts())
	}
	loc, err := app.storage.Progress(context.Background(), app.reader.Book.ID)
	if err != nil || loc.SpineIndex != 1 {
		t.Fatalf("progress after link = %+v err=%v", loc, err)
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("click back: %v", err)
	}
	frame(tt)
	if app.reader.Position() != 0 || len(app.readerHistory) != 0 {
		t.Fatalf("after back position=%d history=%+v", app.reader.Position(), app.readerHistory)
	}
	if !tt.HasText("跳转目标") {
		t.Fatalf("original page not restored: %v", tt.Texts())
	}
	loc, err = app.storage.Progress(context.Background(), app.reader.Book.ID)
	if err != nil || loc.SpineIndex != 0 {
		t.Fatalf("progress after back = %+v err=%v", loc, err)
	}
}

func TestReaderFootnotePopup(t *testing.T) {
	app := openReaderLinksApp(t, 1)
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 720)
	if err := tt.Click("[1]"); err != nil {
		t.Fatalf("click footnote ref: %v", err)
	}
	frame(tt)
	if !app.footnoteOpen {
		t.Fatal("footnote popup did not open")
	}
	if !tt.HasText("本地脚注内容") || !tt.HasText("脚注") {
		t.Fatalf("footnote popup content missing: %v", tt.Texts())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("close footnote: %v", err)
	}
	frame(tt)
	if app.footnoteOpen {
		t.Fatal("footnote popup still open")
	}
	if app.reader.Position() != 0 {
		t.Fatalf("footnote should not navigate, position=%d", app.reader.Position())
	}

	if err := tt.Click("[2]"); err != nil {
		t.Fatalf("click cross-chapter footnote ref: %v", err)
	}
	frame(tt)
	if !app.footnoteOpen || !tt.HasText("跨章脚注内容") {
		t.Fatalf("cross-chapter footnote missing: open=%v texts=%v", app.footnoteOpen, tt.Texts())
	}
	if app.reader.Position() != 0 {
		t.Fatalf("cross-chapter footnote should not navigate, position=%d", app.reader.Position())
	}
}

func TestReaderTOCFragmentAndBackRestoresSpread(t *testing.T) {
	app := openReaderLinksApp(t, 2)
	app.panel = "toc"
	tt := ui.NewTester(func() { reactive(app.view) }, 1100, 760)
	if err := tt.Click("第二章"); err != nil {
		t.Fatalf("click TOC chapter: %v", err)
	}
	frame(tt)
	if app.reader.Position() != 1 || app.spreadIdx != 0 {
		t.Fatalf("TOC jump position=%d spread=%d", app.reader.Position(), app.spreadIdx)
	}
	if app.spreadTotal < 2 {
		t.Fatalf("fixture chapter should span multiple spreads, got %d", app.spreadTotal)
	}
	app.stepNext(2)
	frame(tt)
	if app.spreadIdx != 1 {
		t.Fatalf("stepNext spread = %d", app.spreadIdx)
	}
	if err := tt.Click("第二章 目标锚点"); err != nil {
		t.Fatalf("click TOC fragment entry: %v", err)
	}
	frame(tt)
	if app.reader.Position() != 1 {
		t.Fatalf("fragment jump position = %d", app.reader.Position())
	}
	if !tt.HasText("目标锚点正文内容") {
		t.Fatalf("TOC fragment target not visible: %v", tt.Texts())
	}
	if app.spreadIdx == 1 {
		t.Fatalf("fragment jump did not move spread from 1")
	}
	if len(app.readerHistory) != 2 {
		t.Fatalf("history = %+v", app.readerHistory)
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("click back after fragment jump: %v", err)
	}
	frame(tt)
	if app.reader.Position() != 1 || app.spreadIdx != 1 {
		t.Fatalf("back did not restore section/spread: pos=%d spread=%d", app.reader.Position(), app.spreadIdx)
	}
	if tt.HasText("目标锚点正文内容") {
		t.Fatalf("back still shows the distant anchor block: %v", tt.Texts())
	}
}

func TestReaderExternalLinkConfirmation(t *testing.T) {
	app := openReaderLinksApp(t, 1)
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 720)
	if err := tt.Click("外部链接"); err != nil {
		t.Fatalf("click external link: %v", err)
	}
	frame(tt)
	if !app.confirm.open {
		t.Fatal("external link confirmation did not open")
	}
	if len(tt.OpenedURLs()) != 0 {
		t.Fatalf("opened before confirmation: %v", tt.OpenedURLs())
	}
	if !tt.HasText("打开外部链接？") || !tt.HasText("https://example.com/path") {
		t.Fatalf("confirmation content missing: %v", tt.Texts())
	}
	if err := tt.Click("打开"); err != nil {
		t.Fatalf("confirm external link: %v", err)
	}
	frame(tt)
	if app.confirm.open {
		t.Fatal("confirmation still open")
	}
	opened := tt.OpenedURLs()
	if len(opened) != 1 || opened[0] != "https://example.com/path" {
		t.Fatalf("opened URLs = %v", opened)
	}
}

func TestReaderInternalLinkScrollsSingleColumnAnchor(t *testing.T) {
	app := openReaderLinksApp(t, 1)
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	if err := tt.Click("跳转目标"); err != nil {
		t.Fatalf("click internal link: %v", err)
	}
	frame(tt)
	tt.Frame()
	tt.Frame()
	if app.reader.Position() != 1 {
		t.Fatalf("position after link = %d", app.reader.Position())
	}
	if app.scrollY() <= 0 {
		t.Fatalf("single-column view did not scroll to anchor, Y=%v", app.scrollY())
	}
	rect, ok := tt.Find("目标锚点正文内容，应该在跳转后可见。")
	if !ok {
		t.Fatalf("target paragraph label missing: %v", tt.Texts())
	}
	if rect.Y < 0 || rect.Y > 720 {
		t.Fatalf("target paragraph not in viewport: %+v", rect)
	}
}
