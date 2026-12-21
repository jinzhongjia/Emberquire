package epubcfi

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

const samplePackage = `<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid">
  <metadata><dc:title>Title</dc:title></metadata>
  <manifest>
    <item id="chapter01" href="chapter01.xhtml" media-type="application/xhtml+xml"/>
    <item id="chapter02" href="chapter02.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref id="chap01ref" idref="chapter01"/>
    <itemref idref="chapter02"/>
  </spine>
</package>`

func TestParsePackageXMLSpinePath(t *testing.T) {
	pkg, err := ParsePackageXML([]byte(samplePackage))
	if err != nil {
		t.Fatal(err)
	}
	if pkg.SpineStep != 6 || len(pkg.Refs) != 2 {
		t.Fatalf("package = %+v", pkg)
	}
	if pkg.Refs[0].Step != 2 || pkg.Refs[0].ID != "chap01ref" || pkg.Refs[0].IDRef != "chapter01" {
		t.Fatalf("ref0 = %+v", pkg.Refs[0])
	}
	if pkg.Refs[1].Step != 4 || pkg.Refs[1].ID != "" || pkg.Refs[1].IDRef != "chapter02" {
		t.Fatalf("ref1 = %+v", pkg.Refs[1])
	}
	p, err := pkg.SpinePath(0)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.String(); got != "/6/2[chap01ref]" {
		t.Fatalf("spine path = %q", got)
	}
	p2, _ := pkg.SpinePath(1)
	if got := p2.String(); got != "/6/4" {
		t.Fatalf("spine path2 = %q", got)
	}
	if _, err := pkg.SpinePath(2); err == nil {
		t.Fatal("out of range spine path succeeded")
	}
	if _, err := ParsePackageXML([]byte(`<package/>`)); err == nil {
		t.Fatal("missing spine accepted")
	}
}

