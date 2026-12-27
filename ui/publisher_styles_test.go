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
)

func makePublisherStylesEPUB(t *testing.T) []byte {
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
    <dc:identifier id="id">urn:uuid:publisher-colors</dc:identifier>
    <dc:title>Publisher Colors</dc:title>
    <dc:language>zh-CN</dc:language>
  </metadata>
  <manifest>
    <item id="c1" href="Text/ch1.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="c1"/></spine>
</package>`)
	write("OPS/Text/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><style>
  .book { color: #1a4d8f; background-color: #e6f0ff; }
  .pale { color: #dddddd; }
  .darkbg { background-color: #000000; }
</style></head>
<body>
  <p class="book">accepted book color</p>
  <p class="pale">low contrast book color</p>
  <p class="darkbg">dark background only</p>
</body>
</html>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func openPublisherStylesApp(t *testing.T, publisher bool) *App {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, st)
	source := filepath.Join(root, "colors.epub")
	if err := os.WriteFile(source, makePublisherStylesEPUB(t), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, source); err != nil {
		t.Fatal(err)
	}
	books, err := st.Books(ctx)
	if err != nil || len(books) == 0 {
		t.Fatalf("books: %v %v", books, err)
	}
	if publisher {
		if err := st.SetSetting(ctx, "reader.publisher_styles", "1"); err != nil {
			t.Fatal(err)
		}
	}
	session, err := render.Open(ctx, lib, st, books[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	session.SetReaderAppearance("light", "", publisher)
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
		publisherStyles: publisher,
		settingsOpen:    true,
		status:          "阅读视图已加载",
	}
	app.setNativePage(page)
	t.Cleanup(func() {
		_ = session.Close()
		_ = st.Close()
	})
	return app
}

func pageSpanColor(app *App, text string) (color string, found bool) {
	for _, b := range app.page.Blocks {
		if b.Text != text {
			continue
		}
		if b.TextColor != "" {
			return b.TextColor, true
		}
		for _, sp := range b.Spans {
			if sp.Color != "" {
				return sp.Color, true
			}
		}
		return "", true
	}
	return "", false
}

func TestPublisherStylesSwitchChangesColors(t *testing.T) {
	app := openPublisherStylesApp(t, false)
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("出版商样式") || !tt.HasText("对比度足够时采用书内配色") {
		t.Fatalf("publisher styles setting not shown: %v", tt.Texts())
	}
	if c, ok := pageSpanColor(app, "accepted book color"); !ok || c != "" {
		t.Fatalf("default off should ignore book color, got %q (found=%v)", c, ok)
	}
	if c, ok := pageSpanColor(app, "low contrast book color"); !ok || c != "" {
		t.Fatalf("default off low contrast color = %q", c)
	}
	if bg := app.page.Blocks[0].BackgroundColor; bg != "" {
		t.Fatalf("default off background = %q", bg)
	}

	info, ok := tt.AccessByRole(ui.RoleSwitch, "出版商样式")
	if !ok {
		t.Fatalf("publisher styles switch missing; access=%+v", tt.AccessAll())
	}
	if info.Checked {
		t.Fatalf("switch should start off: %+v", info)
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X+info.Bounds.W/2, Y: info.Bounds.Y+info.Bounds.H/2})
	tt.Frame()
	if !app.publisherStyles {
		t.Fatal("switch did not enable publisher styles")
	}
	if got, err := app.storage.Setting(context.Background(), "reader.publisher_styles"); err != nil || got != "1" {
		t.Fatalf("persisted reader.publisher_styles = %q err=%v", got, err)
	}
	if c, ok := pageSpanColor(app, "accepted book color"); !ok || c != "#1a4d8f" {
		t.Fatalf("accepted book color after toggle = %q (found=%v)", c, ok)
	}
	if c, ok := pageSpanColor(app, "low contrast book color"); !ok || c != "" {
		t.Fatalf("low contrast color should fall back to theme, got %q", c)
	}
	if bg := app.page.Blocks[0].BackgroundColor; bg != "#e6f0ff" {
		t.Fatalf("contrasting book background = %q, want #e6f0ff", bg)
	}
	if bg := app.page.Blocks[2].BackgroundColor; bg != "" {
		t.Fatalf("dark background on light theme must fall back, got %q", bg)
	}
	// Rendered UI spans carry the accepted color.
	spans := buildUISpansFor(app.page.Blocks[0], 18, s.Hex("#1d1d1f"), s.Hex("#c2410c"), false)
	sawColor := false
	for _, sp := range spans {
		if s.Resolve(sp.Style).TextColor() == s.Hex("#1a4d8f") {
			sawColor = true
		}
	}
	if !sawColor {
		t.Fatalf("rendered spans missing accepted color: %+v", spans)
	}

	// English localization of the new setting.
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Publisher Styles") || !tt.HasText("Use book colors when contrast is sufficient") {
		t.Fatalf("English publisher styles strings missing: %v", tt.Texts())
	}

	// Toggle back off.
	info, ok = tt.AccessByRole(ui.RoleSwitch, "Publisher Styles")
	if !ok {
		t.Fatalf("English switch missing: %+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X+info.Bounds.W/2, Y: info.Bounds.Y+info.Bounds.H/2})
	tt.Frame()
	if app.publisherStyles {
		t.Fatal("switch did not disable publisher styles")
	}
	if c, _ := pageSpanColor(app, "accepted book color"); c != "" {
		t.Fatalf("color after disabling = %q", c)
	}
	if got, err := app.storage.Setting(context.Background(), "reader.publisher_styles"); err != nil || got != "0" {
		t.Fatalf("persisted off value = %q err=%v", got, err)
	}
}

func TestPublisherStylesLoadedFromLocalSetting(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSetting(ctx, "reader.publisher_styles", "1"); err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, st)
	app, err := New(st, lib)
	if err != nil {
		t.Fatal(err)
	}
	if !app.publisherStyles {
		t.Fatal("New did not load reader.publisher_styles=1")
	}
}
