package render

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"
)

func makeLinksEPUB(t *testing.T) []byte {
	t.Helper()
	longNote := strings.Repeat("漫长的注释内容", 60)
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
	write("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	write("OPS/content.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:links-epub</dc:identifier>
    <dc:title>链接测试</dc:title>
    <dc:language>zh-CN</dc:language>
  </metadata>
  <manifest>
    <item id="c1" href="Text/ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="Text/ch2.xhtml" media-type="application/xhtml+xml"/>
    <item id="c3" href="Misc/not-spine.xhtml" media-type="application/xhtml+xml"/>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
  </manifest>
  <spine><itemref idref="c1"/><itemref idref="c2"/></spine>
</package>`)
	write("OPS/nav.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><nav epub:type="toc"><ol><li><a href="Text/ch2.xhtml#sec2">第二章</a></li></ol></nav></body></html>`)
	write("OPS/Text/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body>
  <section id="part1">
    <h2 id="sec1">Heading One</h2>
    <p id="para1">Text with <span id="inline1">inline</span>.</p>
  </section>
  <div id="part2"><p id="plain">Plain paragraph.</p></div>
  <p>Links: <a href="#sec1">same</a> <a href="ch2.xhtml#sec2">rel</a> <a href="../Text/ch2.xhtml#sec2b">up</a>
     <a href="https://example.com/a?b=1#c">ext</a> <a href="javascript:alert(1)">js</a>
     <a href="mailto:a@example.com">mail</a> <a href="data:text/html,x">data</a>
     <a href="ftp://example.com/x">ftp</a> <a href="not-spine.xhtml#x">missing</a>
     <a href="https:///nohost">nohost</a> <a href="//example.com/x">proto</a></p>
  <p>Notes: <a epub:type="noteref" href="#fn1">note1</a> <a href="#fn2">targettype</a>
     <a href="#fn3"><sup>heur</sup></a> <a href="#longnote"><sup>long</sup></a>
     <a href="ch2.xhtml#fn4"><sup>cross</sup></a> <a href="ch2.xhtml#fn5">cross2</a></p>
  <aside epub:type="footnote" id="fn1"><p>Footnote ONE content</p></aside>
  <p epub:type="endnote" id="fn2">Endnote target</p>
  <p id="fn3">Short note three</p>
  <p id="longnote">`+longNote+`</p>
</body></html>`)
	write("OPS/Text/ch2.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body>
  <section id="sec2"><h2 id="sec2b">Chapter Two</h2><p id="p2">Second chapter body.</p></section>
  <aside epub:type="footnote" id="fn4"><p>Cross chapter footnote</p></aside>
  <p epub:type="rearnote" id="fn5">Rear note five</p>
</body></html>`)
	write("OPS/Misc/not-spine.xhtml", `<html><body><p>Not in spine</p></body></html>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func allSpans(blocks []NativeBlock) []NativeSpan {
	var out []NativeSpan
	for _, b := range blocks {
		out = append(out, b.Spans...)
	}
	return out
}

func linkSpan(spans []NativeSpan, text string) (NativeSpan, bool) {
	for _, sp := range spans {
		if strings.TrimSpace(sp.Text) == text {
			return sp, true
		}
	}
	return NativeSpan{}, false
}

func blockIndexContaining(blocks []NativeBlock, text string) int {
	for i, b := range blocks {
		if strings.Contains(b.Text, text) {
			return i
		}
	}
	return -1
}

func TestLinkResolutionAndAnchors(t *testing.T) {
	data := makeLinksEPUB(t)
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
	spans := allSpans(page.Blocks)
	checkInternal := func(text string, spine int, fragment string) {
		t.Helper()
		sp, ok := linkSpan(spans, text)
		if !ok || sp.Href == nil || !sp.Link {
			t.Fatalf("link %q missing: %+v", text, sp)
		}
		if sp.Href.External || sp.Href.Spine != spine || sp.Href.Fragment != fragment {
			t.Fatalf("link %q = %+v, want spine %d fragment %q", text, sp.Href, spine, fragment)
		}
	}
	checkInternal("same", 0, "sec1")
	checkInternal("rel", 1, "sec2")
	checkInternal("up", 1, "sec2b")
	ext, ok := linkSpan(spans, "ext")
	if !ok || ext.Href == nil || !ext.Href.External || ext.Href.URL != "https://example.com/a?b=1#c" {
		t.Fatalf("external link: %+v", ext)
	}
	for _, dropped := range []string{"js", "mail", "data", "ftp", "missing", "nohost", "proto"} {
		var sp NativeSpan
		found := false
		for _, candidate := range spans {
			if strings.Contains(candidate.Text, dropped) {
				sp, found = candidate, true
				break
			}
		}
		if !found {
			t.Fatalf("span %q not found", dropped)
		}
		if sp.Link || sp.Href != nil {
			t.Fatalf("dropped link %q kept target: %+v", dropped, sp)
		}
	}

	// Anchors include the element itself and descendants; container ids with
	// no direct block attach to the first block inside.
	heading := blockIndexContaining(page.Blocks, "Heading One")
	para := blockIndexContaining(page.Blocks, "Text with")
	plain := blockIndexContaining(page.Blocks, "Plain paragraph")
	if heading < 0 || para < 0 || plain < 0 {
		t.Fatalf("missing anchor blocks: %+v", page.Blocks)
	}
	if got := strings.Join(page.Blocks[heading].Anchors, ","); got != "part1,sec1" {
		t.Fatalf("heading anchors = %q", got)
	}
	if got := strings.Join(page.Blocks[para].Anchors, ","); got != "para1,inline1" {
		t.Fatalf("paragraph anchors = %q", got)
	}
	if got := strings.Join(page.Blocks[plain].Anchors, ","); got != "part2,plain" {
		t.Fatalf("plain anchors = %q", got)
	}
	if got := session.AnchorBlock(0, "sec1"); got != heading {
		t.Fatalf("AnchorBlock(sec1) = %d want %d", got, heading)
	}
	if got := session.AnchorBlock(0, "inline1"); got != para {
		t.Fatalf("AnchorBlock(inline1) = %d want %d", got, para)
	}
	if got := session.AnchorBlock(0, "part2"); got != plain {
		t.Fatalf("AnchorBlock(part2) = %d want %d", got, plain)
	}
	if got := session.AnchorBlock(0, "does-not-exist"); got != -1 {
		t.Fatalf("missing anchor = %d", got)
	}
}

func TestFootnoteRecognitionAndExtraction(t *testing.T) {
	data := makeLinksEPUB(t)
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
	for _, b := range page.Blocks {
		if strings.Contains(b.Text, "Footnote ONE content") || strings.Contains(b.Text, "Endnote target") && strings.Contains(b.Text, "Rear") {
			t.Fatalf("footnote aside leaked into body: %+v", b)
		}
	}
	bodyText := ""
	for _, b := range page.Blocks {
		bodyText += b.Text + "\n"
	}
	if strings.Contains(bodyText, "Footnote ONE content") {
		t.Fatalf("aside[epub:type=footnote] appeared in body: %s", bodyText)
	}
	if !strings.Contains(bodyText, "Endnote target") {
		t.Fatalf("non-aside footnote target should stay in body: %s", bodyText)
	}
	spans := allSpans(page.Blocks)
	for _, note := range []string{"note1", "targettype", "heur", "cross", "cross2"} {
		sp, ok := linkSpan(spans, note)
		if !ok || sp.Href == nil {
			t.Fatalf("note link %q missing: %+v", note, sp)
		}
		if !sp.Note {
			t.Fatalf("link %q not recognized as footnote: %+v", note, sp)
		}
	}
	if sp, ok := linkSpan(spans, "long"); !ok || sp.Note {
		t.Fatalf("long target should not be heuristic footnote: %+v", sp)
	}

	page2, err := session.NativePage(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range page2.Blocks {
		if strings.Contains(b.Text, "Cross chapter footnote") {
			t.Fatalf("ch2 footnote aside leaked into body: %+v", b)
		}
	}

	blocks, ok := session.Footnote(0, "fn1")
	if !ok || blockIndexContaining(blocks, "Footnote ONE content") < 0 {
		t.Fatalf("Footnote fn1: %+v ok=%v", blocks, ok)
	}
	blocks, ok = session.Footnote(1, "fn4")
	if !ok || blockIndexContaining(blocks, "Cross chapter footnote") < 0 {
		t.Fatalf("Footnote cross chapter: %+v ok=%v", blocks, ok)
	}
	blocks, ok = session.Footnote(1, "fn5")
	if !ok || blockIndexContaining(blocks, "Rear note five") < 0 {
		t.Fatalf("Footnote rearnote: %+v ok=%v", blocks, ok)
	}
	if _, ok := session.Footnote(0, "missing"); ok {
		t.Fatal("missing footnote returned content")
	}
}
