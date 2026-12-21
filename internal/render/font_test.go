package render

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"strings"
	"sync"
	"testing"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

type fontRegisterCall struct {
	family string
	data   []byte
}

type fakeFontBackend struct {
	mu         sync.Mutex
	families   map[string]bool
	calls      []fontRegisterCall
	fail       bool
	familyList []string
}

func (f *fakeFontBackend) RegisterFont(data []byte, family string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return fmt.Errorf("register failed")
	}
	f.calls = append(f.calls, fontRegisterCall{family: family, data: append([]byte(nil), data...)})
	return nil
}

func (f *fakeFontBackend) HasFontFamily(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.families != nil {
		for k, v := range f.families {
			if v && strings.EqualFold(k, name) {
				return true
			}
		}
	}
	for _, fam := range f.familyList {
		if strings.EqualFold(fam, name) {
			return true
		}
	}
	return false
}

func (f *fakeFontBackend) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeFontBackend) snapshot() []fontRegisterCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fontRegisterCall(nil), f.calls...)
}

func resetEmbeddedFontRegistry(t *testing.T, limit int64) {
	t.Helper()
	prev := appFontRegistry
	appFontRegistry = newEmbeddedFontRegistry(limit)
	t.Cleanup(func() { appFontRegistry = prev })
}

func fontMediaType(name string) string {
	switch {
	case strings.HasSuffix(name, ".woff2"):
		return "font/woff2"
	case strings.HasSuffix(name, ".woff"):
		return "font/woff"
	case strings.HasSuffix(name, ".otf"):
		return "font/otf"
	case strings.HasSuffix(name, ".ttc"):
		return "font/collection"
	default:
		return "font/ttf"
	}
}

type fontEPUBOptions struct {
	identifier string
	title      string
	css        string
	body       string
	fonts      map[string][]byte // path under OPS/, manifest items with inferred media type
	extra      map[string][]byte // zip entries (path under OPS/) not in manifest
	manifest   string            // extra manifest items
	encryption string            // META-INF/encryption.xml
}

