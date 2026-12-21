package render

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func parseTestDoc(t *testing.T, src string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func findNodeByIDTest(doc *html.Node, id string) *html.Node {
	return findElementByID(doc, id)
}

func computeStyleForNode(sheet *cssSheet, target *html.Node) cssStyle {
	var chain []*html.Node
	for p := target.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode {
			chain = append([]*html.Node{p}, chain...)
		}
	}
	var ancestors []*html.Node
	var parent cssStyle
	for _, n := range append(chain, target) {
		parent = sheet.compute(n, ancestors, parent)
		ancestors = append(ancestors, n)
	}
	return parent
}

func matchSelectorTest(t *testing.T, selector, docSrc, targetID string) bool {
	t.Helper()
	sel, ok := parseSelector(selector)
	if !ok {
		t.Fatalf("parseSelector(%q) failed", selector)
	}
	doc := parseTestDoc(t, docSrc)
	n := findNodeByIDTest(doc, targetID)
	if n == nil {
		t.Fatalf("missing target #%s", targetID)
	}
	return matchSelector(sel, n, nil)
}

func TestSelectorMatchingTable(t *testing.T) {
	doc := `<html lang="en-US"><body>
<div id="outer" class="alpha beta" data-x="foo bar" data-lang="en-US" data-prefix="helloWorld">
  <p id="p1" class="alpha">one</p>
  <span id="s1" class="beta">two</span>
  <p id="p2" class="alpha beta" epub:type="chapter note" xml:lang="zh-CN">three</p>
  <p id="p3"></p>
  <section id="sec"><p id="deep">deep</p></section>
  <ul id="list"><li id="li1">a</li><li id="li2">b</li><li id="li3">c</li><li id="li4">d</li></ul>
  <div id="empty"></div>
  <div id="ws">   </div>
</div>
</body></html>`
	cases := []struct {
		sel, id string
		want    bool
	}{
		{"p", "p1", true},
		{"div", "p1", false},
		{"*", "p1", true},
		{"#p2", "p2", true},
		{".alpha.beta", "p2", true},
		{"p.alpha.beta", "p2", true},
		{"p.alpha.gamma", "p2", false},
		{"div p", "deep", true},
		{"body p", "deep", true},
		{"section > p", "deep", true},
		{"div > p", "deep", false},
		{"#p1 + span", "s1", true},
		{"#p1 + p", "s1", false},
		{"#p1 ~ p", "p2", true},
		{"#p1 ~ p", "s1", false},
		{"#p1 ~ #p3", "p3", true},
		{"[data-x]", "outer", true},
		{"[data-x='foo bar']", "outer", true},
		{"[data-x~=bar]", "outer", true},
		{"[data-x~=fo]", "outer", false},
		{"[data-lang|=en]", "outer", true},
		{"[data-lang|=en-US]", "outer", true},
		{"[data-prefix^=hello]", "outer", true},
		{"[data-prefix$=World]", "outer", true},
		{"[data-prefix*=loWo]", "outer", true},
		{"[data-prefix^=Hello i]", "outer", true},
		{"[data-prefix^=Hello]", "outer", false},
		{"[epub|type]", "p2", true},
		{"[epub|type~=chapter]", "p2", true},
		{"[epub:type~='note']", "p2", true},
		{"[epub|type=chapter]", "p2", false},
		{"[type]", "p2", false},
		{"li:first-child", "li1", true},
		{"li:first-child", "li2", false},
		{"li:last-child", "li4", true},
		{"li:last-child", "li3", false},
		{"li:only-child", "li1", false},
		{"#p1:only-child", "p1", false},
		{"span:only-child", "s1", false},
		{"li:nth-child(2)", "li2", true},
		{"li:nth-child(2n)", "li2", true},
		{"li:nth-child(2n)", "li3", false},
		{"li:nth-child(odd)", "li3", true},
		{"li:nth-child(even)", "li4", true},
		{"li:nth-child(2n+1)", "li1", true},
		{"li:nth-child(2n - 1)", "li3", true},
		{"li:nth-child(-n+2)", "li1", true},
		{"li:nth-child(-n+2)", "li3", false},
		{"p:nth-of-type(2)", "p2", true},
		{"p:nth-of-type(2)", "p1", false},
		{"p:not(.beta)", "p1", true},
		{"p:not(.beta)", "p2", false},
		{"p:not(.beta, .gamma)", "p2", false},
		{":root", "outer", false},
		{":root", "p1", false},
		{"div:empty", "empty", true},
		{"div:empty", "ws", false},
		{":lang(en)", "p1", true},
		{":lang(zh)", "p2", true},
		{":lang(zh)", "p1", false},
		{"p:lang(zh-CN)", "p2", true},
	}
	for _, tc := range cases {
		if got := matchSelectorTest(t, tc.sel, doc, tc.id); got != tc.want {
			t.Errorf("selector %q on #%s = %v, want %v", tc.sel, tc.id, got, tc.want)
		}
	}
	if !matchSelectorTest(t, ":root", `<html><body><p id="x">a</p></body></html>`, "x") == false {
		t.Fatal("unexpected root match")
	}
	docRoot := parseTestDoc(t, `<html id="root"><body><p id="x">a</p></body></html>`)
	rootSel, ok := parseSelector(":root")
	if !ok || !matchSelector(rootSel, findNodeByIDTest(docRoot, "root"), nil) {
		t.Fatal(":root should match html")
	}
	onlyDoc := parseTestDoc(t, `<ul><li id="only">x</li></ul>`)
	onlySel, ok := parseSelector("li:only-child")
	if !ok || !matchSelector(onlySel, findNodeByIDTest(onlyDoc, "only"), nil) {
		t.Fatal(":only-child should match sole li")
	}
}

