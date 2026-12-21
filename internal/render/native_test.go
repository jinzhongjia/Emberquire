package render

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"emberquire/internal/testutil"
)

func TestNativePageTextAndEPUB(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "txt", testutil.TXT())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(1)
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "第一章 启程" || len(page.Blocks) == 0 {
		t.Fatalf("txt native page: %+v", page)
	}
	if page.Blocks[0].Kind != "heading" || page.Blocks[0].Text != "第一章 启程" {
		t.Fatalf("txt blocks: %+v", page.Blocks)
	}
	if !strings.Contains(page.Blocks[1].Text, "正文第一章") {
		t.Fatalf("txt body: %+v", page.Blocks)
	}

	lib2, storage2, id2 := imported(t, "epub", testutil.EPUB(t))
	epubSession, err := Open(ctx, lib2, storage2, id2)
	if err != nil {
		t.Fatal(err)
	}
	defer epubSession.Close()
	epubPage, err := epubSession.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	var joined strings.Builder
	for _, block := range epubPage.Blocks {
		joined.WriteString(block.Text)
		joined.WriteString("\n")
	}
	text := joined.String()
	if !strings.Contains(text, "本地优先") || strings.Contains(text, "window.pwned") || strings.Contains(text, "tracker") {
		t.Fatalf("epub native text: %s", text)
	}
	if epubPage.Blocks[0].Kind != "heading" || epubPage.Blocks[0].Level != 1 {
		t.Fatalf("epub blocks: %+v", epubPage.Blocks)
	}
}

func TestNativePageImages(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "pdf", testutil.PDF())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(0)
	if err != nil || page.Image == nil || page.Image.Bounds().Empty() {
		t.Fatalf("pdf native image: %+v %v", page, err)
	}

	lib2, storage2, id2 := imported(t, "cbr", testutil.CBR())
	cbrSession, err := Open(ctx, lib2, storage2, id2)
	if err != nil {
		t.Fatal(err)
	}
	defer cbrSession.Close()
	cbrPage, err := cbrSession.NativePage(1)
	if err != nil || cbrPage.Image == nil {
		t.Fatalf("cbr native image: %+v %v", cbrPage, err)
	}
}

