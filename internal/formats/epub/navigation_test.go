package epub

import (
	"strings"
	"testing"
)

func TestNavTOCLandmarksAndPageList(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title>导航</dc:title><dc:language>zh</dc:language>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`,
		`<itemref idref="one"/><itemref idref="two"/>`, "")
	files["OPS/nav.xhtml"] = `<html xmlns:epub="http://www.idpf.org/2007/ops"><body>` +
		`<nav epub:type="toc"><ol><li><a href="chapters/第一章.xhtml#start">第一章</a>` +
		`<ol><li><a href="second.xhtml#part">第二节</a></li></ol></li></ol></nav>` +
		`<nav epub:type="landmarks"><ol>` +
		`<li><a epub:type="bodymatter" href="chapters/第一章.xhtml#start">正文</a></li>` +
		`<li><a epub:type="cover" href="second.xhtml">封面</a></li>` +
		`</ol></nav>` +
		`<nav epub:type="page-list"><ol><li><a href="second.xhtml#p1">1</a></li></ol></nav>` +
		`</body></html>`
	book := openFiles(t, files)
	if len(book.TOC) != 2 {
		t.Fatalf("toc: %+v", book.TOC)
	}
	if book.TOC[0].Label != "第一章" || book.TOC[0].Index != 0 || book.TOC[0].Depth != 0 || book.TOC[0].Fragment != "start" {
		t.Fatalf("toc[0]: %+v", book.TOC[0])
	}
	if book.TOC[1].Label != "第二节" || book.TOC[1].Index != 1 || book.TOC[1].Depth != 1 || book.TOC[1].Fragment != "part" {
		t.Fatalf("toc[1]: %+v", book.TOC[1])
	}
	if len(book.Landmarks) != 2 || book.Landmarks[0].Label != "正文" || book.Landmarks[0].Type != "bodymatter" ||
		book.Landmarks[0].Index != 0 || book.Landmarks[0].Fragment != "start" ||
		book.Landmarks[1].Type != "cover" || book.Landmarks[1].Index != 1 || book.Landmarks[1].Fragment != "" {
		t.Fatalf("landmarks: %+v", book.Landmarks)
	}
	if len(book.PageList) != 1 || book.PageList[0].Label != "1" || book.PageList[0].Index != 1 || book.PageList[0].Fragment != "p1" {
		t.Fatalf("page list: %+v", book.PageList)
	}
}

func TestNCXPageListAndNavTarget(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title>导航</dc:title><dc:language>zh</dc:language>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`,
		`<itemref idref="one"/><itemref idref="two"/>`, "")
	files["OPS/content.opf"] = strings.Replace(files["OPS/content.opf"], `<spine>`, `<spine toc="ncx">`, 1)
	files["OPS/toc.ncx"] = `<ncx>` +
		`<navMap><navPoint><navLabel><text>第一章</text></navLabel><content src="chapters/第一章.xhtml#start"/>` +
		`<navPoint><navLabel><text>小节</text></navLabel><content src="second.xhtml#part"/></navPoint></navPoint></navMap>` +
		`<pageList><pageTarget type="normal"><navLabel><text>1</text></navLabel><content src="second.xhtml#p1"/></pageTarget></pageList>` +
		`<navList><navTarget class="bodymatter"><navLabel><text>正文</text></navLabel><content src="chapters/第一章.xhtml#body"/></navTarget></navList>` +
		`</ncx>`
	book := openFiles(t, files)
	if len(book.TOC) != 2 || book.TOC[0].Fragment != "start" || book.TOC[1].Fragment != "part" || book.TOC[1].Depth != 1 {
		t.Fatalf("toc: %+v", book.TOC)
	}
	if len(book.PageList) != 1 || book.PageList[0].Label != "1" || book.PageList[0].Index != 1 || book.PageList[0].Fragment != "p1" || book.PageList[0].Type != "normal" {
		t.Fatalf("page list: %+v", book.PageList)
	}
	if len(book.Landmarks) != 1 || book.Landmarks[0].Label != "正文" || book.Landmarks[0].Type != "bodymatter" || book.Landmarks[0].Fragment != "body" {
		t.Fatalf("landmarks: %+v", book.Landmarks)
	}
}