func TestSelectorSpecificityAndParsing(t *testing.T) {
	cases := []struct {
		sel      string
		a, b, c  int
		ok       bool
		pseudoEl string
	}{
		{"p", 0, 0, 1, true, ""},
		{"*", 0, 0, 0, true, ""},
		{"#id .a p", 1, 1, 1, true, ""},
		{"div#a.b[attr]:first-child", 1, 3, 1, true, ""},
		{":not(#x)", 1, 0, 0, true, ""},
		{":not(.a, #b)", 1, 0, 0, true, ""},
		{"p::first-letter", 0, 0, 2, true, "first-letter"},
		{"p:first-line", 0, 0, 2, true, "first-line"},
		{"p::before", 0, 0, 0, false, ""},
		{"p:hover", 0, 0, 0, false, ""},
		{"p > ", 0, 0, 0, false, ""},
		{"", 0, 0, 0, false, ""},
	}
	for _, tc := range cases {
		sel, ok := parseSelector(tc.sel)
		if ok != tc.ok {
			t.Errorf("parseSelector(%q) ok=%v want %v", tc.sel, ok, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		if sel.specificity.a != tc.a || sel.specificity.b != tc.b || sel.specificity.c != tc.c {
			t.Errorf("specificity %q = (%d,%d,%d), want (%d,%d,%d)", tc.sel, sel.specificity.a, sel.specificity.b, sel.specificity.c, tc.a, tc.b, tc.c)
		}
		if sel.pseudoElement != tc.pseudoEl {
			t.Errorf("pseudo-element %q = %q, want %q", tc.sel, sel.pseudoElement, tc.pseudoEl)
		}
	}
	pseudoSheet := parseCSS(`p::first-letter { font-size: 2em; }`)
	if !pseudoSheet.hasPseudo("first-letter") {
		t.Fatal("first-letter rule not stored")
	}
	sheet := parseCSS(`a { color: red } unknown::thing { color: red } b, p::before { color: red } c { color: blue }`)
	if len(sheet.rules) != 2 {
		t.Fatalf("invalid selector rules should be dropped, got %d rules", len(sheet.rules))
	}
}

func (s *cssSheet) hasPseudo(pseudo string) bool {
	for _, r := range s.pseudoRules {
		if r.selector.pseudoElement == pseudo {
			return true
		}
	}
	return false
}

func TestCascadeOrderImportanceInlineAndInheritance(t *testing.T) {
	doc := parseTestDoc(t, `<html><body>
<p id="a" class="x" style="color:#00aa00; font-style: italic">a</p>
<p id="b" class="x">b</p>
<p id="c" style="color:#123456 !important">c</p>
<p id="d" class="y">d</p>
<div id="parent"><span id="child">child</span></div>
<span id="root">root</span>
</body></html>`)
	sheet := parseCSS(`
		body { color: #111111; font-weight: bold; line-height: 1.6; margin-top: 12px; letter-spacing: 0.1em; }
		p { color: #222222; font-style: normal; }
		#a { color: #333333; font-style: normal; }
		.x { color: #444444; }
		p.x { color: #555555; }
		#b { color: #666666 !important; }
		#c { color: #777777 !important; }
		div p { color: #888888; }
		#parent { color: #0a0a0a; margin-top: 20px; border-top: 2px solid #000000; }
	`)
	a := computeStyleForNode(&sheet, findNodeByIDTest(doc, "a"))
	if a.textColor.hex() != "#00aa00" || !a.italic {
		t.Fatalf("inline style should win: color=%s italic=%v", a.textColor.hex(), a.italic)
	}
	b := computeStyleForNode(&sheet, findNodeByIDTest(doc, "b"))
	if b.textColor.hex() != "#666666" {
		t.Fatalf("!important should win: %s", b.textColor.hex())
	}
	c := computeStyleForNode(&sheet, findNodeByIDTest(doc, "c"))
	if c.textColor.hex() != "#123456" {
		t.Fatalf("inline !important should beat stylesheet !important: %s", c.textColor.hex())
	}
	d := computeStyleForNode(&sheet, findNodeByIDTest(doc, "d"))
	if d.textColor.hex() != "#222222" {
		t.Fatalf("tag selector should beat body: %s", d.textColor.hex())
	}
	// specificity order
	specDoc := parseTestDoc(t, `<p id="s" class="c">x</p>`)
	specSheet := parseCSS(`p { color:#111111 } .c { color:#222222 } #s { color:#333333 } p.c { color:#444444 }`)
	st := computeStyleForNode(&specSheet, findNodeByIDTest(specDoc, "s"))
	if st.textColor.hex() != "#333333" {
		t.Fatalf("highest specificity should win: %s", st.textColor.hex())
	}
	orderSheet := parseCSS(`p { color:#111111 } p { color:#222222 }`)
	st = computeStyleForNode(&orderSheet, findNodeByIDTest(specDoc, "s"))
	if st.textColor.hex() != "#222222" {
		t.Fatalf("later source order should win: %s", st.textColor.hex())
	}

	// Inheritance: inherited properties flow, non-inherited do not.
	child := computeStyleForNode(&sheet, findNodeByIDTest(doc, "child"))
	if !child.hasColor || child.textColor.hex() != "#0a0a0a" {
		t.Fatalf("child should inherit color: %+v", child.textColor)
	}
	if !child.hasBold || !child.bold || !child.hasLineHeight || child.lineHeight != 1.6 || !child.hasLetterSpacing || child.letterSpacing != 0.1 {
		t.Fatalf("child should inherit typography: %+v", child)
	}
	if child.marginTop != 0 || child.borderTopWidth != 0 {
		t.Fatalf("child must not inherit margin/border: margin=%v border=%v", child.marginTop, child.borderTopWidth)
	}

	// inherit / initial / unset
	kwDoc := parseTestDoc(t, `<body><div id="p"><span id="i">i</span><span id="init">in</span><span id="un">u</span></div></body>`)
	kwSheet := parseCSS(`
		#p { color: #112233; font-style: italic; margin-top: 14px; }
		#i { color: inherit; font-style: inherit; margin-top: inherit; }
		#init { color: initial; font-style: initial; margin-top: initial; }
		#un { color: unset; font-style: unset; margin-top: unset; }
	`)
	pStyle := computeStyleForNode(&kwSheet, findNodeByIDTest(kwDoc, "p"))
	if pStyle.marginTop != 14 || !pStyle.italic {
		t.Fatalf("parent style: %+v", pStyle)
	}
	iStyle := computeStyleForNode(&kwSheet, findNodeByIDTest(kwDoc, "i"))
	if iStyle.textColor.hex() != "#112233" || !iStyle.italic || iStyle.marginTop != 14 {
		t.Fatalf("inherit keyword failed: %+v", iStyle)
	}
	initStyle := computeStyleForNode(&kwSheet, findNodeByIDTest(kwDoc, "init"))
	if initStyle.hasColor || initStyle.italic || initStyle.marginTop != 0 {
		t.Fatalf("initial keyword failed: %+v", initStyle)
	}
	unStyle := computeStyleForNode(&kwSheet, findNodeByIDTest(kwDoc, "un"))
	if !unStyle.hasColor || unStyle.textColor.hex() != "#112233" || !unStyle.italic || unStyle.marginTop != 0 {
		t.Fatalf("unset keyword failed: %+v", unStyle)
	}
}

func TestAtRulesMediaSupportsFontFaceAndLimits(t *testing.T) {
	sheet := parseCSS(`
		@charset "utf-8";
		@namespace epub url(http://www.idpf.org/2007/ops);
		@page { margin: 1cm; }
		@media screen { .screen { color: #000001 } }
		@media all { .all { color: #000002 } }
		@media print { .print { color: #000003 } }
		@media amzn-kf8 { .kf8 { color: #000004 } }
		@media amzn-mobi { .mobi { color: #000005 } }
		@media screen and (min-width: 600px) { .wide { color: #000006 } }
		@media screen and (max-width: 500px) { .narrow { color: #000007 } }
		@media (min-width: 50em) { .emwide { color: #000008 } }
		@media screen and (max-width: 60em) { .emok { color: #000009 } }
		@supports (color: red) { .sup1 { color: #00000a } }
		@supports (display: grid) { .sup2 { color: #00000b } }
		@supports not (display: grid) { .sup3 { color: #00000c } }
		@supports (margin: 1px) and (color: blue) { .sup4 { color: #00000d } }
		@font-face { font-family: "Book Font"; src: url(fonts/book.woff2) format("woff2"); font-weight: 700; font-style: italic; unicode-range: U+0-FF; }
	`)
	// Expected rules: screen, all, wide, emok, sup1, sup3, sup4 = 7
	if len(sheet.rules) != 7 {
		var names []string
		for _, r := range sheet.rules {
			names = append(names, fmt.Sprint(r.selector))
		}
		t.Fatalf("expected 7 rules after at-rule evaluation, got %d: %v", len(sheet.rules), names)
	}
	if len(sheet.fontFaces) != 1 {
		t.Fatalf("font-face count = %d", len(sheet.fontFaces))
	}
	ff := sheet.fontFaces[0]
	if ff.Family != "Book Font" || !strings.Contains(ff.Src, "book.woff2") || ff.Weight != "700" || ff.Style != "italic" {
		t.Fatalf("font-face = %+v", ff)
	}

	// Rules with pseudo-elements are stored separately and do not leak.
	pseudoSheet := parseCSS(`p { color: #111111 } p::first-letter { color: #222222 } p::first-line { color: #333333 }`)
	if len(pseudoSheet.rules) != 1 || len(pseudoSheet.pseudoRules) != 2 {
		t.Fatalf("pseudo rule split: normal=%d pseudo=%d", len(pseudoSheet.rules), len(pseudoSheet.pseudoRules))
	}

	// Rule count cap.
	var big strings.Builder
	for i := 0; i < maxCSSRules+500; i++ {
		fmt.Fprintf(&big, ".r%d { margin-top: 1px }\n", i)
	}
	capped := parseCSS(big.String())
	if capped.ruleCount() > maxCSSRules {
		t.Fatalf("rule cap exceeded: %d", capped.ruleCount())
	}
	if capped.ruleCount() < maxCSSRules {
		t.Fatalf("rule cap too low: %d", capped.ruleCount())
	}

	// Selector complexity cap: too many combinators is dropped, simple rule kept.
	longSel := strings.Repeat("div ", 40) + "p"
	complex := parseCSS(longSel + "{ color: red } p { color: blue }")
	if len(complex.rules) != 1 {
		t.Fatalf("complex selector should be dropped: %d rules", len(complex.rules))
	}

	// Stylesheet size cap.
	huge := "a { color: red } " + strings.Repeat(" ", maxStylesheetBytes) + " b { color: blue }"
	sizeCapped := parseCSS(huge)
	if len(sizeCapped.rules) != 1 {
		t.Fatalf("stylesheet size cap: got %d rules", len(sizeCapped.rules))
	}
}

func makeImportEPUB(t *testing.T, cssFiles map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	write("mimetype", "application/epub+zip")
	write("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	var manifest strings.Builder
	var order []string
	for name := range cssFiles {
		order = append(order, name)
	}
	// Deterministic manifest order.
	for i := 0; i < len(order); i++ {
		for j := i + 1; j < len(order); j++ {
			if order[j] < order[i] {
				order[i], order[j] = order[j], order[i]
			}
		}
	}
	for i, name := range order {
		fmt.Fprintf(&manifest, `<item id="css%d" href="%s" media-type="text/css"/>`, i, name)
		write("OEBPS/"+name, cssFiles[name])
	}
	write("OEBPS/content.opf", fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:css-import-test</dc:identifier>
    <dc:title>CSS Import Test</dc:title>
    <dc:language>en</dc:language>
  </metadata>
  <manifest>
    %s
    <item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="c1"/></spine>
</package>`, manifest.String()))
	write("OEBPS/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head>
  <link rel="stylesheet" type="text/css" href="Styles/main.css"/>
  <style>@import "inline-import.css";</style>
</head>
<body><p id="target">imported paragraph text</p></body>
</html>`)
	if _, ok := cssFiles["Styles/main.css"]; !ok {
		// allow caller to supply main.css; this fallback keeps helper friendly
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCSSImportManifestCycleAndDepth(t *testing.T) {
	files := map[string]string{
		"Styles/main.css":    `@import url("base.css"); @import "cycle-a.css"; p { text-indent: 1em }`,
		"Styles/base.css":    `@import "nested.css"; p { margin-top: 10px }`,
		"Styles/nested.css":  `p { margin-bottom: 7px }`,
		"Styles/cycle-a.css": `@import "cycle-b.css"; p { letter-spacing: 0.1em }`,
		"Styles/cycle-b.css": `@import "cycle-a.css"; p { word-spacing: 0.2em }`,
	}
	data := makeImportEPUB(t, files)
	lib, storage, id := imported(t, "epub", data)
	session, err := Open(context.Background(), lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Blocks) != 1 {
		t.Fatalf("blocks = %+v", page.Blocks)
	}
	b := page.Blocks[0]
	if b.MarginTop != 10 || b.MarginBottom != 7 || b.Indent != 1 || b.LetterSpacing != 0.1 || b.WordSpacing != 0.2 {
		t.Fatalf("imported cascade not applied: %+v", b)
	}

	// Import depth cap: main imports l0 ... l8. l7 is at depth 8 and its
	// rule applies; l8 is beyond maxCSSImportDepth and is ignored.
	files2 := map[string]string{}
	files2["Styles/main.css"] = `@import "l0.css";`
	for i := 0; i <= 6; i++ {
		files2[fmt.Sprintf("Styles/l%d.css", i)] = fmt.Sprintf("@import \"l%d.css\";", i+1)
	}
	files2["Styles/l7.css"] = `@import "l8.css"; p { letter-spacing: 0.1em }`
	files2["Styles/l8.css"] = `p { letter-spacing: 0.9em }`
	files2["inline-import.css"] = `p { margin-left: 3px }`
	data2 := makeImportEPUB(t, files2)
	lib2, storage2, id2 := imported(t, "epub", data2)
	session2, err := Open(context.Background(), lib2, storage2, id2)
	if err != nil {
		t.Fatal(err)
	}
	defer session2.Close()
	page2, err := session2.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Blocks) != 1 {
		t.Fatalf("depth blocks = %+v", page2.Blocks)
	}
	if page2.Blocks[0].LetterSpacing != 0.1 {
		t.Fatalf("import depth cap: letterSpacing = %v, want 0.1", page2.Blocks[0].LetterSpacing)
	}
	_ = data
}

func styleSession(theme string, publisher bool) *Session {
	return &Session{
		readerTheme:     theme,
		publisherStyles: publisher,
		publisherFonts:  true,
		readerBg:        readerThemeBackground(theme),
		hasReaderBg:     true,
	}
}

func TestCSSPropertyMappingToNativeBlocksAndSpans(t *testing.T) {
	doc := `<html><head><style>
		.p { color: #1a4d8f; background-color: #e6f0ff; line-height: 1.6; letter-spacing: 0.1em; word-spacing: 0.2em;
		     text-transform: uppercase; text-decoration: underline line-through; font-variant: small-caps;
		     white-space: pre-wrap; text-align-last: justify; direction: ltr; hyphens: auto; font-family: "Georgia", serif; }
		.b { border: 2px solid #224466; padding: 4px 6px 8px 10px; margin: 12px 3px 9px 5px; page-break-before: always; break-inside: avoid; }
		.v { vertical-align: super; font-style: italic; font-weight: bold; }
		.fl { float: right; width: 40px; }
		.rejected { color: #dddddd; background-color: #111111; }
	</style></head><body>
	<p class="p">styled paragraph</p>
	<p class="b">box paragraph</p>
	<p>super<span class="v">2</span></p>
	<p class="rejected">rejected colors</p>
	<svg class="fl" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>
	</body></html>`
	sess := styleSession("light", true)
	blocks := extractBlocksWithOptions([]byte(doc), "", sess, extractOptions{})
	byText := map[string]NativeBlock{}
	for _, b := range blocks {
		byText[b.Text] = b
	}
	p, ok := byText["styled paragraph"]
	if !ok {
		t.Fatalf("missing styled paragraph: %+v", blocks)
	}
	if p.TextColor != "#1a4d8f" || p.BackgroundColor != "#e6f0ff" {
		t.Fatalf("colors = %q / %q", p.TextColor, p.BackgroundColor)
	}
	if p.LineHeight != 1.6 || p.LetterSpacing != 0.1 || p.WordSpacing != 0.2 {
		t.Fatalf("typography metrics = lh:%v ls:%v ws:%v", p.LineHeight, p.LetterSpacing, p.WordSpacing)
	}
	if p.TextTransform != "uppercase" || p.SmallCaps != true || p.WhiteSpace != "pre-wrap" || p.TextAlignLast != "justify" || p.Direction != "ltr" || p.Hyphens != "auto" || p.FontFamily != "serif" {
		t.Fatalf("text properties = %+v", p)
	}
	if len(p.Spans) == 0 || !p.Spans[0].Underline || !p.Spans[0].Strikethrough || p.Spans[0].Color != "#1a4d8f" || !p.Spans[0].SmallCaps {
		t.Fatalf("span decoration/color = %+v", p.Spans)
	}

	box := byText["box paragraph"]
	if box.BorderTopWidth != 2 || box.BorderRightWidth != 2 || box.BorderBottomWidth != 2 || box.BorderLeftWidth != 2 {
		t.Fatalf("border widths = %+v", box)
	}
	if box.BorderTopStyle != "solid" || box.BorderTopColor != "#224466" {
		t.Fatalf("border style/color = %q %q", box.BorderTopStyle, box.BorderTopColor)
	}
	if box.PaddingTop != 4 || box.PaddingRight != 6 || box.PaddingBottom != 8 || box.PaddingLeft != 10 {
		t.Fatalf("padding = %+v", box)
	}
	if box.MarginTop != 12 || box.MarginRight != 3 || box.MarginBottom != 9 || box.MarginLeft != 5 {
		t.Fatalf("margins = %+v", box)
	}
	if box.PageBreakBefore != "always" || box.BreakInside != "avoid" {
		t.Fatalf("breaks = %q %q", box.PageBreakBefore, box.BreakInside)
	}

	sup, ok := byText["super2"]
	if !ok {
		t.Fatalf("missing super block: %+v", byText)
	}
	var supSpan *NativeSpan
	for i := range sup.Spans {
		if sup.Spans[i].Text == "2" {
			supSpan = &sup.Spans[i]
		}
	}
	if supSpan == nil || !supSpan.Sup || supSpan.VerticalAlign != "super" || !supSpan.Italic || !supSpan.Bold {
		t.Fatalf("vertical-align span = %+v (spans %+v)", supSpan, sup.Spans)
	}

	rej := byText["rejected colors"]
	if rej.TextColor != "" || rej.BackgroundColor != "" {
		t.Fatalf("low contrast colors should be rejected: %q / %q", rej.TextColor, rej.BackgroundColor)
	}
	// When publisher styles are off, even high-contrast colors are ignored.
	offBlocks := extractBlocksWithOptions([]byte(doc), "", styleSession("light", false), extractOptions{})
	for _, b := range offBlocks {
		if b.Text == "styled paragraph" && (b.TextColor != "" || b.BackgroundColor != "") {
			t.Fatalf("publisher styles off leaked colors: %+v", b)
		}
	}
	var floatImg *NativeBlock
	for i := range blocks {
		if blocks[i].Kind == "image" {
			floatImg = &blocks[i]
		}
	}
	if floatImg == nil || floatImg.Align != "right" || floatImg.Float != "right" || floatImg.WidthPx != 40 {
		t.Fatalf("float image = %+v", floatImg)
	}
}

func TestCSSColorParsingAndContrast(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"#abc", "#aabbcc", true},
		{"#abcd", "#aabbccdd", true},
		{"#112233", "#112233", true},
		{"#11223380", "#11223380", true},
		{"red", "#ff0000", true},
		{"rebeccapurple", "#663399", true},
		{"transparent", "#00000000", true},
		{"rgb(255, 0, 0)", "#ff0000", true},
		{"rgba(0, 128, 255, 0.5)", "#0080ff80", true},
		{"rgb(100% 0% 50% / 50%)", "#ff008080", true},
		{"hsl(120, 100%, 50%)", "#00ff00", true},
		{"hsla(240, 100%, 50%, 0.25)", "#0000ff40", true},
		{"hsl(0.5turn 100% 50%)", "#00ffff", true},
		{"notacolor", "", false},
		{"#12", "", false},
		{"rgb(1,2)", "", false},
	}
	for _, tc := range cases {
		c, ok := parseCSSColor(tc.in)
		if ok != tc.ok {
			t.Errorf("parseCSSColor(%q) ok=%v want %v", tc.in, ok, tc.ok)
			continue
		}
		if ok && c.hex() != tc.want {
			t.Errorf("parseCSSColor(%q) = %s, want %s", tc.in, c.hex(), tc.want)
		}
	}
	white, _ := parseCSSColor("#ffffff")
	black, _ := parseCSSColor("#000000")
	if math.Abs(wcagContrastRatio(black, white)-21) > 0.001 {
		t.Fatalf("black/white contrast = %v", wcagContrastRatio(black, white))
	}
	good, _ := parseCSSColor("#747474")
	bad, _ := parseCSSColor("#777777")
	if r := wcagContrastRatio(good, white); r < 4.5 {
		t.Fatalf("#747474 contrast = %v, expected >= 4.5", r)
	}
	if r := wcagContrastRatio(bad, white); r >= 4.5 {
		t.Fatalf("#777777 contrast = %v, expected < 4.5", r)
	}
	// Theme filtering: #747474 passes on light, fails on dark; currentColor resolves.
	sessLight := styleSession("light", true)
	if got := nativeColorFor(sessLight, good, true); got != "#747474" {
		t.Fatalf("good color on light = %q", got)
	}
	if got := nativeColorFor(sessLight, bad, true); got != "" {
		t.Fatalf("bad color on light = %q", got)
	}
	sessDark := styleSession("dark", true)
	lightText, _ := parseCSSColor("#dddddd")
	if got := nativeColorFor(sessDark, lightText, true); got != "#dddddd" {
		t.Fatalf("light text on dark = %q", got)
	}
	if got := nativeColorFor(sessDark, bad, true); got != "" {
		t.Fatalf("dark text on dark = %q", got)
	}
	curDoc := `<html><head><style>p { color: #1a4d8f; background-color: currentColor; border: 1px solid currentColor; }</style></head><body><p>current</p></body></html>`
	curBlocks := extractBlocksWithOptions([]byte(curDoc), "", sessLight, extractOptions{})
	if len(curBlocks) == 0 || curBlocks[0].TextColor != "#1a4d8f" || curBlocks[0].BackgroundColor != "" || curBlocks[0].BorderTopColor != "#1a4d8f" {
		t.Fatalf("currentColor resolution = %+v", curBlocks)
	}
}

func TestPublisherColorResolutionContrastTable(t *testing.T) {
	type tc struct {
		name       string
		color      string
		background string
		lightText  bool
		lightBg    bool
		darkText   bool
		darkBg     bool
	}
	cases := []tc{
		{"only dark background", "", "#000000", false, false, false, true},
		{"only light background", "", "#ffffff", false, true, false, false},
		{"dark background light text", "#f5f5f5", "#111111", false, false, true, true},
		{"light background dark text", "#111111", "#fafafa", true, true, false, false},
		{"low contrast foreground", "#777777", "", false, false, false, false},
		{"semi-transparent dark background", "", "rgba(0, 0, 0, 0.5)", false, false, false, true},
	}
	for _, theme := range []string{"light", "dark"} {
		for _, c := range cases {
			t.Run(theme+"/"+c.name, func(t *testing.T) {
				style := "p {"
				if c.color != "" {
					style += " color: " + c.color + ";"
				}
				if c.background != "" {
					style += " background-color: " + c.background + ";"
				}
				style += " }"
				doc := "<html><head><style>" + style + "</style></head><body><p>text</p></body></html>"
				sess := styleSession(theme, true)
				blocks := extractBlocksWithOptions([]byte(doc), "", sess, extractOptions{})
				if len(blocks) != 1 {
					t.Fatalf("blocks = %+v", blocks)
				}
				b := blocks[0]
				wantText, wantBg := c.lightText, c.lightBg
				if theme == "dark" {
					wantText, wantBg = c.darkText, c.darkBg
				}
				if (b.TextColor != "") != wantText || (b.BackgroundColor != "") != wantBg {
					t.Fatalf("colors = %q / %q, want text=%v bg=%v", b.TextColor, b.BackgroundColor, wantText, wantBg)
				}
				fg := sess.readerForeground()
				if b.TextColor != "" {
					if parsed, ok := parseCSSColor(b.TextColor); ok {
						fg = parsed
					} else {
						t.Fatalf("invalid TextColor %q", b.TextColor)
					}
				}
				bg := sess.readerBackground()
				if b.BackgroundColor != "" {
					parsed, ok := parseCSSColor(b.BackgroundColor)
					if !ok || parsed.A != 255 {
						t.Fatalf("invalid/transparent BackgroundColor %q", b.BackgroundColor)
					}
					bg = parsed
				}
				ratio := wcagContrastRatio(fg, bg)
				if b.TextColor == "" && b.BackgroundColor == "" {
					if ratio < 4.5 {
						t.Fatalf("theme fallback contrast = %.2f", ratio)
					}
				} else if ratio < 4.5 {
					t.Fatalf("final combination contrast = %.2f for %q on %q", ratio, b.TextColor, b.BackgroundColor)
				}
			})
		}
	}
}

// TestPublisherColorRevalidation checks the order: background uses the
// effective text color (book color if adopted, else theme foreground), then
// the pair is revalidated and falls back to the theme pair when needed.
func TestPublisherColorRevalidation(t *testing.T) {
	// A semi-transparent foreground is composited over the final background
	// when revalidating.
	doc := `<html><head><style>p { color: rgba(0, 0, 0, 0.45); background-color: #202020; }</style></head><body><p>text</p></body></html>`
	sess := styleSession("light", true)
	blocks := extractBlocksWithOptions([]byte(doc), "", sess, extractOptions{})
	if len(blocks) != 1 {
		t.Fatalf("blocks = %+v", blocks)
	}
	b := blocks[0]
	fg := sess.readerForeground()
	if b.TextColor != "" {
		c, ok := parseCSSColor(b.TextColor)
		if !ok {
			t.Fatalf("invalid TextColor %q", b.TextColor)
		}
		fg = c
	}
	bg := sess.readerBackground()
	if b.BackgroundColor != "" {
		c, ok := parseCSSColor(b.BackgroundColor)
		if !ok {
			t.Fatalf("invalid BackgroundColor %q", b.BackgroundColor)
		}
		bg = c
	}
	if ratio := wcagContrastRatio(fg, bg); ratio < 4.5 {
		t.Fatalf("revalidated contrast = %.2f colors=%q/%q", ratio, b.TextColor, b.BackgroundColor)
	}
}

func TestNativeListMarkers(t *testing.T) {
	doc := `<html><head><style>
		.alpha { list-style-type: lower-alpha; }
		.roman { list-style-type: upper-roman; }
		.cjk { list-style-type: cjk-ideographic; }
		.square { list-style-type: square; }
		.none { list-style-type: none; }
	</style></head><body>
	<ol start="3"><li>a</li><li value="10">b</li><li>c</li></ol>
	<ol reversed><li>x</li><li>y</li><li>z</li></ol>
	<ol class="alpha" start="2"><li>p</li><li>q</li></ol>
	<ol class="roman" start="4"><li>r</li><li>s</li></ol>
	<ol class="cjk" start="10"><li>t</li><li>u</li></ol>
	<ul class="square"><li>u1</li><li>u2</li></ul>
	<ul class="none"><li>n1</li></ul>
	</body></html>`
	sess := styleSession("light", true)
	blocks := extractBlocksWithOptions([]byte(doc), "", sess, extractOptions{})
	want := map[string]string{
		"a": "3.", "b": "10.", "c": "11.",
		"x": "3.", "y": "2.", "z": "1.",
		"p": "b.", "q": "c.",
		"r": "IV.", "s": "V.",
		"t": "十.", "u": "十一.",
		"u1": "▪", "u2": "▪",
		"n1": "",
	}
	got := map[string]string{}
	for _, b := range blocks {
		if b.Kind == "list" {
			got[b.Text] = b.ListMarker
			if b.Text == "n1" && b.ListStyleType != "none" {
				t.Fatalf("none style type = %q", b.ListStyleType)
			}
			if b.Text == "a" && (!b.OrderedList || b.ListStyleType != "decimal") {
				t.Fatalf("ordered metadata = %+v", b)
			}
		}
	}
	for text, marker := range want {
		if got[text] != marker {
			t.Errorf("marker for %q = %q, want %q", text, got[text], marker)
		}
	}
	if m := formatListMarker("cjk-ideographic", 24, true); m != "二十四." {
		t.Fatalf("cjk 24 = %q", m)
	}
	if m := formatListMarker("cjk-ideographic", 101, true); m != "一百零一." {
		t.Fatalf("cjk 101 = %q", m)
	}
	if m := formatListMarker("lower-alpha", 28, true); m != "ab." {
		t.Fatalf("alpha 28 = %q", m)
	}
}

func TestNativeTableColSpanRowSpan(t *testing.T) {
	doc := `<html><body><table>
	<tr><th colspan="2">header</th></tr>
	<tr><td rowspan="2">left</td><td>right1</td></tr>
	<tr><td>right2</td></tr>
	</table></body></html>`
	blocks := extractBlocksWithOptions([]byte(doc), "", styleSession("light", false), extractOptions{})
	var tbl *NativeBlock
	for i := range blocks {
		if blocks[i].Kind == "table" {
			tbl = &blocks[i]
		}
	}
	if tbl == nil || len(tbl.Cells) != 3 || tbl.HeaderRows != 1 {
		t.Fatalf("table = %+v", tbl)
	}
	if tbl.Cells[0][0].ColSpan != 2 || !tbl.Cells[0][0].Header || tbl.Cells[0][0].Text != "header" {
		t.Fatalf("header cell = %+v", tbl.Cells[0][0])
	}
	if tbl.Cells[1][0].RowSpan != 2 || tbl.Cells[1][0].Text != "left" || tbl.Cells[1][1].Text != "right1" {
		t.Fatalf("row1 cells = %+v", tbl.Cells[1])
	}
	if len(tbl.Cells[2]) != 1 || tbl.Cells[2][0].Text != "right2" {
		t.Fatalf("row2 cells = %+v", tbl.Cells[2])
	}
}

func TestCSSFeatureSelectorAndPseudoNotErrors(t *testing.T) {
	sheet := parseCSS(`
		li:nth-child(2n+1) { color: red }
		li:nth-child(odd) { color: blue }
		li:nth-child(even) { color: green }
		li:nth-of-type(2) { color: black }
		li:not(.skip) { color: purple }
		li:only-child { color: gray }
		@page { margin: 2cm; }
		@namespace x url(http://example.com);
	`)
	if len(sheet.rules) != 6 {
		t.Fatalf("rules = %d, want 6", len(sheet.rules))
	}
	// ::first-letter style computes separately and does not change element style.
	doc := parseTestDoc(t, `<p id="p">Hello</p>`)
	psheet := parseCSS(`p { color: #111111; font-size: 1em } p::first-letter { color: #cc0000; font-size: 2em; float: left }`)
	elStyle := computeStyleForNode(&psheet, findNodeByIDTest(doc, "p"))
	if elStyle.textColor.hex() != "#111111" || elStyle.hasFontScale && elStyle.fontScale != 1 {
		t.Fatalf("element style polluted by ::first-letter: %+v", elStyle)
	}
	pseudo := psheet.computePseudo(findNodeByIDTest(doc, "p"), nil, cssStyle{}, "first-letter")
	if pseudo.textColor.hex() != "#cc0000" || pseudo.fontScale != 2 {
		t.Fatalf("::first-letter style = %+v", pseudo)
	}
}

func TestCSSComputeLargeChapterPerformance(t *testing.T) {
	var htmlSrc strings.Builder
	htmlSrc.WriteString(`<html><head><style>`)
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&htmlSrc, `.c%d { margin-top: %dpx; color: #%06x } .p%d span { font-style: italic }`, i, i%20, 0x111111+i*3, i)
	}
	htmlSrc.WriteString(`p { text-indent: 2em; line-height: 1.5 } body { color: #222222 }</style></head><body>`)
	const n = 50000
	for i := 0; i < n/2; i++ {
		fmt.Fprintf(&htmlSrc, `<p class="c%d p%d"><span>x</span></p>`, i%120, i%120)
	}
	htmlSrc.WriteString(`</body></html>`)
	doc := parseTestDoc(t, htmlSrc.String())
	sheet := parseCSS(fmt.Sprintf(`%s`, extractStyleText(doc)))
	start := time.Now()
	count := 0
	var walk func(*html.Node, []*html.Node, cssStyle)
	walk = func(n *html.Node, ancestors []*html.Node, parent cssStyle) {
		if n.Type == html.ElementNode {
			st := sheet.compute(n, ancestors, parent)
			count++
			ancestors = append(ancestors, n)
			parent = st
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, ancestors, parent)
		}
	}
	walk(doc, nil, cssStyle{})
	elapsed := time.Since(start)
	if count < n {
		t.Fatalf("computed %d elements, want >= %d", count, n)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("style computation for %d elements took %v (limit 5s)", count, elapsed)
	}
	t.Logf("computed styles for %d nodes in %v", count, elapsed)
}

