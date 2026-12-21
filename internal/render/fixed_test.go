package render

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"

	"emberquire/internal/testutil"
	"golang.org/x/net/html"
)

func approxFixed(a, b float32) bool {
	return math.Abs(float64(a-b)) < 0.01
}

func TestParseViewportString(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		wantW  float32
		wantH  float32
		wantOK bool
	}{
		{"comma space", "width=600, height=800", 600, 800, true},
		{"semicolon px", "width: 800px; height: 1200px", 800, 1200, true},
		{"uppercase spaces", "WIDTH = 1024 ; HEIGHT = 768", 1024, 768, true},
		{"comma no space", "height=900,width=600", 600, 900, true},
		{"extra fields", "width=800, initial-scale=1.0, height=600", 800, 600, true},
		{"decimal", "width=800.5,height=600.25", 800.5, 600.25, true},
		{"missing height", "width=800", 0, 0, false},
		{"missing width", "height=800", 0, 0, false},
		{"invalid number", "width=abc,height=800", 0, 0, false},
		{"zero", "width=0,height=800", 0, 0, false},
		{"negative", "width=-5,height=800", 0, 0, false},
		{"percent unsupported", "width=100%,height=800", 0, 0, false},
		{"empty", "", 0, 0, false},
		{"garbage", "foo=1;bar=2", 0, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, ok := parseViewportString(tc.input)
			if ok != tc.wantOK {
				t.Fatalf("parseViewportString(%q) ok=%v, want %v (w=%v h=%v)", tc.input, ok, tc.wantOK, w, h)
			}
			if ok && (!approxFixed(w, tc.wantW) || !approxFixed(h, tc.wantH)) {
				t.Fatalf("parseViewportString(%q) = %v x %v, want %v x %v", tc.input, w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestResolveFixedViewportFallbackChain(t *testing.T) {
	// XHTML meta viewport wins.
	w, h, guessed := resolveFixedViewport("width=800,height=600", "width=100,height=200", func() (float32, float32, bool) {
		return 300, 400, true
	})
	if w != 800 || h != 600 || guessed {
		t.Fatalf("meta viewport = %v x %v guessed=%v", w, h, guessed)
	}
	// rendition:viewport fallback.
	w, h, guessed = resolveFixedViewport("bad", "width=640;height=480", func() (float32, float32, bool) {
		return 300, 400, true
	})
	if w != 640 || h != 480 || guessed {
		t.Fatalf("rendition viewport = %v x %v guessed=%v", w, h, guessed)
	}
	// First image intrinsic size fallback.
	w, h, guessed = resolveFixedViewport("", "", func() (float32, float32, bool) {
		return 321, 654, true
	})
	if w != 321 || h != 654 || guessed {
		t.Fatalf("intrinsic viewport = %v x %v guessed=%v", w, h, guessed)
	}
	// Final speculative fallback.
	w, h, guessed = resolveFixedViewport("", "", func() (float32, float32, bool) { return 0, 0, false })
	if w != 1200 || h != 1600 || !guessed {
		t.Fatalf("fallback viewport = %v x %v guessed=%v, want 1200x1600 guessed", w, h, guessed)
	}
}

func TestParseSVGDocumentSize(t *testing.T) {
	w, h, ok := parseSVGDocumentSize([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 900 600"></svg>`))
	if !ok || w != 900 || h != 600 {
		t.Fatalf("viewBox size = %v x %v ok=%v", w, h, ok)
	}
	w, h, ok = parseSVGDocumentSize([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="320px" height="240"></svg>`))
	if !ok || w != 320 || h != 240 {
		t.Fatalf("width/height size = %v x %v ok=%v", w, h, ok)
	}
	if _, _, ok := parseSVGDocumentSize([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)); ok {
		t.Fatal("empty SVG size accepted")
	}
}

func TestResolveFixedBoxMapping(t *testing.T) {
	cases := []struct {
		name                                   string
		style                                  string
		wantX, wantY, wantW, wantH             float32
		wantHasX, wantHasY, wantHasW, wantHasH bool
	}{
		{
			name:  "px left top width height",
			style: "position:absolute; left:100px; top:50px; width:300px; height:80px",
			wantX: 100, wantY: 50, wantW: 300, wantH: 80,
			wantHasX: true, wantHasY: true, wantHasW: true, wantHasH: true,
		},
		{
			name:  "percent left top width height",
			style: "position:absolute; left:10%; top:20%; width:50%; height:25%",
			wantX: 100, wantY: 160, wantW: 500, wantH: 200,
			wantHasX: true, wantHasY: true, wantHasW: true, wantHasH: true,
		},
		{
			name:  "right bottom width height",
			style: "position:fixed; right:40px; bottom:30px; width:200px; height:100px",
			wantX: 760, wantY: 670, wantW: 200, wantH: 100,
			wantHasX: true, wantHasY: true, wantHasW: true, wantHasH: true,
		},
		{
			name:  "percent right bottom",
			style: "position:absolute; right:10%; bottom:5%; width:25%; height:10%",
			wantX: 650, wantY: 680, wantW: 250, wantH: 80,
			wantHasX: true, wantHasY: true, wantHasW: true, wantHasH: true,
		},
		{
			name:  "stretch left right top bottom",
			style: "position:absolute; left:5%; right:5%; top:10%; bottom:10%",
			wantX: 50, wantY: 80, wantW: 900, wantH: 640,
			wantHasX: true, wantHasY: true, wantHasW: true, wantHasH: true,
		},
		{
			name:  "em units",
			style: "position:absolute; left:2em; top:1.5em; width:10em; height:4em",
			wantX: 32, wantY: 24, wantW: 160, wantH: 64,
			wantHasX: true, wantHasY: true, wantHasW: true, wantHasH: true,
		},
		{
			name:  "absolute without offsets",
			style: "position:absolute; width:120px",
			wantX: 0, wantY: 0, wantW: 120,
			wantHasX: true, wantHasY: true, wantHasW: true, wantHasH: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := parseCSSDecls(tc.style)
			box := resolveFixedBox(st, 1000, 800)
			if box == nil {
				t.Fatal("resolveFixedBox returned nil")
			}
			if box.HasX != tc.wantHasX || box.HasY != tc.wantHasY || box.HasW != tc.wantHasW || box.HasH != tc.wantHasH {
				t.Fatalf("flags = X%v Y%v W%v H%v, want %v %v %v %v (box=%+v)", box.HasX, box.HasY, box.HasW, box.HasH, tc.wantHasX, tc.wantHasY, tc.wantHasW, tc.wantHasH, box)
			}
			if box.X != tc.wantX || box.Y != tc.wantY || box.W != tc.wantW || box.H != tc.wantH {
				t.Fatalf("box = (%.1f,%.1f %.1fx%.1f), want (%.1f,%.1f %.1fx%.1f)", box.X, box.Y, box.W, box.H, tc.wantX, tc.wantY, tc.wantW, tc.wantH)
			}
		})
	}
	// Non-positioned flow elements have no fixed box.
	if box := resolveFixedBox(parseCSSDecls("left:10px; top:20px; width:100px"), 1000, 800); box != nil {
		t.Fatalf("flow element got fixed box: %+v", box)
	}
}

func TestFixedCSSBackgroundImageAndZIndex(t *testing.T) {
	sheet := parseCSS(`.bg { background-image: url("../Images/bg.png"); z-index: 7; position: absolute; }
		.shorthand { background: #fafafa url("cover.png") no-repeat; }`)
	findDiv := func(raw string) *html.Node {
		t.Helper()
		doc, err := html.Parse(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		var found *html.Node
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.ElementNode && n.Data == "div" {
				found = n
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc)
		if found == nil {
			t.Fatalf("div not found in %q", raw)
		}
		return found
	}
	st := sheet.compute(findDiv(`<div class="bg"></div>`), nil, cssStyle{})
	if st.backgroundImage != "../Images/bg.png" || st.zIndex != 7 || !st.hasZIndex || st.position != "absolute" {
		t.Fatalf("computed bg style = %+v", st)
	}
	st2 := sheet.compute(findDiv(`<div class="shorthand"></div>`), nil, cssStyle{})
	if st2.backgroundImage != "cover.png" || !st2.hasBackground {
		t.Fatalf("shorthand style = %+v", st2)
	}
}

func TestComicFXLEPUBQuickBitmapPath(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", testutil.ComicFXLEPUB(t))
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Count != 6 {
		t.Fatalf("comic count = %d, want 6", session.Count)
	}
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Image == nil || page.Fixed == nil {
		t.Fatalf("quick image page missing Image/Fixed: image=%v fixed=%+v", page.Image != nil, page.Fixed)
	}
	if page.Fixed.Width != 600 || page.Fixed.Height != 900 || page.Fixed.Guessed {
		t.Fatalf("comic fixed viewport = %+v", page.Fixed)
	}
	if page.Fixed.PageSpread != "right" || page.Fixed.Spread != "both" {
		t.Fatalf("comic spread metadata = %+v", page.Fixed)
	}
	if page.PageDirection != "rtl" || page.WritingMode != "horizontal-tb" {
		t.Fatalf("comic direction = %q writing=%q", page.PageDirection, page.WritingMode)
	}
	center, err := session.NativePage(4)
	if err != nil {
		t.Fatal(err)
	}
	if center.Fixed == nil || center.Fixed.PageSpread != "center" || center.Image == nil {
		t.Fatalf("center page = %+v image=%v", center.Fixed, center.Image != nil)
	}
	// FixedPageMeta drives UI spread pairing without decoding pages.
	meta, ok := session.FixedPageMeta(4)
	if !ok || !meta.Fixed || meta.PageSpread != "center" || meta.Spread != "both" {
		t.Fatalf("FixedPageMeta(4) = %+v ok=%v", meta, ok)
	}
}

func TestPictureBookFXLEPUBLayout(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", testutil.PictureBookFXLEPUB(t))
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Count != 2 {
		t.Fatalf("picture book count = %d, want 2", session.Count)
	}
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Fixed == nil {
		t.Fatal("picture book page has no Fixed layout")
	}
	if page.Fixed.Width != 1000 || page.Fixed.Height != 700 || page.Fixed.Guessed {
		t.Fatalf("picture book viewport = %+v", page.Fixed)
	}
	if page.Fixed.Spread != "none" {
		t.Fatalf("picture book spread = %q", page.Fixed.Spread)
	}
	if page.Fixed.Background == nil || page.Fixed.Background.Image == nil {
		t.Fatalf("background image not parsed: %+v", page.Fixed.Background)
	}
	if page.Image != nil {
		t.Fatal("picture book should use general fixed path, not quick bitmap path")
	}
	find := func(sub string) NativeBlock {
		t.Helper()
		for _, b := range page.Blocks {
			if strings.Contains(b.Text, sub) {
				return b
			}
		}
		t.Fatalf("block containing %q not found in %+v", sub, page.Blocks)
		return NativeBlock{}
	}
	behind := find("底层")
	if behind.Fixed == nil || behind.Fixed.ZIndex != 1 ||
		!approxFixed(behind.Fixed.X, 50) || !approxFixed(behind.Fixed.Y, 56) ||
		!approxFixed(behind.Fixed.W, 700) {
		t.Fatalf("behind block fixed = %+v", behind.Fixed)
	}
	title := find("月光下的绘本")
	if title.Fixed == nil || title.Fixed.ZIndex != 3 ||
		!approxFixed(title.Fixed.X, 80) || !approxFixed(title.Fixed.Y, 70) ||
		!approxFixed(title.Fixed.W, 600) || title.FixedFontPx != 44 {
		t.Fatalf("title block fixed=%+v fontPx=%v", title.Fixed, title.FixedFontPx)
	}
	body := find("固定版式的绘本页面")
	if body.Fixed == nil || body.Fixed.ZIndex != 2 ||
		!approxFixed(body.Fixed.X, 100) || !approxFixed(body.Fixed.Y, 196) ||
		!approxFixed(body.Fixed.W, 420) || body.FixedFontPx != 22 {
		t.Fatalf("body block fixed=%+v fontPx=%v", body.Fixed, body.FixedFontPx)
	}
	foot := find("1000 × 700")
	if foot.Fixed == nil || foot.Fixed.ZIndex != 0 ||
		!approxFixed(foot.Fixed.X, 740) || !approxFixed(foot.Fixed.Y, 646) ||
		foot.Fixed.W != 220 || foot.Fixed.H != 24 {
		t.Fatalf("foot block fixed = %+v", foot.Fixed)
	}
	// The chart image lives inside z-index 4 absolute artwork.
	var chart NativeBlock
	for _, b := range page.Blocks {
		if b.Kind == "image" {
			chart = b
			break
		}
	}
	if chart.Fixed == nil || chart.Fixed.ZIndex != 4 ||
		!approxFixed(chart.Fixed.X, 600) || !approxFixed(chart.Fixed.Y, 266) ||
		!approxFixed(chart.Fixed.W, 280) || !approxFixed(chart.Fixed.H, 238) {
		t.Fatalf("chart image fixed = %+v", chart.Fixed)
	}
	// Blocks are ordered by z-index ascending (flow blocks default 0).
	lastZ := -1 << 30
	for _, b := range page.Blocks {
		z := 0
		if b.Fixed != nil {
			z = b.Fixed.ZIndex
		}
		if z < lastZ {
			t.Fatalf("blocks not sorted by z-index: %d after %d (%+v)", z, lastZ, page.Blocks)
		}
		lastZ = z
	}
	// Second page uses px units and right/bottom placement.
	page2, err := session.NativePage(1)
	if err != nil {
		t.Fatal(err)
	}
	if page2.Fixed == nil || page2.Fixed.Width != 800 || page2.Fixed.Height != 600 || page2.Fixed.Guessed {
		t.Fatalf("page2 viewport = %+v", page2.Fixed)
	}
	var note *NativeBlock
	for i := range page2.Blocks {
		if strings.Contains(page2.Blocks[i].Text, "右下角备注") {
			note = &page2.Blocks[i]
		}
	}
	if note == nil || note.Fixed == nil ||
		!approxFixed(note.Fixed.X, 800-32-240) || !approxFixed(note.Fixed.Y, 600-24-26) ||
		note.Fixed.W != 240 || note.Fixed.H != 26 {
		t.Fatalf("page2 right/bottom note = %+v", note)
	}
}

func TestSVGFXLEPUBPage(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", testutil.SVGFXLEPUB(t))
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Fixed == nil || !page.Fixed.SVG || page.Fixed.Width != 900 || page.Fixed.Height != 600 || page.Fixed.Guessed {
		t.Fatalf("SVG fixed layout = %+v", page.Fixed)
	}
	if len(page.Blocks) != 1 || page.Blocks[0].Kind != "image" || !page.Blocks[0].IsSVG {
		t.Fatalf("SVG page blocks = %+v", page.Blocks)
	}
	svg := string(page.Blocks[0].SVG)
	if !strings.Contains(svg, "<rect") || !strings.Contains(svg, "<circle") {
		t.Fatalf("sanitized SVG lost shapes: %s", svg)
	}
	if strings.Contains(strings.ToLower(svg), "script") || strings.Contains(svg, "alert") {
		t.Fatalf("SVG script was not stripped: %s", svg)
	}
	if page.Blocks[0].Fixed == nil || page.Blocks[0].Fixed.W != 900 || page.Blocks[0].Fixed.H != 600 {
		t.Fatalf("SVG block box = %+v", page.Blocks[0].Fixed)
	}
}

func TestQuickImageCandidateDetection(t *testing.T) {
	parse := func(raw string) *html.Node {
		t.Helper()
		doc, err := html.Parse(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	cases := []struct {
		name    string
		html    string
		wantOK  bool
		wantSrc string
	}{
		{"div wrapped img", `<html><body><div class="page"><img src="Images/p.png" alt="p"/></div></body></html>`, true, "Images/p.png"},
		{"nested wrapper div", `<html><body><div><div><img src="a.png"/></div></div></body></html>`, true, "a.png"},
		{"svg image", `<html><body><div><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><image href="b.png" width="100" height="100"/></svg></div></body></html>`, true, "b.png"},
		{"svg image xlink", `<html xmlns:xlink="http://www.w3.org/1999/xlink"><body><svg><image xlink:href="c.png"/></svg></body></html>`, true, "c.png"},
		{"plain text", `<html><body><p>only text</p></body></html>`, false, ""},
		{"text plus image", `<html><body><div><p>caption</p><img src="a.png"/></div></body></html>`, false, ""},
		{"two images", `<html><body><img src="a.png"/><img src="b.png"/></body></html>`, false, ""},
		{"svg with shapes", `<html><body><svg><rect width="10" height="10"/><image href="a.png"/></svg></body></html>`, false, ""},
		{"script ignored", `<html><body><script>evil()</script><div><img src="a.png"/></div></body></html>`, true, "a.png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, _, ok := quickImageCandidate(parse(tc.html))
			if ok != tc.wantOK {
				t.Fatalf("quickImageCandidate ok=%v src=%q, want ok=%v", ok, src, tc.wantOK)
			}
			if ok && src != tc.wantSrc {
				t.Fatalf("src = %q, want %q", src, tc.wantSrc)
			}
		})
	}
}

func TestFixedSVGImageQuickPathEPUB(t *testing.T) {
	pageHTML := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head></head><body><div class="page"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 900"><image href="Images/pic.png" width="600" height="900"/></svg></div></body></html>`
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:fixed-svg-image-quick</dc:identifier>
    <dc:title>SVG Image Quick</dc:title><dc:language>zh-CN</dc:language>
    <meta property="rendition:layout">pre-paginated</meta>
  </metadata>
  <manifest>
    <item id="page" href="page.xhtml" media-type="application/xhtml+xml"/>
    <item id="img" href="Images/pic.png" media-type="image/png"/>
  </manifest>
  <spine><itemref idref="page"/></spine>
</package>`
	files := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OPS/book.opf":           opf,
		"OPS/page.xhtml":         pageHTML,
		"OPS/Images/pic.png":     string(pngFixedImage(321, 123)),
	}
	data := makeZipFromStrings(t, files)
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", data)
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Image == nil || page.Fixed == nil {
		t.Fatalf("svg>image quick path failed: image=%v fixed=%+v", page.Image != nil, page.Fixed)
	}
	if page.Fixed.Width != 321 || page.Fixed.Height != 123 || page.Fixed.Guessed {
		t.Fatalf("intrinsic viewport from svg>image = %+v", page.Fixed)
	}
}

func TestFixedLayoutViewportFallbacks(t *testing.T) {
	files := func(viewport string, image string) map[string]string {
		m := map[string]string{
			"mimetype":               "application/epub+zip",
			"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
			"OPS/book.opf":           fmtFixedOPF(viewport, image != ""),
			"OPS/page.xhtml":         fmtFixedPage(viewport, image),
		}
		if image != "" {
			m["OPS/Images/pic.png"] = string(pngFixedImage(321, 123))
		}
		return m
	}
	ctx := context.Background()
	cases := []struct {
		name        string
		viewport    string
		image       string
		wantW       float32
		wantH       float32
		wantGuessed bool
		wantImage   bool
	}{
		{"meta viewport", "width=800,height=600", "", 800, 600, false, false},
		{"rendition viewport", "", "", 640, 480, false, false},
		{"first image intrinsic", "", "img", 321, 123, false, true},
		{"speculative default", "", "", 1200, 1600, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			filesMap := files(tc.viewport, tc.image)
			// First wrapper: global rendition viewport applies only to the
			// rendition viewport case.
			renditionViewport := ""
			if tc.name == "rendition viewport" {
				renditionViewport = "width=640, height=480"
			}
			filesMap["OPS/book.opf"] = fmtFixedOPF(renditionViewport, tc.image != "")
			filesMap["OPS/page.xhtml"] = fmtFixedPage(tc.viewport, tc.image)
			data := makeZipFromStrings(t, filesMap)
			lib, storage, id := imported(t, "epub", data)
			session, err := Open(ctx, lib, storage, id)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			page, err := session.NativePage(0)
			if err != nil {
				t.Fatal(err)
			}
			if page.Fixed == nil {
				t.Fatal("missing Fixed layout")
			}
			if page.Fixed.Width != tc.wantW || page.Fixed.Height != tc.wantH || page.Fixed.Guessed != tc.wantGuessed {
				t.Fatalf("viewport = %vx%v guessed=%v, want %vx%v guessed=%v", page.Fixed.Width, page.Fixed.Height, page.Fixed.Guessed, tc.wantW, tc.wantH, tc.wantGuessed)
			}
			if tc.wantImage && page.Image == nil {
				t.Fatal("expected quick bitmap path")
			}
			if tc.name == "speculative default" {
				if len(page.Blocks) == 0 {
					t.Fatal("text block missing")
				}
				var found bool
				for _, b := range page.Blocks {
					if strings.Contains(b.Text, "Fallback text") {
						found = true
					}
				}
				if !found {
					t.Fatalf("text block missing: %+v", page.Blocks)
				}
			}
		})
	}
}

func fmtFixedOPF(viewport string, hasImage bool) string {
	meta := `<meta property="rendition:layout">pre-paginated</meta>`
	if viewport != "" {
		meta += `<meta property="rendition:viewport">` + viewport + `</meta>`
	}
	imgItem := ""
	if hasImage {
		imgItem = `<item id="img" href="Images/pic.png" media-type="image/png"/>`
	}
	return `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:fixed-fallback</dc:identifier>
    <dc:title>Fallback</dc:title><dc:language>zh-CN</dc:language>` + meta + `</metadata>
  <manifest><item id="page" href="page.xhtml" media-type="application/xhtml+xml"/>` + imgItem + `</manifest>
  <spine><itemref idref="page"/></spine>
</package>`
}

func fmtFixedPage(viewport, image string) string {
	meta := ""
	if viewport != "" {
		meta = `<meta name="viewport" content="` + viewport + `"/>`
	}
	body := `<p>Fallback text</p>`
	if image != "" {
		body = `<img src="Images/pic.png"/>`
	}
	return `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head>` + meta + `</head><body>` + body + `</body></html>`
}

func pngFixedImage(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func makeZipFromStrings(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