func TestEPUB2GuideLandmarks(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title>导航</dc:title><dc:language>zh</dc:language>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`,
		`<itemref idref="one"/><itemref idref="two"/>`,
		`<guide><reference type="cover" title="封面" href="second.xhtml"/>`+
			`<reference type="bodymatter" href="chapters/第一章.xhtml#body"/>`+
			`<reference type="toc" title="目录" href="../escape.xhtml"/></guide>`)
	book := openFiles(t, files)
	if len(book.Landmarks) != 2 {
		t.Fatalf("landmarks: %+v", book.Landmarks)
	}
	if book.Landmarks[0].Label != "封面" || book.Landmarks[0].Type != "cover" || book.Landmarks[0].Index != 1 {
		t.Fatalf("landmark[0]: %+v", book.Landmarks[0])
	}
	if book.Landmarks[1].Label != "bodymatter" || book.Landmarks[1].Type != "bodymatter" ||
		book.Landmarks[1].Index != 0 || book.Landmarks[1].Fragment != "body" {
		t.Fatalf("landmark[1]: %+v", book.Landmarks[1])
	}
}

func TestNavigationMalformedAndHostile(t *testing.T) {
	t.Run("malformed nav falls back to ncx", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>导航</dc:title><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`+
				`<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`,
			`<itemref idref="one"/>`, "")
		files["OPS/nav.xhtml"] = `<html><body><nav epub:type="toc"><ol><li>`
		files["OPS/toc.ncx"] = `<ncx><navMap><navPoint><navLabel><text>第一章</text></navLabel><content src="chapters/第一章.xhtml"/></navPoint></navMap></ncx>`
		book := openFiles(t, files)
		if len(book.TOC) != 1 || book.TOC[0].Label != "第一章" {
			t.Fatalf("toc: %+v", book.TOC)
		}
	})
	t.Run("deep nav ignored", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>导航</dc:title><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`,
			`<itemref idref="one"/>`, "")
		files["OPS/nav.xhtml"] = `<html><body><nav epub:type="toc">` +
			strings.Repeat("<ol><li>", 300) +
			`<a href="chapters/第一章.xhtml">第一章</a>` +
			strings.Repeat("</li></ol>", 300) +
			`</nav></body></html>`
		book := openFiles(t, files)
		if len(book.TOC) != 0 {
			t.Fatalf("deep nav should not be parsed: %+v", book.TOC)
		}
	})
	t.Run("external and non-spine nav links ignored", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>导航</dc:title><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`,
			`<itemref idref="one"/>`, "")
		files["OPS/nav.xhtml"] = `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol>` +
			`<li><a href="https://example.invalid/x">外链</a></li>` +
			`<li><a href="missing.xhtml">缺失</a></li>` +
			`<li><a href="chapters/第一章.xhtml#ok">有效</a></li>` +
			`</ol></nav></body></html>`
		book := openFiles(t, files)
		if len(book.TOC) != 1 || book.TOC[0].Label != "有效" || book.TOC[0].Fragment != "ok" {
			t.Fatalf("toc: %+v", book.TOC)
		}
	})
	t.Run("deep ncx ignored", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>导航</dc:title><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`,
			`<itemref idref="one"/>`, "")
		files["OPS/toc.ncx"] = `<ncx><navMap>` +
			strings.Repeat(`<navPoint><navLabel><text>章</text></navLabel><content src="chapters/第一章.xhtml"/>`, 200) +
			strings.Repeat(`</navPoint>`, 200) +
			`</navMap></ncx>`
		book := openFiles(t, files)
		if len(book.TOC) != 0 {
			t.Fatalf("deep ncx should be ignored: %+v", book.TOC)
		}
	})
	t.Run("malformed ncx ignored", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>导航</dc:title><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`,
			`<itemref idref="one"/>`, "")
		files["OPS/toc.ncx"] = `<ncx><navMap>`
		book := openFiles(t, files)
		if len(book.TOC) != 0 {
			t.Fatalf("malformed ncx should be ignored: %+v", book.TOC)
		}
	})
}