func extractStyleText(doc *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "style" {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode {
					b.WriteString(c.Data)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return b.String()
}

func BenchmarkCSSComputeLargeChapter(b *testing.B) {
	var htmlSrc strings.Builder
	htmlSrc.WriteString(`<html><body>`)
	const n = 50000
	for i := 0; i < n/2; i++ {
		fmt.Fprintf(&htmlSrc, `<p class="c%d"><span>x</span></p>`, i%120)
	}
	htmlSrc.WriteString(`</body></html>`)
	doc, parseErr := html.Parse(strings.NewReader(htmlSrc.String()))
	if parseErr != nil {
		b.Fatal(parseErr)
	}
	var css strings.Builder
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&css, `.c%d { margin-top: %dpx; color: #112233 } .c%d span { font-style: italic }`, i, i%20, i)
	}
	sheet := parseCSS(css.String() + `p { text-indent: 2em; line-height: 1.5 } body { color: #222222 }`)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var walk func(*html.Node, []*html.Node, cssStyle)
		walk = func(node *html.Node, ancestors []*html.Node, parent cssStyle) {
			if node.Type == html.ElementNode {
				st := sheet.compute(node, ancestors, parent)
				ancestors = append(ancestors, node)
				parent = st
			}
			for c := node.FirstChild; c != nil; c = c.NextSibling {
				walk(c, ancestors, parent)
			}
		}
		walk(doc, nil, cssStyle{})
	}
}

