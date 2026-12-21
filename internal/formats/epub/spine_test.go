package epub

import (
	"fmt"
	"strings"
	"testing"
)

func TestSpineLinearNoAndProperties(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title>书</dc:title><dc:language>zh</dc:language>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`,
		`<itemref idref="one" linear="no" properties="foo bar"/><itemref idref="two" linear="yes"/><itemref idref="one" linear="NO"/>`,
		"")
	book := openFiles(t, files)
	if len(book.Spine) != 3 || len(book.SpineItems) != 3 {
		t.Fatalf("spine: %v %+v", book.Spine, book.SpineItems)
	}
	if book.SpineItems[0].Linear || !book.SpineItems[1].Linear || book.SpineItems[2].Linear {
		t.Fatalf("linear flags: %+v", book.SpineItems)
	}
	if strings.Join(book.SpineItems[0].Properties, ",") != "foo,bar" || book.SpineItems[0].Path != "OPS/chapters/第一章.xhtml" || book.SpineItems[0].MediaType != "application/xhtml+xml" {
		t.Fatalf("first item: %+v", book.SpineItems[0])
	}
}

func TestSpineFallbackAndSVG(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title>书</dc:title><dc:language>zh</dc:language>`,
		`<item id="dtb" href="legacy.dtb" media-type="application/x-dtbook+xml" fallback="mid"/>`+
			`<item id="mid" href="legacy2.html" media-type="text/x-oeb1-document" fallback="xhtml"/>`+
			`<item id="xhtml" href="chapter.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="svg" href="page.svg" media-type="image/svg+xml"/>`,
		`<itemref idref="dtb"/><itemref idref="svg"/>`, "")
	files["OPS/legacy.dtb"] = `<dtb/>`
	files["OPS/legacy2.html"] = `<html/>`
	files["OPS/chapter.xhtml"] = `<html><body><p>回退章节</p></body></html>`
	files["OPS/page.svg"] = `<svg xmlns="http://www.w3.org/2000/svg"/>`
	book := openFiles(t, files)
	if len(book.Spine) != 2 || book.Spine[0] != "OPS/chapter.xhtml" || book.Spine[1] != "OPS/page.svg" {
		t.Fatalf("spine: %v", book.Spine)
	}
	if book.SpineItems[0].MediaType != "application/xhtml+xml" || book.SpineItems[1].MediaType != "image/svg+xml" {
		t.Fatalf("spine items: %+v", book.SpineItems)
	}
	data, media, err := book.Resource("OPS/page.svg")
	if err != nil || media != "image/svg+xml" || !strings.Contains(string(data), "<svg") {
		t.Fatalf("svg resource: %q %q %v", data, media, err)
	}
}

func TestSpineRejectsBadFallbacks(t *testing.T) {
	t.Run("cycle", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>书</dc:title><dc:language>zh</dc:language>`,
			`<item id="a" href="a.dtb" media-type="application/x-dtbook+xml" fallback="b"/>`+
				`<item id="b" href="b.dtb" media-type="application/x-dtbook+xml" fallback="a"/>`,
			`<itemref idref="a"/>`, "")
		files["OPS/a.dtb"] = `<dtb/>`
		files["OPS/b.dtb"] = `<dtb/>`
		err := openFilesErr(t, files)
		if !strings.Contains(err.Error(), "cycle") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("too deep", func(t *testing.T) {
		files := fixture()
		var manifest, refs strings.Builder
		const chain = 24
		for i := 0; i < chain; i++ {
			fmt.Fprintf(&manifest, `<item id="f%d" href="f%d.dtb" media-type="application/x-dtbook+xml" fallback="f%d"/>`, i, i, i+1)
			files[fmt.Sprintf("OPS/f%d.dtb", i)] = `<dtb/>`
		}
		fmt.Fprintf(&manifest, `<item id="f%d" href="chapter.xhtml" media-type="application/xhtml+xml"/>`, chain)
		files["OPS/chapter.xhtml"] = `<html/>`
		refs.WriteString(`<itemref idref="f0"/>`)
		withOPF(files, `<dc:title>书</dc:title><dc:language>zh</dc:language>`, manifest.String(), refs.String(), "")
		err := openFilesErr(t, files)
		if !strings.Contains(err.Error(), "deep") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("missing fallback target", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>书</dc:title><dc:language>zh</dc:language>`,
			`<item id="a" href="a.dtb" media-type="application/x-dtbook+xml" fallback="missing"/>`,
			`<itemref idref="a"/>`, "")
		files["OPS/a.dtb"] = `<dtb/>`
		if err := openFilesErr(t, files); !strings.Contains(err.Error(), "fallback") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	t.Run("unsupported spine media without fallback", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>书</dc:title><dc:language>zh</dc:language>`,
			`<item id="img" href="cover.png" media-type="image/png"/>`,
			`<itemref idref="img"/>`, "")
		files["OPS/cover.png"] = "png"
		if err := openFilesErr(t, files); err == nil {
			t.Fatal("expected error")
		}
	})
}