func makeFontEPUB(t *testing.T, opts fontEPUBOptions) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeBytes := func(name string, content []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, content string) { writeBytes(name, []byte(content)) }
	write("mimetype", "application/epub+zip")
	write("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	identifier := opts.identifier
	if identifier == "" {
		identifier = "urn:uuid:font-test"
	}
	title := opts.title
	if title == "" {
		title = "Font Test"
	}
	var manifest strings.Builder
	manifest.WriteString(`<item id="c1" href="Text/ch1.xhtml" media-type="application/xhtml+xml"/>`)
	if opts.css != "" {
		manifest.WriteString(`<item id="css" href="Styles/book.css" media-type="text/css"/>`)
		write("OPS/Styles/book.css", opts.css)
	}
	idx := 0
	for name, data := range opts.fonts {
		manifest.WriteString(fmt.Sprintf(`<item id="font%d" href="%s" media-type="%s"/>`, idx, name, fontMediaType(name)))
		writeBytes("OPS/"+name, data)
		idx++
	}
	manifest.WriteString(opts.manifest)
	write("OPS/content.opf", fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">%s</dc:identifier>
    <dc:title>%s</dc:title>
    <dc:language>en</dc:language>
  </metadata>
  <manifest>%s</manifest>
  <spine><itemref idref="c1"/></spine>
</package>`, identifier, title, manifest.String()))
	head := ""
	if opts.css != "" {
		head = `<link rel="stylesheet" type="text/css" href="../Styles/book.css"/>`
	}
	body := opts.body
	if body == "" {
		body = `<p>Embedded font text</p>`
	}
	write("OPS/Text/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head>`+head+`</head><body>`+body+`</body></html>`)
	for name, data := range opts.extra {
		writeBytes("OPS/"+name, data)
	}
	if opts.encryption != "" {
		write("META-INF/encryption.xml", opts.encryption)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func openFontSession(t *testing.T, epubData []byte, backend FontBackend) (*Session, string) {
	t.Helper()
	lib, storage, id := imported(t, "epub", epubData)
	session, err := Open(context.Background(), lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if backend != nil {
		session.SetFontBackend(backend)
	}
	return session, id
}

func TestFontFaceParsingPlan(t *testing.T) {
	sheet := parseCSS(`
		@font-face {
			font-family: "Book Font";
			src: local("Arial"), url(fonts/book.woff2) format("woff2"), url("fonts/book.ttf") format("truetype");
			font-weight: 700;
			font-style: italic;
			unicode-range: U+0-FF;
		}
		@font-face { font-family: 'Second'; src: url(b.otf); }
	`)
	if len(sheet.fontFaces) != 2 {
		t.Fatalf("font-face count = %d", len(sheet.fontFaces))
	}
	ff := sheet.fontFaces[0]
	if ff.Family != "Book Font" || ff.Weight != "700" || ff.Style != "italic" || ff.UnicodeRange != "U+0-FF" {
		t.Fatalf("font-face = %+v", ff)
	}
	want := []cssFontSrc{
		{Kind: "local", Value: "Arial"},
		{Kind: "url", Value: "fonts/book.woff2", Format: "woff2"},
		{Kind: "url", Value: "fonts/book.ttf", Format: "truetype"},
	}
	if len(ff.SrcList) != len(want) {
		t.Fatalf("src list = %+v", ff.SrcList)
	}
	for i := range want {
		if ff.SrcList[i] != want[i] {
			t.Fatalf("src[%d] = %+v, want %+v", i, ff.SrcList[i], want[i])
		}
	}
	if len(ff.URLs) != 2 || ff.URLs[0] != "fonts/book.woff2" || ff.URLs[1] != "fonts/book.ttf" {
		t.Fatalf("urls = %v", ff.URLs)
	}
	second := sheet.fontFaces[1]
	if second.Family != "Second" || len(second.SrcList) != 1 || second.SrcList[0].Kind != "url" || second.SrcList[0].Value != "b.otf" {
		t.Fatalf("second font-face = %+v", second)
	}

	// A data URL keeps its comma inside url() when splitting the src list.
	dataSheet := parseCSS(`@font-face { font-family: D; src: url(data:font/ttf;base64,AAAA) format("truetype"); }`)
	if len(dataSheet.fontFaces) != 1 || len(dataSheet.fontFaces[0].SrcList) != 1 {
		t.Fatalf("data src parse = %+v", dataSheet.fontFaces)
	}
	src := dataSheet.fontFaces[0].SrcList[0]
	if src.Kind != "url" || !strings.HasPrefix(src.Value, "data:font/ttf") || src.Format != "truetype" {
		t.Fatalf("data src = %+v", src)
	}
}

func TestEmbeddedFontRegistrationIsolationAndCache(t *testing.T) {
	resetEmbeddedFontRegistry(t, maxEmbeddedFontTotalBytes)
	backend := &fakeFontBackend{}
	css := `@font-face { font-family: "Book Font"; src: url(../fonts/book.ttf) format("truetype"); }
		p { font-family: "Book Font", Georgia, serif; }`
	data := makeFontEPUB(t, fontEPUBOptions{
		title: "Book One",
		css:   css,
		fonts: map[string][]byte{"fonts/book.ttf": goregular.TTF},
	})
	session, id := openFontSession(t, data, backend)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	wantName := RegisteredFontFamily(id, "Book Font")
	if wantName != "eq-"+id[:12]+"-book-font" {
		t.Fatalf("registered name = %q", wantName)
	}
	if len(page.Blocks) == 0 || page.Blocks[0].FontFamily != wantName {
		t.Fatalf("block family = %+v, want %q", page.Blocks, wantName)
	}
	for _, sp := range page.Blocks[0].Spans {
		if sp.FontFamily != wantName {
			t.Fatalf("span family = %q, want %q", sp.FontFamily, wantName)
		}
	}
	calls := backend.snapshot()
	if len(calls) != 1 || calls[0].family != wantName || !bytes.Equal(calls[0].data, goregular.TTF) {
		t.Fatalf("register calls = %d family=%v", len(calls), calls)
	}
	// Re-rendering and a second session for the same book must not register again.
	if _, err := session.NativePage(0); err != nil {
		t.Fatal(err)
	}
	session2, _ := openFontSession(t, data, backend)
	if _, err := session2.NativePage(0); err != nil {
		t.Fatal(err)
	}
	if got := backend.callCount(); got != 1 {
		t.Fatalf("registered %d times, want 1", got)
	}

	// Another book with the same family name gets an isolated registered name.
	data2 := makeFontEPUB(t, fontEPUBOptions{
		title: "Book Two",
		css:   css,
		body:  `<p>Another embedded font text</p>`,
		fonts: map[string][]byte{"fonts/book.ttf": goregular.TTF},
	})
	session3, id2 := openFontSession(t, data2, backend)
	if id2 == id {
		t.Fatal("fixture books should have distinct content hashes")
	}
	page3, err := session3.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	want2 := RegisteredFontFamily(id2, "Book Font")
	if page3.Blocks[0].FontFamily != want2 || want2 == wantName {
		t.Fatalf("second book family = %q, first = %q", page3.Blocks[0].FontFamily, wantName)
	}
	calls = backend.snapshot()
	if len(calls) != 2 || calls[1].family != want2 {
		t.Fatalf("second registration = %+v", calls)
	}

	// Disabling publisher fonts uses the user font and registers nothing new.
	data3 := makeFontEPUB(t, fontEPUBOptions{
		title: "Book Three",
		css:   css,
		body:  `<p>Disabled font text</p>`,
		fonts: map[string][]byte{"fonts/book.ttf": goregular.TTF},
	})
	session4, _ := openFontSession(t, data3, backend)
	session4.SetPublisherFonts(false)
	page4, err := session4.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page4.Blocks[0].FontFamily != "" {
		t.Fatalf("publisher fonts off family = %q", page4.Blocks[0].FontFamily)
	}
	if backend.callCount() != 2 {
		t.Fatalf("publisher fonts off registered fonts: %d", backend.callCount())
	}
}

func TestEmbeddedFontMultipleFacesSameFamily(t *testing.T) {
	resetEmbeddedFontRegistry(t, maxEmbeddedFontTotalBytes)
	backend := &fakeFontBackend{}
	css := `@font-face { font-family: "Multi"; src: url(../fonts/regular.ttf); font-weight: 400; font-style: normal; }
		@font-face { font-family: "Multi"; src: url(../fonts/bold.ttf); font-weight: 700; font-style: italic; }
		p { font-family: "Multi", serif; }`
	data := makeFontEPUB(t, fontEPUBOptions{
		css: css,
		fonts: map[string][]byte{
			"fonts/regular.ttf": goregular.TTF,
			"fonts/bold.ttf":    gobold.TTF,
		},
	})
	session, id := openFontSession(t, data, backend)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	want := RegisteredFontFamily(id, "Multi")
	if page.Blocks[0].FontFamily != want {
		t.Fatalf("family = %q, want %q", page.Blocks[0].FontFamily, want)
	}
	calls := backend.snapshot()
	if len(calls) != 2 {
		t.Fatalf("expected both faces registered, got %d", len(calls))
	}
	for _, call := range calls {
		if call.family != want {
			t.Fatalf("face registered under %q, want %q", call.family, want)
		}
	}
	if bytes.Equal(calls[0].data, calls[1].data) {
		t.Fatal("expected two distinct face files")
	}
}

func TestFontFamilyFallbackChain(t *testing.T) {
	resetEmbeddedFontRegistry(t, maxEmbeddedFontTotalBytes)
	backend := &fakeFontBackend{}
	css := `@font-face { font-family: "Second Font"; src: url(../fonts/book.ttf); }
		.a { font-family: "Missing Font", "Second Font", serif; }
		.b { font-family: "Missing Font", Georgia, monospace; }
		.c { font-family: "Missing Font", Georgia; }
		.d { font-family: "Second Font", sans-serif; }
		.e { font-family: cursive; }
		.f { font-family: fantasy; }
		.g { font-family: system-ui; }`
	body := `<p class="a">a</p><p class="b">b</p><p class="c">c</p><p class="d">d</p><p class="e">e</p><p class="f">f</p><p class="g">g</p>`
	data := makeFontEPUB(t, fontEPUBOptions{
		css:   css,
		body:  body,
		fonts: map[string][]byte{"fonts/book.ttf": goregular.TTF},
	})
	session, id := openFontSession(t, data, backend)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Blocks) != 7 {
		t.Fatalf("blocks = %d", len(page.Blocks))
	}
	wantFamily := RegisteredFontFamily(id, "Second Font")
	want := []string{wantFamily, "monospace", "", wantFamily, "serif", "serif", "system-ui"}
	for i, w := range want {
		if got := page.Blocks[i].FontFamily; got != w {
			t.Fatalf("block %d family = %q, want %q", i, got, w)
		}
	}
}

func TestEmbeddedFontRejectsMaliciousAndUnsupportedSources(t *testing.T) {
	resetEmbeddedFontRegistry(t, maxEmbeddedFontTotalBytes)
	backend := &fakeFontBackend{families: map[string]bool{"installed serif": true}}
	css := `
		@font-face { font-family: Traverse; src: url(../../outside.ttf); }
		@font-face { font-family: Remote; src: url(https://example.invalid/font.ttf); }
		@font-face { font-family: Proto; src: url(//example.invalid/font.ttf); }
		@font-face { font-family: DataURL; src: url(data:font/ttf;base64,AAAA); }
		@font-face { font-family: NonManifest; src: url(../fonts/private.ttf); }
		@font-face { font-family: NonFontMedia; src: url(../fonts/plain.ttf); }
		@font-face { font-family: WOFF2Only; src: url(../fonts/only.woff2) format("woff2"); }
		@font-face { font-family: WOFF2ThenTTF; src: url(../fonts/only.woff2) format("woff2"), url(../fonts/book.ttf) format("truetype"); }
		@font-face { font-family: Corrupt; src: url(../fonts/corrupt.ttf); }
		@font-face { font-family: LocalBook; src: local("Installed Serif"), url(../fonts/missing.ttf); }
		@font-face { font-family: MissingLocal; src: local("Not Installed"), url(../fonts/missing.ttf); }
		.traverse { font-family: Traverse, sans-serif; }
		.remote { font-family: Remote, sans-serif; }
		.proto { font-family: Proto, sans-serif; }
		.data { font-family: DataURL, sans-serif; }
		.nonmanifest { font-family: NonManifest, sans-serif; }
		.nonfont { font-family: NonFontMedia, sans-serif; }
		.woff2 { font-family: WOFF2Only, sans-serif; }
		.woff2ttf { font-family: WOFF2ThenTTF, sans-serif; }
		.corrupt { font-family: Corrupt, sans-serif; }
		.local { font-family: LocalBook, serif; }
		.missinglocal { font-family: MissingLocal, serif; }`
	body := `<p class="traverse">1</p><p class="remote">2</p><p class="proto">3</p><p class="data">4</p>
		<p class="nonmanifest">5</p><p class="nonfont">6</p><p class="woff2">7</p><p class="woff2ttf">8</p>
		<p class="corrupt">9</p><p class="local">10</p><p class="missinglocal">11</p>`
	data := makeFontEPUB(t, fontEPUBOptions{
		css:  css,
		body: body,
		fonts: map[string][]byte{
			"fonts/book.ttf":    goregular.TTF,
			"fonts/only.woff2":  []byte("wOF2fake-woff2-data"),
			"fonts/corrupt.ttf": []byte("not a valid font"),
			"fonts/plain.ttf":   goregular.TTF,
		},
		extra: map[string][]byte{
			"fonts/private.ttf": goregular.TTF,
		},
		manifest: `<item id="plain" href="fonts/plain.ttf" media-type="text/plain"/>`,
	})
	session, id := openFontSession(t, data, backend)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Blocks) != 11 {
		t.Fatalf("blocks = %d", len(page.Blocks))
	}
	registered := RegisteredFontFamily(id, "WOFF2ThenTTF")
	want := []string{
		"sans-serif", "sans-serif", "sans-serif", "sans-serif", "sans-serif", "sans-serif",
		"sans-serif", registered, "sans-serif", "Installed Serif", "serif",
	}
	for i, w := range want {
		if got := page.Blocks[i].FontFamily; got != w {
			t.Fatalf("block %d (%s) family = %q, want %q", i, page.Blocks[i].Text, got, w)
		}
	}
	calls := backend.snapshot()
	if len(calls) != 1 || calls[0].family != registered || !bytes.Equal(calls[0].data, goregular.TTF) {
		t.Fatalf("register calls = %+v", calls)
	}
}

func TestEmbeddedFontByteBudgetFallback(t *testing.T) {
	fontSize := int64(len(goregular.TTF))
	resetEmbeddedFontRegistry(t, fontSize-1)
	backend := &fakeFontBackend{}
	css := `@font-face { font-family: Budget; src: url(../fonts/book.ttf); } p { font-family: Budget, serif; }`
	data := makeFontEPUB(t, fontEPUBOptions{
		css:   css,
		fonts: map[string][]byte{"fonts/book.ttf": goregular.TTF},
	})
	session, _ := openFontSession(t, data, backend)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Blocks[0].FontFamily != "serif" {
		t.Fatalf("over-budget family = %q, want serif fallback", page.Blocks[0].FontFamily)
	}
	if backend.callCount() != 0 || appFontRegistry.usedBytes() != 0 {
		t.Fatalf("over-budget font was registered: calls=%d used=%d", backend.callCount(), appFontRegistry.usedBytes())
	}

	// A budget that fits exactly one font admits the first book and rejects
	// the second (the registered names are isolated per book).
	resetEmbeddedFontRegistry(t, fontSize)
	backend2 := &fakeFontBackend{}
	session1, id1 := openFontSession(t, data, backend2)
	page1, err := session1.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page1.Blocks[0].FontFamily != RegisteredFontFamily(id1, "Budget") {
		t.Fatalf("first book family = %q", page1.Blocks[0].FontFamily)
	}
	if appFontRegistry.usedBytes() != fontSize || backend2.callCount() != 1 {
		t.Fatalf("after first book used=%d calls=%d", appFontRegistry.usedBytes(), backend2.callCount())
	}
	data2 := makeFontEPUB(t, fontEPUBOptions{
		title: "Budget Book Two",
		css:   css,
		body:  `<p>Second budget text</p>`,
		fonts: map[string][]byte{"fonts/book.ttf": goregular.TTF},
	})
	session2, _ := openFontSession(t, data2, backend2)
	page2, err := session2.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page2.Blocks[0].FontFamily != "serif" {
		t.Fatalf("second book over budget family = %q, want serif", page2.Blocks[0].FontFamily)
	}
	if appFontRegistry.usedBytes() != fontSize || backend2.callCount() != 1 {
		t.Fatalf("budget changed after rejection: used=%d calls=%d", appFontRegistry.usedBytes(), backend2.callCount())
	}
}

func TestEmbeddedFontObfuscatedResource(t *testing.T) {
	resetEmbeddedFontRegistry(t, maxEmbeddedFontTotalBytes)
	backend := &fakeFontBackend{}
	identifier := "urn:uuid:font-obfuscation-test"
	key := sha1.Sum([]byte(identifier))
	plain := append([]byte(nil), goregular.TTF...)
	for i := 0; i < len(plain) && i < 1040; i++ {
		plain[i] ^= key[i%len(key)]
	}
	encryption := `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><enc:CipherData><enc:CipherReference URI="OPS/fonts/obf.ttf"/></enc:CipherData></enc:EncryptedData></encryption>`
	css := `@font-face { font-family: "Obf Font"; src: url(../fonts/obf.ttf) format("truetype"); } p { font-family: "Obf Font"; }`
	data := makeFontEPUB(t, fontEPUBOptions{
		identifier: identifier,
		css:        css,
		fonts:      map[string][]byte{"fonts/obf.ttf": plain},
		encryption: encryption,
	})
	session, id := openFontSession(t, data, backend)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	want := RegisteredFontFamily(id, "Obf Font")
	if page.Blocks[0].FontFamily != want {
		t.Fatalf("obfuscated font family = %q, want %q", page.Blocks[0].FontFamily, want)
	}
	calls := backend.snapshot()
	if len(calls) != 1 || calls[0].family != want || !bytes.Equal(calls[0].data, goregular.TTF) {
		t.Fatalf("obfuscated font not deobfuscated before registration: calls=%d equal=%v", len(calls), len(calls) == 1 && bytes.Equal(calls[0].data, goregular.TTF))
	}
}

func TestFontNamingNormalization(t *testing.T) {
	id := strings.Repeat("ab", 32)
	if got := RegisteredFontFamily(id, `  "Book   Font!" `); got != "eq-abababababab-book-font" {
		t.Fatalf("normalized name = %q", got)
	}
	if got := RegisteredFontFamily("not-a-hash", "X"); !strings.HasPrefix(got, "eq-") || !strings.HasSuffix(got, "-x") {
		t.Fatalf("fallback hash name = %q", got)
	}
	if got := normalizeFontFamilyName("???"); got != "font" {
		t.Fatalf("empty normalized = %q", got)
	}
}

func TestDecodeEmbeddedFontHelper(t *testing.T) {
	if _, err := decodeEmbeddedFont(make([]byte, maxEmbeddedFontBytes)); err == nil {
		t.Fatal("zero font should fail sfnt validation")
	}
}
