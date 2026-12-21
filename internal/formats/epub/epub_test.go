package epub

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fixture() map[string]string {
	return map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OPS/content.opf":        `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>测试 &amp; 阅读</dc:title><dc:creator>作者</dc:creator><dc:language>zh-CN</dc:language></metadata><manifest><item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/><item id="two" href="second.xhtml" media-type="application/xhtml+xml"/><item id="css" href="style.css" media-type="text/css"/></manifest><spine><itemref idref="one"/><itemref idref="two"/></spine></package>`,
		"OPS/chapters/第一章.xhtml": `<html><body><h1>第一章</h1><p>你好，世界。</p></body></html>`,
		"OPS/second.xhtml":       `<html><body><p>第二章</p></body></html>`,
		"OPS/style.css":          `p { color: black }`,
	}
}

func TestOpenMetadataAndSpine(t *testing.T) {
	data := archive(t, fixture())
	book, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if book.Title != "测试 & 阅读" || book.Author != "作者" || len(book.Spine) != 2 || book.Spine[0] != "OPS/chapters/第一章.xhtml" {
		t.Fatalf("unexpected publication: %+v", book)
	}
	content, media, err := book.Resource(book.Spine[0])
	if err != nil || !strings.Contains(string(content), "你好") || media != "application/xhtml+xml" {
		t.Fatalf("resource: %s %s %v", content, media, err)
	}
}

func TestRejectMalformedPublications(t *testing.T) {
	cases := map[string]func(map[string]string){
		"missing container": func(f map[string]string) { delete(f, "META-INF/container.xml") },
		"invalid mimetype":  func(f map[string]string) { f["mimetype"] = "application/zip" },
		"no spine":          func(f map[string]string) { f["OPS/content.opf"] = `<package/>` },
		"missing chapter":   func(f map[string]string) { delete(f, "OPS/second.xhtml") },
		"traversal":         func(f map[string]string) { f["../outside"] = "secret" },
		"remote item": func(f map[string]string) {
			f["OPS/content.opf"] = strings.Replace(f["OPS/content.opf"], "second.xhtml", "https://example.invalid/chapter", 1)
		},
		"duplicate chapter": func(f map[string]string) {
			f["OPS/content.opf"] = strings.Replace(f["OPS/content.opf"], `id="two"`, `id="one"`, 1)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			files := fixture()
			mutate(files)
			data := archive(t, files)
			if _, err := Open(bytes.NewReader(data), int64(len(data))); err == nil {
				t.Fatal("accepted malformed EPUB")
			}
		})
	}
}

func TestResourcesAreManifestOnlyAndBounded(t *testing.T) {
	files := fixture()
	files["private.txt"] = "not in manifest"
	data := archive(t, files)
	book, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"private.txt", "../private.txt", "/OPS/second.xhtml", "META-INF/container.xml"} {
		if _, _, err := book.Resource(name); err == nil {
			t.Errorf("served %q", name)
		}
	}
}