func makeRichEPUB(t *testing.T) []byte {
	t.Helper()
	var imgBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	// Transparent background with a black bar (simulating a diagram PNG).
	for x := 10; x < 70; x++ {
		img.SetNRGBA(x, 20, color.NRGBA{R: 20, G: 20, B: 20, A: 255})
	}
	if err := png.Encode(&imgBuf, img); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeStored := func(name, content string) {
		h := &zip.FileHeader{Name: name, Method: zip.Store}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	write := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}

	writeStored("mimetype", "application/epub+zip")
	write("META-INF/container.xml", []byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	write("OEBPS/content.opf", []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:rich-epub</dc:identifier>
    <dc:title>终极算法</dc:title>
    <dc:language>zh-CN</dc:language>
  </metadata>
  <manifest>
    <item id="css" href="Styles/main.css" media-type="text/css"/>
    <item id="img1" href="Images/diagram.png" media-type="image/png"/>
    <item id="c1" href="Text/ch1.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="c1"/></spine>
</package>`))
	write("OEBPS/Styles/main.css", []byte(`
		h1.title { text-align: center; font-size: 1.8em; margin-top: 24px; }
		p.body { text-indent: 2em; }
		.caption { text-align: center; font-size: 0.85em; }
		.hidden { display: none; }
	`))
	write("OEBPS/Images/diagram.png", imgBuf.Bytes())
	write("OEBPS/Text/ch1.xhtml", []byte(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:xlink="http://www.w3.org/1999/xlink">
<head>
  <title>第一章</title>
  <link rel="stylesheet" type="text/css" href="../Styles/main.css"/>
</head>
<body>
  <h1 class="title">第一章<br/>机器学习革命</h1>
  <p class="hidden">SHOULD_NOT_APPEAR</p>
  <p class="body">我们生活在<strong>算法</strong>的<em>时代</em>，参见<code>图1-1</code><sup>[1]</sup>。</p>
  <figure>
    <img src="../Images/diagram.png" alt="逻辑图"/>
    <figcaption>图1-1</figcaption>
  </figure>
  <svg xmlns="http://www.w3.org/2000/svg" width="120" height="60" onload="alert(1)">
    <script>evil()</script>
    <image width="80" height="40" xlink:href="../Images/diagram.png"/>
  </svg>
  <img src="../../etc/passwd" alt="bad"/>
  <table>
    <thead><tr><th>逻辑</th><th>说明</th></tr></thead>
    <tbody><tr><td>且</td><td>同时为真</td></tr></tbody>
  </table>
</body>
</html>`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestNativePageRichEPUB(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", makeRichEPUB(t))
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}

	var (
		sawHeading bool
		sawBody    bool
		sawImages  int
		sawCaption bool
		sawTable   bool
	)
	for _, b := range page.Blocks {
		if strings.Contains(b.Text, "SHOULD_NOT_APPEAR") || strings.Contains(b.Text, "evil") {
			t.Fatalf("unexpected hidden/script block: %+v", b)
		}
		switch b.Kind {
		case "heading":
			sawHeading = true
			if b.Align != "center" {
				t.Fatalf("expected centered heading, got align=%q", b.Align)
			}
			if !strings.Contains(b.Text, "第一章\n机器学习革命") {
				t.Fatalf("expected preserved line break in heading, got %q", b.Text)
			}
		case "paragraph":
			if strings.Contains(b.Text, "我们生活在") {
				sawBody = true
				if b.Indent < 2 {
					t.Fatalf("expected text-indent >= 2em, got %v", b.Indent)
				}
				var hasBold, hasItalic, hasCode, hasSup bool
				for _, sp := range b.Spans {
					hasBold = hasBold || sp.Bold
					hasItalic = hasItalic || sp.Italic
					hasCode = hasCode || sp.Code
					hasSup = hasSup || sp.Sup
				}
				if !hasBold || !hasItalic || !hasCode || !hasSup {
					t.Fatalf("missing inline spans in %+v", b.Spans)
				}
			}
		case "image":
			if b.Image == nil {
				t.Fatalf("expected decoded bitmap for image block %+v", b)
			}
			if !b.HasAlpha {
				t.Fatalf("expected transparent diagram to have HasAlpha=true")
			}
			sawImages++
		case "caption":
			if b.Text == "图1-1" && b.Align == "center" {
				sawCaption = true
			}
		case "table":
			if len(b.Rows) == 2 && b.HeaderRows == 1 && b.Rows[1][0] == "且" {
				sawTable = true
			}
		}
	}
	if !sawHeading || !sawBody || sawImages != 2 || !sawCaption || !sawTable {
		t.Fatalf("rich epub checks failed: heading=%v body=%v images=%d caption=%v table=%v blocks=%+v",
			sawHeading, sawBody, sawImages, sawCaption, sawTable, page.Blocks)
	}
}

func TestNativePageImageCSSSizing(t *testing.T) {
	var imgBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 40, B: 40, A: 255})
		}
	}
	if err := png.Encode(&imgBuf, img); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name string, data []byte, method uint16) {
		h := &zip.FileHeader{Name: name, Method: method}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	write("mimetype", []byte("application/epub+zip"), zip.Store)
	write("META-INF/container.xml", []byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`), zip.Deflate)
	write("OEBPS/content.opf", []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:img-sizing</dc:identifier>
    <dc:title>Sizing Test</dc:title>
    <dc:language>zh-CN</dc:language>
  </metadata>
  <manifest>
    <item id="css" href="main.css" media-type="text/css"/>
    <item id="img1" href="pic.png" media-type="image/png"/>
    <item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="c1"/></spine>
</package>`), zip.Deflate)
	write("OEBPS/main.css", []byte(`.pic { width: 40%; }`), zip.Deflate)
	write("OEBPS/pic.png", imgBuf.Bytes(), zip.Deflate)
	write("OEBPS/ch1.xhtml", []byte(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><link rel="stylesheet" type="text/css" href="main.css"/></head>
<body>
  <p><img src="pic.png" style="width: 35%" alt="inline35"/></p>
  <div class="pic"><img src="pic.png" style="width: 100%" alt="nested40"/></div>
  <img src="pic.png" width="160" height="90" alt="attr160"/>
  <svg xmlns="http://www.w3.org/2000/svg" width="120" height="60"><circle cx="30" cy="30" r="20"/></svg>
</body>
</html>`), zip.Deflate)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	lib, storage, id := imported(t, "epub", buf.Bytes())
	session, err := Open(context.Background(), lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	var imgs []NativeBlock
	for _, b := range page.Blocks {
		if b.Kind == "image" {
			imgs = append(imgs, b)
		}
	}
	if len(imgs) != 4 {
		t.Fatalf("expected 4 image blocks, got %d: %+v", len(imgs), page.Blocks)
	}
	if imgs[0].WidthPct != 35 || imgs[0].IsSVG {
		t.Fatalf("img[0] expected WidthPct=35 IsSVG=false, got %+v", imgs[0])
	}
	if imgs[1].WidthPct != 40 || imgs[1].IsSVG {
		t.Fatalf("img[1] expected WidthPct=40 IsSVG=false, got %+v", imgs[1])
	}
	if imgs[2].WidthPx != 160 || imgs[2].HeightPx != 90 || imgs[2].IsSVG {
		t.Fatalf("img[2] expected WidthPx=160 HeightPx=90 IsSVG=false, got %+v", imgs[2])
	}
	if !imgs[3].IsSVG || imgs[3].WidthPx != 120 || imgs[3].HeightPx != 60 {
		t.Fatalf("img[3] expected IsSVG=true WidthPx=120 HeightPx=60, got %+v", imgs[3])
	}
}