func FuzzParseCSS(f *testing.F) {
	f.Add(`p { color: red; margin: 1em 2px; }`)
	f.Add(`div > p.a#id[data-x^="foo" i]:nth-child(2n+1):not(.b)::first-letter { border: 1px solid #abc; }`)
	f.Add(`@media screen and (min-width: 400px) { @supports (color: red) { p { line-height: 1.5 } } }`)
	f.Add(`@font-face { font-family: X; src: url(a.woff2) } @page { margin: 0 }`)
	f.Add(`@import url("a.css") screen; @namespace epub url(x); a, b::before, .bad:hover {}`)
	f.Add(`/* comment */ p { color: rgb(1 2 3 / 50%); background: hsl(120 50% 50%) }`)
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 64<<10 {
			t.Skip()
		}
		sheet := parseCSS(src)
		doc := parseTestDoc(t, `<html><body><div class="a"><p>text</p></div></body></html>`)
		var walk func(*html.Node, []*html.Node, cssStyle)
		walk = func(n *html.Node, ancestors []*html.Node, parent cssStyle) {
			if n.Type == html.ElementNode {
				st := sheet.compute(n, ancestors, parent)
				ancestors = append(ancestors, n)
				parent = st
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, ancestors, parent)
			}
		}
		walk(doc, nil, cssStyle{})
	})
}