func TestCover(t *testing.T) {
	png := "\x89PNG\r\n\x1a\nfake-png"
	cases := map[string]func(map[string]string) (wantMedia string, wantBytes string){
		"meta cover": func(f map[string]string) (string, string) {
			f["OPS/content.opf"] = strings.Replace(f["OPS/content.opf"], "</metadata>", `<meta name="cover" content="pic"/></metadata>`, 1)
			f["OPS/content.opf"] = strings.Replace(f["OPS/content.opf"], "</manifest>", `<item id="pic" href="cover.png" media-type="image/png"/></manifest>`, 1)
			f["OPS/cover.png"] = png
			return "image/png", png
		},
		"cover-image property": func(f map[string]string) (string, string) {
			f["OPS/content.opf"] = strings.Replace(f["OPS/content.opf"], "</manifest>", `<item id="pic" href="cover.jpg" media-type="image/jpeg" properties="nav cover-image"/></manifest>`, 1)
			f["OPS/cover.jpg"] = "jpeg-bytes"
			return "image/jpeg", "jpeg-bytes"
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			files := fixture()
			wantMedia, wantBytes := mutate(files)
			data := archive(t, files)
			book, err := Open(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			data, media, err := book.Cover()
			if err != nil || media != wantMedia || string(data) != wantBytes {
				t.Fatalf("cover: %q %q %v", media, data, err)
			}
		})
	}
	t.Run("no cover", func(t *testing.T) {
		data := archive(t, fixture())
		book, err := Open(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := book.Cover(); err == nil {
			t.Fatal("reported a cover that does not exist")
		}
	})
	t.Run("non raster cover ignored", func(t *testing.T) {
		files := fixture()
		files["OPS/content.opf"] = strings.Replace(files["OPS/content.opf"], "</manifest>", `<item id="pic" href="cover.svg" media-type="image/svg+xml" properties="cover-image"/></manifest>`, 1)
		files["OPS/cover.svg"] = "<svg/>"
		data := archive(t, files)
		book, err := Open(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := book.Cover(); err == nil {
			t.Fatal("served an SVG cover")
		}
	})
}

func TestTOC(t *testing.T) {
	t.Run("nav document", func(t *testing.T) {
		files := fixture()
		files["OPS/content.opf"] = strings.Replace(files["OPS/content.opf"], "</manifest>", `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest>`, 1)
		files["OPS/nav.xhtml"] = `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="chapters/第一章.xhtml">第一章</a><ol><li><a href="second.xhtml#part">第二节</a></li></ol></li></ol></nav></body></html>`
		data := archive(t, files)
		book, err := Open(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		want := []TOCEntry{{Label: "第一章", Index: 0, Depth: 0}, {Label: "第二节", Index: 1, Depth: 1, Fragment: "part"}}
		if len(book.TOC) != len(want) {
			t.Fatalf("toc: %+v", book.TOC)
		}
		for i, entry := range want {
			if book.TOC[i] != entry {
				t.Fatalf("toc[%d]: %+v", i, book.TOC[i])
			}
		}
	})
	t.Run("ncx fallback", func(t *testing.T) {
		files := fixture()
		files["OPS/content.opf"] = strings.Replace(files["OPS/content.opf"], "</manifest>", `<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/></manifest>`, 1)
		files["OPS/toc.ncx"] = `<ncx><navMap><navPoint><navLabel><text>第一章</text></navLabel><content src="chapters/第一章.xhtml"/><navPoint><navLabel><text>小节</text></navLabel><content src="second.xhtml"/></navPoint></navPoint></navMap></ncx>`
		data := archive(t, files)
		book, err := Open(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if len(book.TOC) != 2 || book.TOC[0].Label != "第一章" || book.TOC[0].Index != 0 || book.TOC[1].Label != "小节" || book.TOC[1].Index != 1 || book.TOC[1].Depth != 1 {
			t.Fatalf("toc: %+v", book.TOC)
		}
	})
	t.Run("no toc", func(t *testing.T) {
		data := archive(t, fixture())
		book, err := Open(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if len(book.TOC) != 0 {
			t.Fatalf("toc: %+v", book.TOC)
		}
	})
}

func FuzzOpen(f *testing.F) {
	f.Add([]byte("not a zip"))
	f.Add(archiveBytes(fixture()))
	{
		files := fixture()
		files["OPS/content.opf"] = strings.Replace(files["OPS/content.opf"], "</manifest>", `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest>`, 1)
		files["OPS/nav.xhtml"] = `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="chapters/第一章.xhtml#start">第一章</a></li></ol></nav><nav epub:type="landmarks"><ol><li><a epub:type="bodymatter" href="second.xhtml">正文</a></li></ol></nav><nav epub:type="page-list"><ol><li><a href="second.xhtml#p1">1</a></li></ol></nav></body></html>`
		f.Add(archiveBytes(files))
	}
	{
		files := fixture()
		files["OPS/content.opf"] = strings.Replace(files["OPS/content.opf"], "</manifest>", `<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/></manifest>`, 1)
		files["OPS/content.opf"] = strings.Replace(files["OPS/content.opf"], `<spine>`, `<spine toc="ncx">`, 1)
		files["OPS/toc.ncx"] = `<ncx><navMap><navPoint><navLabel><text>第一章</text></navLabel><content src="chapters/第一章.xhtml#start"/></navPoint></navMap><pageList><pageTarget type="normal"><navLabel><text>1</text></navLabel><content src="second.xhtml#p1"/></pageTarget></pageList><navList><navTarget><navLabel><text>正文</text></navLabel><content src="second.xhtml"/></navTarget></navList></ncx>`
		f.Add(archiveBytes(files))
	}
	{
		files := fixture()
		withOPF(files,
			`<dc:title id="t1">主标题</dc:title><meta refines="#t1" property="title-type">main</meta><dc:creator id="c1">作者</dc:creator><meta refines="#c1" property="display-seq">1</meta><dc:identifier id="bookid">urn:uuid:123e4567-e89b-12d3-a456-426614174000</dc:identifier><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/><item id="two" href="second.xhtml" media-type="application/xhtml+xml"/><item id="font" href="fonts/test.ttf" media-type="font/ttf"/>`,
			`<itemref idref="one" linear="no"/><itemref idref="two"/>`, "")
		files["OPS/fonts/test.ttf"] = strings.Repeat("x", 2000)
		files["META-INF/encryption.xml"] = `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/fonts/test.ttf"/></CipherData></EncryptedData></encryption>`
		f.Add(archiveBytes(files))
	}
	{
		files := fixture()
		files["META-INF/encryption.xml"] = `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>`
		f.Add(archiveBytes(files))
	}
	{
		files := fixture()
		files["META-INF/rights.xml"] = `<rights/>`
		f.Add(archiveBytes(files))
	}
	{
		files := fixture()
		withOPF(files,
			`<dc:title>标题</dc:title><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/><item id="dtb" href="legacy.dtb" media-type="application/x-dtbook+xml" fallback="one"/>`,
			`<itemref idref="dtb"/>`,
			`<guide><reference type="bodymatter" title="正文" href="chapters/第一章.xhtml#start"/></guide>`)
		files["OPS/legacy.dtb"] = `<dtb/>`
		f.Add(archiveBytes(files))
	}
	{
		files := fixture()
		files["META-INF/container.xml"] = strings.Repeat("<a>", 300) + strings.Repeat("</a>", 300)
		f.Add(archiveBytes(files))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			t.Skip()
		}
		_, _ = Open(bytes.NewReader(data), int64(len(data)))
	})
}