func parseDoc(t *testing.T, src string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestNodePathResolveRoundtrip(t *testing.T) {
	src := `<?xml version="1.0"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>T</title></head><body id="body01">
  <h1>Heading</h1>
  <p id="para05">xxx<em>yyy</em>0123456789</p>
  <p>Hello 😀 world<!-- comment -->!</p>
  <div>tail<span>nested</span>end</div>
</body></html>`
	doc := parseDoc(t, src)
	var textNodes []*html.Node
	var elems []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			textNodes = append(textNodes, n)
		}
		if n.Type == html.ElementNode {
			elems = append(elems, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(textNodes) == 0 || len(elems) == 0 {
		t.Fatal("empty document")
	}
	for _, node := range append(append([]*html.Node(nil), elems...), textNodes...) {
		offsets := []int{0}
		if node.Type == html.TextNode {
			l := UTF16Len(node.Data)
			offsets = []int{0, l}
			if l > 1 {
				offsets = append(offsets, 1, l/2, l-1)
			}
		}
		for _, off := range offsets {
			p, err := NodePath(doc, node, off)
			if err != nil {
				t.Fatalf("NodePath(%s,%d): %v", node.Data, off, err)
			}
			loc, corrected, err := ResolvePoint(doc, p)
			if err != nil {
				t.Fatalf("ResolvePoint(%s) for %s/%d: %v", p.String(), node.Data, off, err)
			}
			if node.Type == html.TextNode {
				// Adjacent text nodes around a comment share one chunk; the
				// canonical path for the resolved DOM point must match.
				again, err := NodePath(doc, loc.Node, loc.Offset)
				if err != nil {
					t.Fatalf("re-NodePath for %q/%d: %v", node.Data, off, err)
				}
				if again.String() != p.String() {
					t.Fatalf("roundtrip path mismatch for %q/%d: %q -> %q", node.Data, off, p.String(), again.String())
				}
			} else {
				if loc.Node != node || loc.Offset != off {
					t.Fatalf("element mismatch for %s/%d: %+v", node.Data, off, loc)
				}
			}
			if corrected.String() != p.String() {
				t.Fatalf("corrected path %q differs from %q", corrected.String(), p.String())
			}
		}
	}
}

func TestNodePathIncludesIDAssertionsAndElementSteps(t *testing.T) {
	doc := parseDoc(t, `<html><body id="body01"><p id="para05">xxx<em>yyy</em>0123456789</p><img id="svgimg" src="x" alt="abc"/></body></html>`)
	var body, para, em, img *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch nodeID(n) {
			case "body01":
				body = n
			case "para05":
				para = n
			case "svgimg":
				img = n
			}
			if strings.EqualFold(n.Data, "em") {
				em = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	p, err := NodePath(doc, para, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.String(); got != "/4[body01]/2[para05]" {
		t.Fatalf("para path = %q", got)
	}
	emPath, err := NodePath(doc, em, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := emPath.String(); got != "/4[body01]/2[para05]/2" {
		t.Fatalf("em path = %q", got)
	}
	imgPath, err := NodePath(doc, img, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := imgPath.String(); got != "/4[body01]/4[svgimg]:2" {
		t.Fatalf("img path = %q", got)
	}
	loc, _, err := ResolvePoint(doc, imgPath)
	if err != nil || loc.Node != img || loc.Offset != 2 {
		t.Fatalf("img resolve = %+v %v", loc, err)
	}
	_ = body
}

func TestResolveSpecExampleAndAssertions(t *testing.T) {
	doc := parseDoc(t, `<?xml version="1.0"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><title>…</title></head>
<body id="body01">
<p>…</p><p>…</p><p>…</p><p>…</p>
<p id="para05">xxx<em>yyy</em>0123456789</p>
<p>…</p><p>…</p>
<img id="svgimg" src="foo.svg" alt="…"/>
</body></html>`)
	// Content portion of epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/3:10).
	cfi := MustParse("epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/3:10)")
	content := cfi.Path.Indirection.Path
	loc, corrected, err := ResolvePoint(doc, *content)
	if err != nil {
		t.Fatal(err)
	}
	if !loc.IsText || loc.ChunkOffset != 10 || loc.Text != "0123456789" {
		t.Fatalf("loc = %+v", loc)
	}
	if loc.Node.Data != "0123456789" || loc.Offset != 10 {
		t.Fatalf("node/offset = %q/%d", loc.Node.Data, loc.Offset)
	}
	if corrected.String() != content.String() {
		t.Fatalf("corrected = %q", corrected.String())
	}
	// Reference just before yyy.
	before := MustParse("epubcfi(/6/4!/4[body01]/10[para05]/2/1:0)").Path.Indirection.Path
	loc, _, err = ResolvePoint(doc, *before)
	if err != nil || loc.Node.Data != "yyy" || loc.Offset != 0 {
		t.Fatalf("before yyy = %+v %v", loc, err)
	}
	// img element by id assertion.
	imgPath := MustParse("epubcfi(/6/4!/4[body01]/16[svgimg])").Path.Indirection.Path
	loc, _, err = ResolvePoint(doc, *imgPath)
	if err != nil || loc.Node == nil || nodeID(loc.Node) != "svgimg" || loc.IsText {
		t.Fatalf("img resolve = %+v %v", loc, err)
	}
	// Text location assertion validates and corrects within the chunk.
	good := MustParse("epubcfi(/6/4!/4/10[para05]/3:10[89,])").Path.Indirection.Path
	loc, _, err = ResolvePoint(doc, *good)
	if err != nil || loc.Offset != 10 {
		t.Fatalf("text assertion good = %+v %v", loc, err)
	}
	badOffset := MustParse("epubcfi(/6/4!/4/10[para05]/3:2[89,])").Path.Indirection.Path
	loc, corrected, err = ResolvePoint(doc, *badOffset)
	if err != nil {
		t.Fatalf("text assertion correction failed: %v", err)
	}
	if loc.Offset != 10 || *corrected.Offset.Char != 10 {
		t.Fatalf("corrected offset = %+v path=%s", loc, corrected.String())
	}
	// Non-matching text assertion returns an error (caller falls back).
	dst := MustParse("epubcfi(/6/4!/4/10[para05]/3:2[zz,])").Path.Indirection.Path
	if _, _, err := ResolvePoint(doc, *dst); err == nil {
		t.Fatal("mismatched text assertion resolved")
	}
}

func TestIDAssertionCorrectionAfterInsertedParagraph(t *testing.T) {
	doc := parseDoc(t, `<html><body><p>new first</p><p id="target">original text</p><p>last</p></body></html>`)
	// Stale CFI: before the insertion target was the second body child (/2).
	stale := MustParse("epubcfi(/6/2!/4/2[target]/1:3)").Path.Indirection.Path
	loc, corrected, err := ResolvePoint(doc, *stale)
	if err != nil {
		t.Fatal(err)
	}
	if !loc.IsText || loc.Text != "original text" || loc.Offset != 3 {
		t.Fatalf("loc = %+v", loc)
	}
	if got := corrected.String(); got != "/4/4[target]/1:3" {
		t.Fatalf("corrected = %q", got)
	}
	// Missing ID assertion fails.
	missing := MustParse("epubcfi(/6/2!/4/2[missing]/1:0)").Path.Indirection.Path
	if _, _, err := ResolvePoint(doc, *missing); err == nil {
		t.Fatal("missing id assertion resolved")
	}
}

func TestResolveVirtualAndErrors(t *testing.T) {
	doc := parseDoc(t, `<html><body>abc</body></html>`)
	loc, _, err := ResolvePoint(doc, *MustParse("epubcfi(/6/2!/4/0)").Path.Indirection.Path)
	if err != nil || !loc.Virtual {
		t.Fatalf("virtual /0: %+v %v", loc, err)
	}
	loc, _, err = ResolvePoint(doc, *MustParse("epubcfi(/6/2!/4/2)").Path.Indirection.Path)
	if err != nil || !loc.Virtual {
		t.Fatalf("virtual last: %+v %v", loc, err)
	}
	for _, bad := range []string{
		"epubcfi(/6/2!/4/3:0)",
		"epubcfi(/6/2!/4/1:99)",
		"epubcfi(/6/2!/4/1~2)",
		"epubcfi(/6/2!/4/2/1:0)",
	} {
		cfi := MustParse(bad)
		if _, _, err := ResolvePoint(doc, *cfi.Path.Indirection.Path); err == nil {
			t.Errorf("%s resolved unexpectedly", bad)
		}
	}
}
