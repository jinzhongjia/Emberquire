package epub

import (
	"bytes"
	"strings"
	"testing"
)

func TestAccessibilityMetadataAndMediaActiveClass(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title>无障碍书</dc:title><dc:language>zh</dc:language>`+
			`<meta property="schema:accessMode">textual</meta>`+
			`<meta property="schema:accessMode">visual</meta>`+
			`<meta property="schema:accessModeSufficient">textual,visual</meta>`+
			`<meta property="schema:accessibilityFeature">alternativeText</meta>`+
			`<meta property="schema:accessibilityFeature">tableOfContents</meta>`+
			`<meta property="schema:accessibilityFeature">audioDescription</meta>`+
			`<meta property="schema:accessibilityHazard">none</meta>`+
			`<meta property="schema:accessibilitySummary">一本可读的书</meta>`+
			`<meta property="dcterms:conformsTo">EPUB-A11y-1.1</meta>`+
			`<meta property="a11y:certifiedBy">示例认证机构</meta>`+
			`<meta property="a11y:certifierCredential">认证编号 42</meta>`+
			`<meta property="a11y:certifierReport">https://example.com/report</meta>`+
			`<meta property="schema:accessibilityAPI">ARIA</meta>`+
			`<meta property="schema:accessibilityControl">fullKeyboardControl</meta>`+
			`<meta property="media:active-class">-epub-media-overlay-active</meta>`+
			`<meta property="media:playback-active-class">-epub-media-overlay-playing</meta>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`,
		`<itemref idref="one"/>`, "")
	book := openFiles(t, files)
	md := book.Metadata
	if md.MediaActiveClass != "-epub-media-overlay-active" {
		t.Fatalf("active class = %q", md.MediaActiveClass)
	}
	acc := md.Accessibility
	if strings.Join(acc.AccessModes, ",") != "textual,visual" {
		t.Fatalf("access modes = %+v", acc.AccessModes)
	}
	if strings.Join(acc.AccessModeSufficient, ",") != "textual,visual" {
		t.Fatalf("sufficient = %+v", acc.AccessModeSufficient)
	}
	if strings.Join(acc.AccessibilityFeatures, ",") != "alternativeText,tableOfContents,audioDescription" {
		t.Fatalf("features = %+v", acc.AccessibilityFeatures)
	}
	if strings.Join(acc.AccessibilityHazards, ",") != "none" || acc.AccessibilitySummary != "一本可读的书" {
		t.Fatalf("hazards/summary = %+v", acc)
	}
	if strings.Join(acc.ConformsTo, ",") != "EPUB-A11y-1.1" ||
		strings.Join(acc.CertifiedBy, ",") != "示例认证机构" ||
		strings.Join(acc.CertifierCredential, ",") != "认证编号 42" ||
		strings.Join(acc.CertifierReport, ",") != "https://example.com/report" {
		t.Fatalf("conformance = %+v", acc)
	}
	if strings.Join(acc.AccessibilityAPI, ",") != "ARIA" || strings.Join(acc.AccessibilityControl, ",") != "fullKeyboardControl" {
		t.Fatalf("api/control = %+v", acc)
	}
}

func TestAccessibilityMetadataNameContentAndDedup(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title>旧式</dc:title><dc:language>zh</dc:language>`+
			`<meta name="schema:accessMode" content="textual"/>`+
			`<meta property="schema:accessMode">textual</meta>`+
			`<meta property="schema:accessibilityFeature">largePrint</meta>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`,
		`<itemref idref="one"/>`, "")
	book := openFiles(t, files)
	acc := book.Metadata.Accessibility
	if len(acc.AccessModes) != 1 || acc.AccessModes[0] != "textual" {
		t.Fatalf("dedup accessModes = %+v", acc.AccessModes)
	}
	if len(acc.AccessibilityFeatures) != 1 || acc.AccessibilityFeatures[0] != "largePrint" {
		t.Fatalf("features = %+v", acc.AccessibilityFeatures)
	}
}

func TestTextLinearizesMathML(t *testing.T) {
	files := fixture()
	files["OPS/chapters/第一章.xhtml"] = `<html><body>
		<p>正文 <math><mfrac><mi>a</mi><mi>b</mi></mfrac></math> 结束</p>
		<math alttext="E=mc^2"><mrow><mi>x</mi></mrow></math>
		<math><semantics><mrow><mi>x</mi><mo>+</mo><mn>1</mn></mrow><annotation encoding="application/x-tex">x+1</annotation></semantics></math>
		<script>bad()</script>
	</body></html>`
	book := openFiles(t, files)
	text, err := book.Text("OPS/chapters/第一章.xhtml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "正文 (a)/(b) 结束") || !strings.Contains(text, "E=mc^2") || !strings.Contains(text, "x+1") {
		t.Fatalf("Text = %q", text)
	}
	if strings.Contains(text, "mfrac") || strings.Contains(text, "<math") || strings.Contains(text, "bad()") {
		t.Fatalf("raw MathML or script leaked: %q", text)
	}
}

func TestMediaResourceLimitsAndCopy(t *testing.T) {
	large := strings.Repeat("a", MaxResourceBytes+1)
	files := fixture()
	withOPF(files,
		`<dc:title>大音频</dc:title><dc:language>zh</dc:language>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="audio" href="audio/large.wav" media-type="audio/wav"/>`,
		`<itemref idref="one"/>`, "")
	files["OPS/audio/large.wav"] = large
	book := openFiles(t, files)
	// Ordinary Resource keeps the 16 MiB cap.
	if _, _, err := book.Resource("OPS/audio/large.wav"); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("Resource error = %v", err)
	}
	// Manifest audio resource up to 512 MiB is readable.
	data, media, err := book.MediaResource("OPS/audio/large.wav")
	if err != nil || media != "audio/wav" || len(data) != MaxResourceBytes+1 {
		t.Fatalf("MediaResource len=%d media=%q err=%v", len(data), media, err)
	}
	var buf bytes.Buffer
	if _, err := book.CopyMedia("OPS/audio/large.wav", &buf); err != nil || buf.Len() != MaxResourceBytes+1 {
		t.Fatalf("CopyMedia len=%d err=%v", buf.Len(), err)
	}
	// Non-media manifest resources over 16 MiB are still rejected at open.
	badFiles := fixture()
	withOPF(badFiles,
		`<dc:title>大图</dc:title><dc:language>zh</dc:language>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="pic" href="pic.png" media-type="image/png"/>`,
		`<itemref idref="one"/>`, "")
	badFiles["OPS/pic.png"] = large
	if err := openFilesErr(t, badFiles); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("oversized image accepted: %v", err)
	}
	// Non-media files cannot be read through MediaResource.
	if _, _, err := book.MediaResource("OPS/chapters/第一章.xhtml"); err == nil {
		t.Fatal("MediaResource served a chapter")
	}
}
