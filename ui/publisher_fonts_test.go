package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"emberquire/internal/library"
	"emberquire/internal/render"
	"emberquire/internal/store"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/goregular"
)

func makeEmbeddedFontEPUB(t *testing.T, identifier, title string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeText := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	writeBytes := func(name string, content []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	writeText("mimetype", "application/epub+zip")
	writeText("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	writeText("OPS/content.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">`+identifier+`</dc:identifier>
    <dc:title>`+title+`</dc:title>
    <dc:language>en</dc:language>
  </metadata>
  <manifest>
    <item id="c1" href="Text/ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="css" href="Styles/book.css" media-type="text/css"/>
    <item id="font" href="fonts/book.ttf" media-type="font/ttf"/>
  </manifest>
  <spine><itemref idref="c1"/></spine>
</package>`)
	writeText("OPS/Styles/book.css", `@font-face { font-family: "Book Font"; src: url(../fonts/book.ttf) format("truetype"); }
		p { font-family: "Book Font", serif; }`)
	writeText("OPS/Text/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><link rel="stylesheet" type="text/css" href="../Styles/book.css"/></head>
<body><p>Embedded font body text</p></body>
</html>`)
	writeBytes("OPS/fonts/book.ttf", goregular.TTF)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func openEmbeddedFontApp(t *testing.T, publisherFonts bool) (*App, *render.Session, string) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, st)
	source := filepath.Join(root, "fonts.epub")
	if err := os.WriteFile(source, makeEmbeddedFontEPUB(t, "urn:uuid:ui-embedded-fonts", "Embedded Fonts"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, source); err != nil {
		t.Fatal(err)
	}
	books, err := st.Books(ctx)
	if err != nil || len(books) == 0 {
		t.Fatalf("books: %v %v", books, err)
	}
	session, err := render.Open(ctx, lib, st, books[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	session.SetFontBackend(mygoFontBackend{})
	session.SetPublisherFonts(publisherFonts)
	session.SetReaderAppearance("light", "", false)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		storage:         st,
		library:         lib,
		ctx:             ctx,
		reader:          session,
		theme:           "light",
		font:            "serif",
		scale:           1,
		fontSize:        18,
		columns:         1,
		leading:         1.85,
		publisherStyles: false,
		publisherFonts:  publisherFonts,
		settingsOpen:    true,
		status:          "阅读视图已加载",
	}
	app.setNativePage(page)
	t.Cleanup(func() {
		_ = session.Close()
		_ = st.Close()
	})
	return app, session, books[0].ID
}

func renderedSpanFont(app *App) string {
	for _, b := range app.page.Blocks {
		for _, sp := range buildUISpansFor(b, 18, s.Hex("#1d1d1f"), s.Hex("#c2410c"), false) {
			if f := s.Resolve(sp.Style).Font(); f != "" {
				return f
			}
		}
	}
	return ""
}

func TestPublisherFontsSwitchChangesReaderFamily(t *testing.T) {
	app, session, id := openEmbeddedFontApp(t, true)
	want := render.RegisteredFontFamily(id, "Book Font")
	if got := app.page.Blocks[0].FontFamily; got != want {
		t.Fatalf("initial block family = %q, want %q", got, want)
	}
	if got := renderedSpanFont(app); got != want {
		t.Fatalf("initial rendered span font = %q, want %q", got, want)
	}
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("使用书内字体") || !tt.HasText("有嵌入字体时使用书内字体") {
		t.Fatalf("publisher fonts setting not shown: %v", tt.Texts())
	}
	info, ok := tt.AccessByRole(ui.RoleSwitch, "使用书内字体")
	if !ok {
		t.Fatalf("publisher fonts switch missing; access=%+v", tt.AccessAll())
	}
	if !info.Checked {
		t.Fatalf("switch should start on: %+v", info)
	}

	// Registered family is listed by MyGo as an app-registered family.
	listed := false
	for _, family := range ui.FontFamilies() {
		if family.Name == want {
			listed = true
			if !family.Registered {
				t.Fatalf("family %q not marked registered", want)
			}
		}
	}
	if !listed {
		t.Fatalf("MyGo FontFamilies missing %q", want)
	}

	// Toggle off: reader falls back to the user font.
	tt.ClickAt(ui.Point{X: info.Bounds.X+info.Bounds.W/2, Y: info.Bounds.Y+info.Bounds.H/2})
	tt.Frame()
	if app.publisherFonts || session.PublisherFonts() {
		t.Fatal("switch did not disable publisher fonts")
	}
	if got, err := app.storage.Setting(context.Background(), "reader.publisher_fonts"); err != nil || got != "0" {
		t.Fatalf("persisted reader.publisher_fonts = %q err=%v", got, err)
	}
	if got := app.page.Blocks[0].FontFamily; got != "" {
		t.Fatalf("block family after disabling = %q, want empty user font", got)
	}
	if got := renderedSpanFont(app); got != "" {
		t.Fatalf("rendered span font after disabling = %q, want empty", got)
	}

	// English localization and toggle back on.
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Use Embedded Fonts") || !tt.HasText("Use fonts embedded in the book when available") {
		t.Fatalf("English publisher fonts strings missing: %v", tt.Texts())
	}
	info, ok = tt.AccessByRole(ui.RoleSwitch, "Use Embedded Fonts")
	if !ok {
		t.Fatalf("English switch missing: %+v", tt.AccessAll())
	}
	if info.Checked {
		t.Fatalf("switch should be off: %+v", info)
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X+info.Bounds.W/2, Y: info.Bounds.Y+info.Bounds.H/2})
	tt.Frame()
	if !app.publisherFonts || !session.PublisherFonts() {
		t.Fatal("switch did not re-enable publisher fonts")
	}
	if got, err := app.storage.Setting(context.Background(), "reader.publisher_fonts"); err != nil || got != "1" {
		t.Fatalf("persisted reader.publisher_fonts = %q err=%v", got, err)
	}
	if got := app.page.Blocks[0].FontFamily; got != want {
		t.Fatalf("block family after re-enabling = %q, want %q", got, want)
	}
	if got := renderedSpanFont(app); got != want {
		t.Fatalf("rendered span font after re-enabling = %q, want %q", got, want)
	}
}

func TestPublisherFontsDefaultOnAndLocalSetting(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib := library.New(root, st)
	app, err := New(st, lib)
	if err != nil {
		t.Fatal(err)
	}
	if !app.publisherFonts {
		t.Fatal("publisher fonts should default on")
	}
	if err := st.SetSetting(ctx, "reader.publisher_fonts", "0"); err != nil {
		t.Fatal(err)
	}
	app, err = New(st, lib)
	if err != nil {
		t.Fatal(err)
	}
	if app.publisherFonts {
		t.Fatal("New did not load reader.publisher_fonts=0")
	}
	if err := st.SetSetting(ctx, "reader.publisher_fonts", "1"); err != nil {
		t.Fatal(err)
	}
	app, err = New(st, lib)
	if err != nil {
		t.Fatal(err)
	}
	if !app.publisherFonts {
		t.Fatal("New did not load reader.publisher_fonts=1")
	}
}
