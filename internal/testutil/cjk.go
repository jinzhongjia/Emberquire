package testutil

import (
	"archive/zip"
	"bytes"
	"io"
	"sort"
	"testing"
)

func simpleEPUB(t testing.TB, files map[string]string, opf, nav string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	write("mimetype", "application/epub+zip")
	write("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	write("OPS/content.opf", opf)
	if nav != "" {
		write("OPS/nav.xhtml", nav)
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		write("OPS/"+name, files[name])
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// VerticalEPUB is a Japanese vertical-rl book with no explicit
// page-progression-direction, so vertical-rl implies right-to-left paging.
func VerticalEPUB(t testing.TB) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
 <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
  <dc:identifier id="id">urn:uuid:vertical-epub</dc:identifier>
  <dc:title>竖排日文书</dc:title>
  <dc:language>ja</dc:language>
 </metadata>
 <manifest>
  <item id="css" href="book.css" media-type="text/css"/>
  <item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
 </manifest>
 <spine><itemref idref="c1"/></spine>
</package>`
	css := `html { writing-mode: vertical-rl; -epub-writing-mode: vertical-rl; }
body { font-family: "Hiragino Mincho ProN", "Songti SC", serif; line-height: 1.7; margin: 0; }
h1 { font-size: 1.6em; }
.combine { text-combine-upright: all; }
.digits { text-combine-upright: digits 2; }
p { text-indent: 1em; }`
	var body bytes.Buffer
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><link rel="stylesheet" type="text/css" href="book.css"/></head>
<body>
<h1>春はあけぼの</h1>
<p><ruby>春<rt>はる</rt></ruby>はあけぼの。やうやう白くなりゆく山ぎは、すこしあかりて、紫だちたる雲のほそくたなびきたる。夏は夜。月のころはさらなり、闇もなほ、蛍の多く飛びちがひたる。また、ただ一つ二つなど、ほのかにうち光りて行くもをかし。雨など降るもをかし。</p>
<p>秋は夕暮れ。夕日のさして山の端いと近うなりたるに、烏の寝どころへ行くとて、三つ四つ、二つ三つなど飛び急ぐさへあはれなり。まいて雁などの連ねたるが、いと小さく見ゆるは、いとをかし。日入り果てて、風の音、虫の音など、はたいふべきにあらず。</p>
<p>冬はつとめて。雪の降りたるは言ふべきにもあらず、霜のいと白きも、またさらでもいと寒きに、火など急ぎおこして、炭持て渡るも、いとつきづきし。</p>
<p>令和<span class="combine">二〇</span>年、<span class="digits">2026</span>年の記録。AI と 5G の時代。</p>
</body></html>`)
	nav := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="ch1.xhtml">春はあけぼの</a></li></ol></nav></body></html>`
	return simpleEPUB(t, map[string]string{"book.css": css, "ch1.xhtml": body.String()}, opf, nav)
}

// RubyEPUB exercises ruby base/rt/rp/rtc parsing and multiple rt layers.
func RubyEPUB(t testing.TB) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
 <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
  <dc:identifier id="id">urn:uuid:ruby-epub</dc:identifier>
  <dc:title>Ruby 注音示例</dc:title>
  <dc:language>ja</dc:language>
 </metadata>
 <manifest>
  <item id="css" href="book.css" media-type="text/css"/>
  <item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
 </manifest>
 <spine><itemref idref="c1"/></spine>
</package>`
	css := `body { font-family: "Hiragino Mincho ProN", "Songti SC", serif; line-height: 1.9; margin: 40px; }
h1 { text-align: center; }
p { font-size: 24px; text-indent: 2em; }`
	html := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><link rel="stylesheet" type="text/css" href="book.css"/></head>
<body>
<h1>Ruby 注音</h1>
<p><ruby>漢<rp>（</rp><rt>かん</rt><rp>）</rp>字<rp>（</rp><rt>じ</rt><rp>）</rp></ruby>の読み方。</p>
<p><ruby><rb>東</rb><rb>京</rb><rtc><rt>とう</rt><rt>きょう</rt></rtc></ruby>と<ruby>日本<rt>にほん</rt><rt>Nippon</rt></ruby>。</p>
<p><ruby><rb>光</rb><rt>ひかり</rt></ruby>と<ruby><rb>影</rb><rt>かげ</rt></ruby>、<ruby>桜<rt>さくら</rt></ruby>。</p>
</body></html>`
	nav := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="ch1.xhtml">Ruby 注音</a></li></ol></nav></body></html>`
	return simpleEPUB(t, map[string]string{"book.css": css, "ch1.xhtml": html}, opf, nav)
}

// ArabicEPUB has right-to-left Arabic and Hebrew paragraphs with mixed LTR
// runs and lang attributes.
func ArabicEPUB(t testing.TB) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
 <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
  <dc:identifier id="id">urn:uuid:arabic-epub</dc:identifier>
  <dc:title>كتاب عربي</dc:title>
  <dc:language>ar</dc:language>
 </metadata>
 <manifest>
  <item id="css" href="book.css" media-type="text/css"/>
  <item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
 </manifest>
 <spine><itemref idref="c1"/></spine>
</package>`
	css := `body { font-family: "Geeza Pro", "Noto Sans Arabic", "Arial", sans-serif; line-height: 1.9; margin: 40px; }
h1 { text-align: center; }
.ltr { direction: ltr; text-align: left; }
p { text-indent: 1.5em; }`
	html := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="ar" lang="ar" dir="rtl">
<head><link rel="stylesheet" type="text/css" href="book.css"/></head>
<body>
<h1>مرحبا بكم في عالم القراءة</h1>
<p dir="rtl" lang="ar">هذا كتاب عربي للقراءة على الشاشة، وهو يختبر اتجاه النص من اليمين إلى اليسار. اقرأ معنا الصفحة الأولى.</p>
<p dir="rtl" lang="ar">نص مختلط مع <span dir="ltr" lang="en">OpenAI 2026</span> داخل فقرة عربية، ثم يعود النص إلى العربية.</p>
<p dir="rtl" lang="he" xml:lang="he">שלום עולם, זהו טקסט בעברית עם <span dir="ltr" lang="en">Hello World</span> באמצע.</p>
<p class="ltr" lang="en" dir="ltr">Mixed paragraph: Arabic مرحبا and Hebrew שלום inside an English sentence.</p>
</body></html>`
	nav := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="ch1.xhtml">الفصل الأول</a></li></ol></nav></body></html>`
	return simpleEPUB(t, map[string]string{"book.css": css, "ch1.xhtml": html}, opf, nav)
}

// LinearSkipEPUB has a right-to-left page progression and a linear="no"
// chapter reachable from a link and the table of contents.
func LinearSkipEPUB(t testing.TB) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
 <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
  <dc:identifier id="id">urn:uuid:linear-skip-epub</dc:identifier>
  <dc:title>线性跳过书</dc:title>
  <dc:language>zh-CN</dc:language>
 </metadata>
 <manifest>
  <item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
  <item id="c2" href="ch2.xhtml" media-type="application/xhtml+xml"/>
  <item id="c3" href="ch3.xhtml" media-type="application/xhtml+xml"/>
  <item id="c4" href="ch4.xhtml" media-type="application/xhtml+xml"/>
  <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
 </manifest>
 <spine page-progression-direction="rtl">
  <itemref idref="c1"/>
  <itemref idref="c2" linear="no"/>
  <itemref idref="c3"/>
  <itemref idref="c4"/>
 </spine>
</package>`
	ch1 := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><body>
<h1>第一章 起点</h1>
<p>右栏第一段：这是线性阅读的第一章内容，按键应当从右向左推进。</p>
<p>左栏第二段：<a href="ch2.xhtml">跳转非线章节</a>可以到达线性之外的内容。</p>
<p>第三段：继续填充正文，让多栏分页出现清晰的左右两栏。</p>
</body></html>`
	ch2 := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><body>
<h1>非线章节</h1><p>这一章 linear=no，线性翻页时必须跳过，但内部链接和目录可以到达。</p>
</body></html>`
	ch3 := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><body>
<h1>第二章 继续</h1><p>线性阅读的下一章。</p>
</body></html>`
	ch4 := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><body>
<h1>第三章 结尾</h1><p>最后一章正文。</p>
</body></html>`
	nav := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol>
<li><a href="ch1.xhtml">第一章</a></li>
<li><a href="ch2.xhtml">非线章节</a></li>
<li><a href="ch3.xhtml">第二章</a></li>
<li><a href="ch4.xhtml">第三章</a></li>
</ol></nav></body></html>`
	return simpleEPUB(t, map[string]string{"ch1.xhtml": ch1, "ch2.xhtml": ch2, "ch3.xhtml": ch3, "ch4.xhtml": ch4}, opf, nav)
}
