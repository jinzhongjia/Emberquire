package epub

import "testing"

func TestRenditionGlobalAndItemOverrides(t *testing.T) {
	files := fixture()
	files["OPS/content.opf"] = `<package xmlns:dc="http://purl.org/dc/elements/1.1/" unique-identifier="bookid">` +
		`<metadata><dc:title>版式</dc:title><dc:language>zh</dc:language>` +
		`<meta property="rendition:layout">reflowable</meta>` +
		`<meta property="rendition:orientation">portrait</meta>` +
		`<meta property="rendition:spread">landscape</meta>` +
		`<meta property="rendition:flow">scrolled-doc</meta>` +
		`<meta property="rendition:viewport">width=600, height=800</meta></metadata>` +
		`<manifest><item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>` +
		`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/></manifest>` +
		`<spine page-progression-direction="rtl">` +
		`<itemref idref="one" properties="page-spread-left rendition:layout-pre-paginated rendition:orientation-landscape rendition:spread-both rendition:flow-paginated"/>` +
		`<itemref idref="two" properties="page-spread-center"/></spine></package>`
	book := openFiles(t, files)
	if book.Rendition.Layout != "reflowable" || book.Rendition.Orientation != "portrait" ||
		book.Rendition.Spread != "landscape" || book.Rendition.Flow != "scrolled-doc" ||
		book.Rendition.Viewport != "width=600, height=800" || book.Rendition.PageProgressionDirection != "rtl" {
		t.Fatalf("rendition: %+v", book.Rendition)
	}
	if len(book.SpineItems) != 2 {
		t.Fatalf("spine items: %+v", book.SpineItems)
	}
	first := book.SpineItems[0]
	if first.Layout != "pre-paginated" || first.Orientation != "landscape" || first.Spread != "both" ||
		first.Flow != "paginated" || first.PageSpread != "left" || first.Viewport != "width=600, height=800" {
		t.Fatalf("first item: %+v", first)
	}
	second := book.SpineItems[1]
	if second.Layout != "reflowable" || second.Orientation != "portrait" || second.Spread != "landscape" ||
		second.Flow != "scrolled-doc" || second.PageSpread != "center" {
		t.Fatalf("second item: %+v", second)
	}
}

func TestEffectiveLayoutAndSpread(t *testing.T) {
	files := fixture()
	files["OPS/content.opf"] = `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata>` +
		`<dc:title>有效版式</dc:title><dc:language>zh</dc:language>` +
		`<meta property="rendition:layout">pre-paginated</meta>` +
		`<meta property="rendition:spread">landscape</meta></metadata>` +
		`<manifest>` +
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>` +
		`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>` +
		`<item id="three" href="third.xhtml" media-type="application/xhtml+xml"/>` +
		`</manifest>` +
		`<spine>` +
		`<itemref idref="one"/>` +
		`<itemref idref="two" properties="rendition:layout-reflowable rendition:spread-none"/>` +
		`<itemref idref="three" properties="rendition:spread-both"/>` +
		`</spine></package>`
	files["OPS/third.xhtml"] = `<html><body><p>third</p></body></html>`
	book := openFiles(t, files)
	if len(book.SpineItems) != 3 {
		t.Fatalf("spine items = %d", len(book.SpineItems))
	}
	// Item without override inherits global pre-paginated and landscape.
	if got := book.SpineItems[0].EffectiveLayout(); got != "pre-paginated" {
		t.Fatalf("item0 layout = %q", got)
	}
	if got := book.SpineItems[0].EffectiveSpread(); got != "landscape" {
		t.Fatalf("item0 spread = %q", got)
	}
	// Itemref reflowable overrides global pre-paginated.
	if got := book.SpineItems[1].EffectiveLayout(); got != "reflowable" {
		t.Fatalf("item1 layout = %q, want reflowable override", got)
	}
	if got := book.SpineItems[1].EffectiveSpread(); got != "none" {
		t.Fatalf("item1 spread = %q, want none override", got)
	}
	if got := book.SpineItems[2].EffectiveLayout(); got != "pre-paginated" {
		t.Fatalf("item2 layout = %q", got)
	}
	if got := book.SpineItems[2].EffectiveSpread(); got != "both" {
		t.Fatalf("item2 spread = %q", got)
	}

	// Missing global layout defaults to reflowable; missing spread to auto.
	files2 := fixture()
	files2["OPS/content.opf"] = `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata>` +
		`<dc:title>默认版式</dc:title><dc:language>zh</dc:language></metadata>` +
		`<manifest><item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/></manifest>` +
		`<spine><itemref idref="one"/></spine></package>`
	book2 := openFiles(t, files2)
	if got := book2.SpineItems[0].EffectiveLayout(); got != "reflowable" {
		t.Fatalf("default layout = %q, want reflowable", got)
	}
	if got := book2.SpineItems[0].EffectiveSpread(); got != "auto" {
		t.Fatalf("default spread = %q, want auto", got)
	}
}

func TestRenditionNameContentMeta(t *testing.T) {
	files := fixture()
	files["OPS/content.opf"] = `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata>` +
		`<dc:title>版式</dc:title><dc:language>zh</dc:language>` +
		`<meta name="rendition:layout" content="pre-paginated"/>` +
		`<meta name="rendition:spread" content="both"/>` +
		`<meta property="rendition:unknown">ignored</meta>` +
		`</metadata><manifest><item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/></manifest>` +
		`<spine><itemref idref="one" properties="rendition:layout- page-spread-middle unknown-property"/></spine></package>`
	book := openFiles(t, files)
	if book.Rendition.Layout != "pre-paginated" || book.Rendition.Spread != "both" {
		t.Fatalf("rendition: %+v", book.Rendition)
	}
	if book.SpineItems[0].Layout != "pre-paginated" || book.SpineItems[0].PageSpread != "" {
		t.Fatalf("item: %+v", book.SpineItems[0])
	}
	if book.Rendition.PageProgressionDirection != "" {
		t.Fatalf("unexpected direction: %q", book.Rendition.PageProgressionDirection)
	}
}
