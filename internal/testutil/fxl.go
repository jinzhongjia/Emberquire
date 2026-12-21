package testutil

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func fxlZip(t testing.TB, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if name == "mimetype" {
			h.Method = zip.Store
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func encodePNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func drawSevenSeg(img *image.RGBA, x, y, w, h int, digit int, col color.RGBA) {
	t := max(4, w/5)
	rect := func(x0, y0, x1, y1 int) {
		for yy := max(0, y0); yy < min(img.Bounds().Dy(), y1); yy++ {
			for xx := max(0, x0); xx < min(img.Bounds().Dx(), x1); xx++ {
				img.SetRGBA(xx, yy, col)
			}
		}
	}
	segs := map[[2]int]bool{}
	switch digit {
	case 1:
		segs[[2]int{1, 1}] = true
		segs[[2]int{2, 0}] = true
	case 2:
		segs[[2]int{0, 0}] = true
		segs[[2]int{0, 1}] = true
		segs[[2]int{1, 2}] = true
		segs[[2]int{2, 1}] = true
		segs[[2]int{2, 0}] = true
	case 3:
		segs[[2]int{0, 0}] = true
		segs[[2]int{2, 0}] = true
		segs[[2]int{1, 2}] = true
		segs[[2]int{2, 1}] = true
	case 4:
		segs[[2]int{0, 1}] = true
		segs[[2]int{1, 2}] = true
		segs[[2]int{2, 1}] = true
		segs[[2]int{2, 0}] = true
	case 5:
		segs[[2]int{0, 0}] = true
		segs[[2]int{0, 1}] = true
		segs[[2]int{1, 2}] = true
		segs[[2]int{2, 1}] = true
		segs[[2]int{2, 0}] = true
	case 6:
		segs[[2]int{0, 0}] = true
		segs[[2]int{0, 1}] = true
		segs[[2]int{1, 2}] = true
		segs[[2]int{2, 1}] = true
		segs[[2]int{2, 0}] = true
		segs[[2]int{1, 0}] = true
	}
	mid := y + h/2
	// horizontal segments: top, middle, bottom
	if segs[[2]int{0, 0}] {
		rect(x+t, y, x+w-t, y+t)
	}
	if segs[[2]int{1, 2}] {
		rect(x+t, mid-t/2, x+w-t, mid+t/2+1)
	}
	if segs[[2]int{2, 0}] {
		rect(x+t, y+h-t, x+w-t, y+h)
	}
	if segs[[2]int{0, 1}] {
		rect(x, y+t, x+t, mid)
	}
	if segs[[2]int{2, 1}] {
		rect(x+w-t, y+t, x+w, mid)
	}
	switch digit {
	case 1:
		rect(x+w/2-t/2, y, x+w/2+t/2, y+h)
	case 2:
		rect(x+w-t, mid, x+w, y+h-t)
	case 4:
		rect(x, y+t, x+t, mid)
		rect(x+w-t, mid, x+w, y+h)
		rect(x+w/2-t/2, y, x+w/2+t/2, y+h)
	case 6:
		rect(x, mid, x+t, y+h-t)
	case 3, 5:
		rect(x+w-t, y+t, x+w, mid)
	}
}

func comicPagePNG(index int, w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	palettes := [][2]color.RGBA{
		{{247, 240, 226, 255}, {214, 96, 77, 255}},
		{{232, 242, 245, 255}, {64, 122, 140, 255}},
		{{244, 236, 248, 255}, {135, 92, 150, 255}},
		{{237, 247, 232, 255}, {82, 140, 92, 255}},
		{{250, 240, 228, 255}, {196, 126, 52, 255}},
		{{238, 241, 250, 255}, {76, 94, 168, 255}},
	}
	pal := palettes[(index-1+len(palettes))%len(palettes)]
	paper, accent := pal[0], pal[1]
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := paper
			// subtle border
			if x < 10 || x >= w-10 || y < 10 || y >= h-10 {
				c = color.RGBA{38, 38, 44, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	// Manga-style panels.
	panel := func(x0, y0, x1, y1 int, col color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if x < 0 || x >= w || y < 0 || y >= h {
					continue
				}
				if x < x0+6 || x >= x1-6 || y < y0+6 || y >= y1-6 {
					img.SetRGBA(x, y, color.RGBA{30, 30, 36, 255})
				} else {
					img.SetRGBA(x, y, col)
				}
			}
		}
	}
	switch index % 3 {
	case 1:
		panel(40, 70, 560, 360, accent)
		panel(40, 390, 270, 820, color.RGBA{250, 246, 238, 255})
		panel(300, 390, 560, 820, color.RGBA{240, 220, 190, 255})
	case 2:
		panel(40, 70, 300, 460, accent)
		panel(320, 70, 560, 460, color.RGBA{245, 232, 214, 255})
		panel(40, 490, 560, 820, accent)
	default:
		panel(40, 70, 560, 500, color.RGBA{248, 242, 232, 255})
		panel(40, 530, 560, 820, accent)
	}
	// Draw a big page digit.
	drawSevenSeg(img, 420, 740, 90, 100, index, color.RGBA{28, 28, 34, 255})
	// Corner tab color stripe indicates page identity.
	stripe := accent
	for y := 0; y < 44; y++ {
		for x := 20; x < 220; x++ {
			img.SetRGBA(x, y+20, stripe)
		}
	}
	return encodePNGForTest(img)
}

var pngEncode = png.Encode

func encodePNGForTest(img image.Image) []byte {
	var buf bytes.Buffer
	_ = pngEncode(&buf, img)
	return buf.Bytes()
}

func pictureBackgroundPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Warm paper to soft blue-green gradient with a hill silhouette.
			r := uint8(246 - 30*y/h)
			g := uint8(240 - 16*y/h)
			b := uint8(226 + 14*y/h)
			if y > h*2/3 {
				// hill
				hill := h*2/3 - (x*h/5)/(w+1)
				if y > hill {
					r, g, b = uint8(170-40*y/h), uint8(196-30*y/h), uint8(168-20*y/h)
				}
			}
			// sun, checked via its bounding box so the circle is never clipped flat
			sunX, sunY, sunR := w*5/6, h/6, h/8
			if x >= sunX-sunR && x <= sunX+sunR && y >= sunY-sunR && y <= sunY+sunR {
				dx, dy := x-sunX, y-sunY
				if dx*dx+dy*dy < sunR*sunR {
					r, g, b = 245, 214, 150
				}
			}
			img.SetRGBA(x, y, color.RGBA{r, g, b, 255})
		}
	}
	return encodePNGForTest(img)
}

func pictureChartPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			img.SetRGBA(x, y, color.RGBA{252, 250, 244, 255})
		}
	}
	for i, hgt := range []int{80, 140, 110, 200, 160} {
		x0 := 40 + i*70
		for y := 270 - hgt; y < 270; y++ {
			for x := x0; x < x0+44; x++ {
				img.SetRGBA(x, y, color.RGBA{64, 112, 138, 255})
			}
		}
	}
	return encodePNGForTest(img)
}

// ComicFXLEPUB builds a fixed-layout, right-to-left picture-comic EPUB with
// page-spread markers and single-image pages (the quick bitmap path).
func ComicFXLEPUB(t testing.TB) []byte {
	t.Helper()
	const w, h = 600, 900
	files := map[string][]byte{
		"mimetype":               []byte("application/epub+zip"),
		"META-INF/container.xml": []byte(`<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`),
	}
	manifest := strings.Builder{}
	spine := strings.Builder{}
	nav := strings.Builder{}
	for i := 1; i <= 6; i++ {
		name := fmt.Sprintf("page%d.xhtml", i)
		imgName := fmt.Sprintf("page%d.png", i)
		manifest.WriteString(fmt.Sprintf(`<item id="p%d" href="Text/%s" media-type="application/xhtml+xml"/><item id="img%d" href="Images/%s" media-type="image/png"/>`, i, name, i, imgName))
		marker := ""
		switch i {
		case 1:
			marker = ` page-spread-right`
		case 2:
			marker = ` page-spread-left`
		case 3:
			marker = ` page-spread-right`
		case 4:
			marker = ` page-spread-left`
		case 5:
			marker = ` page-spread-center`
		}
		spine.WriteString(fmt.Sprintf(`<itemref idref="p%d" properties="%s"/>`, i, strings.TrimSpace(marker)))
		nav.WriteString(fmt.Sprintf(`<li><a href="Text/%s">第 %d 页</a></li>`, name, i))
		files["OPS/Text/"+name] = []byte(fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>第 %d 页</title><meta name="viewport" content="width=%d, height=%d"/></head><body style="margin:0"><div><img src="../Images/%s" alt="漫画第 %d 页"/></div></body></html>`, i, w, h, imgName, i))
		files["OPS/Images/"+imgName] = comicPagePNG(i, w, h)
	}
	files["OPS/book.opf"] = []byte(fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:emberquire-fxl-comic</dc:identifier>
    <dc:title>漫画固定版式</dc:title>
    <dc:creator>测试作者</dc:creator>
    <dc:language>zh-CN</dc:language>
    <meta property="rendition:layout">pre-paginated</meta>
    <meta property="rendition:spread">both</meta>
  </metadata>
  <manifest>%s<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest>
  <spine page-progression-direction="rtl">%s</spine>
</package>`, manifest.String(), spine.String()))
	files["OPS/nav.xhtml"] = []byte(fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol>%s</ol></nav></body></html>`, nav.String()))
	return fxlZip(t, files)
}

// PictureBookFXLEPUB builds a fixed-layout picture-book EPUB with absolute
// positioned text, a CSS background image and z-index layering.
func PictureBookFXLEPUB(t testing.TB) []byte {
	t.Helper()
	css := `html, body { margin: 0; padding: 0; }
body { width: 1000px; height: 700px; background-image: url("../Images/bg.png"); }
.behind { position: absolute; left: 5%; top: 8%; width: 70%; font-size: 18px; color: #8a8a8a; z-index: 1; }
.title { position: absolute; left: 8%; top: 10%; width: 60%; font-size: 44px; font-weight: bold; color: #2b3a4a; z-index: 3; }
.body { position: absolute; left: 10%; top: 28%; width: 42%; font-size: 22px; color: #33475b; z-index: 2; }
.foot { position: absolute; right: 40px; bottom: 30px; width: 220px; height: 24px; font-size: 16px; color: #5a6875; text-align: right; }
.art { position: absolute; left: 60%; top: 38%; width: 28%; height: 34%; z-index: 4; }
`
	artStyle := `position:absolute; left:60%; top:38%; width:28%; height:34%; z-index:4;`
	files := map[string][]byte{
		"mimetype":               []byte("application/epub+zip"),
		"META-INF/container.xml": []byte(`<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`),
		"OPS/book.opf": []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:emberquire-fxl-picturebook</dc:identifier>
    <dc:title>绘本固定版式</dc:title>
    <dc:creator>测试作者</dc:creator>
    <dc:language>zh-CN</dc:language>
    <meta property="rendition:layout">pre-paginated</meta>
    <meta property="rendition:spread">none</meta>
  </metadata>
  <manifest>
    <item id="css" href="Styles/book.css" media-type="text/css"/>
    <item id="bg" href="Images/bg.png" media-type="image/png"/>
    <item id="chart" href="Images/chart.png" media-type="image/png"/>
    <item id="p1" href="Text/page1.xhtml" media-type="application/xhtml+xml"/>
    <item id="p2" href="Text/page2.xhtml" media-type="application/xhtml+xml"/>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
  </manifest>
  <spine>
    <itemref idref="p1"/>
    <itemref idref="p2"/>
  </spine>
</package>`),
		"OPS/nav.xhtml":       []byte(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="Text/page1.xhtml">第一页</a></li><li><a href="Text/page2.xhtml">第二页</a></li></ol></nav></body></html>`),
		"OPS/Styles/book.css": []byte(css),
		"OPS/Text/page1.xhtml": []byte(fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>第一页</title><meta name="viewport" content="width=1000, height=700"/><link rel="stylesheet" type="text/css" href="../Styles/book.css"/></head>
<body>
  <p class="behind">z-index 1 底层阴影文字</p>
  <h1 class="title">月光下的绘本</h1>
  <p class="body">这是一个固定版式的绘本页面。文字使用绝对定位，字号随整页等比缩放，不会重新排版。<a href="page2.xhtml">翻到第二页</a></p>
  <p class="foot">第 1 页 · 1000 × 700</p>
  <div class="art" style="%s"><img src="../Images/chart.png" alt="图表"/></div>
</body></html>`, artStyle)),
		"OPS/Text/page2.xhtml": []byte(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>第二页</title><meta name="viewport" content="width=800px; height=600px"/></head>
<body>
  <div style="position:absolute; left:8%; top:10%; width:70%; font-size:40px;">第二页标题</div>
  <p style="position:absolute; right:32px; bottom:24px; width:240px; height:26px; font-size:18px; text-align:right;">右下角备注</p>
</body></html>`),
		"OPS/Images/bg.png":    pictureBackgroundPNG(1000, 700),
		"OPS/Images/chart.png": pictureChartPNG(),
	}
	return fxlZip(t, files)
}

// SVGFXLEPUB builds a single-page fixed-layout EPUB whose spine item is a
// standalone SVG content document with a script that must be stripped.
func SVGFXLEPUB(t testing.TB) []byte {
	t.Helper()
	svg := `<?xml version="1.0" encoding="utf-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 900 600" width="900" height="600" aria-label="矢量固定页">
  <script>alert("pwned")</script>
  <rect x="0" y="0" width="900" height="600" fill="#f5efe0"/>
  <rect x="60" y="60" width="780" height="480" rx="24" fill="#ffffff" stroke="#33475b" stroke-width="6"/>
  <circle cx="300" cy="300" r="130" fill="#f2b880" stroke="#33475b" stroke-width="5"/>
  <path d="M480 400 L620 200 L760 400 Z" fill="#8fb9a8" stroke="#33475b" stroke-width="5"/>
  <text x="450" y="520" font-size="34" text-anchor="middle" fill="#33475b">SVG Fixed Page</text>
</svg>`
	files := map[string][]byte{
		"mimetype":               []byte("application/epub+zip"),
		"META-INF/container.xml": []byte(`<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`),
		"OPS/book.opf": []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:emberquire-fxl-svg</dc:identifier>
    <dc:title>SVG 固定页</dc:title>
    <dc:creator>测试作者</dc:creator>
    <dc:language>zh-CN</dc:language>
    <meta property="rendition:layout">pre-paginated</meta>
    <meta property="rendition:spread">none</meta>
  </metadata>
  <manifest>
    <item id="svg" href="Images/page.svg" media-type="image/svg+xml" properties="svg"/>
  </manifest>
  <spine><itemref idref="svg"/></spine>
</package>`),
		"OPS/Images/page.svg": []byte(svg),
	}
	return fxlZip(t, files)
}

// MixedFXLEPUB mixes fixed-layout and reflowable spine items using itemref
// layout overrides over a reflowable global default.
func MixedFXLEPUB(t testing.TB) []byte {
	t.Helper()
	fixedA := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><meta name="viewport" content="width=600, height=800"/></head>
<body><p style="position:absolute; left:10%; top:12%; width:80%; font-size:36px;">固定第一页</p></body></html>`
	fixedB := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><meta name="viewport" content="width=600, height=800"/></head>
<body><p style="position:absolute; left:10%; top:12%; width:80%; font-size:36px;">固定第三页</p></body></html>`
	flow := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>流式章节</h1><p>这是流式章节的正文，用于验证固定版式与流式章节混排时在章节边界切换模式。</p></body></html>`
	files := map[string][]byte{
		"mimetype":               []byte("application/epub+zip"),
		"META-INF/container.xml": []byte(`<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`),
		"OPS/book.opf": []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:emberquire-fxl-mixed</dc:identifier>
    <dc:title>固定与流式混排</dc:title>
    <dc:creator>测试作者</dc:creator>
    <dc:language>zh-CN</dc:language>
    <meta property="rendition:layout">reflowable</meta>
    <meta property="rendition:spread">none</meta>
  </metadata>
  <manifest>
    <item id="a" href="Text/a.xhtml" media-type="application/xhtml+xml"/>
    <item id="b" href="Text/b.xhtml" media-type="application/xhtml+xml"/>
    <item id="c" href="Text/c.xhtml" media-type="application/xhtml+xml"/>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
  </manifest>
  <spine>
    <itemref idref="a" properties="rendition:layout-pre-paginated"/>
    <itemref idref="b"/>
    <itemref idref="c" properties="rendition:layout-pre-paginated"/>
  </spine>
</package>`),
		"OPS/nav.xhtml":    []byte(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="Text/a.xhtml">固定第一页</a></li><li><a href="Text/b.xhtml">流式章节</a></li><li><a href="Text/c.xhtml">固定第三页</a></li></ol></nav></body></html>`),
		"OPS/Text/a.xhtml": []byte(fixedA),
		"OPS/Text/b.xhtml": []byte(flow),
		"OPS/Text/c.xhtml": []byte(fixedB),
	}
	return fxlZip(t, files)
}
