package epub

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestParseClockValueTable(t *testing.T) {
	valid := map[string]time.Duration{
		"0:00:00.000":  0,
		"00:00:01.500": 1500 * time.Millisecond,
		"01:02:03.250": time.Hour + 2*time.Minute + 3250*time.Millisecond,
		"01:30":        90 * time.Second,
		"90:00":        90 * time.Minute,
		"2s":           2 * time.Second,
		"1.5s":         1500 * time.Millisecond,
		"500ms":        500 * time.Millisecond,
		"2min":         2 * time.Minute,
		"1.5min":       90 * time.Second,
		"2h":           2 * time.Hour,
		"3":            3 * time.Second,
		"3.5":          3500 * time.Millisecond,
		" 250ms ":      250 * time.Millisecond,
	}
	for raw, want := range valid {
		got, err := ParseClockValue(raw)
		if err != nil || got != want {
			t.Fatalf("ParseClockValue(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
	invalid := []string{
		"", "abc", "-1s", "1:60", "00:60", "1:02:60", "1:02:03:04",
		"1:2:", ":30", "1:s", ".", "1..2s", "1h30", "2m", "1msx",
		"1e3s", "NaN", "10:99", "00:99:00", "00:00:99",
	}
	for _, raw := range invalid {
		if got, err := ParseClockValue(raw); err == nil {
			t.Errorf("ParseClockValue(%q) = %v, want error", raw, got)
		}
	}
}

func smilFixtureFiles(smil string) map[string]string {
	files := fixture()
	withOPF(files,
		`<dc:title>SMIL 测试</dc:title><dc:language>zh</dc:language>`+
			`<meta property="media:active-class">-epub-media-overlay-active</meta>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="ov"/>`+
			`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="ov" href="overlay.smil" media-type="application/smil+xml"/>`+
			`<item id="audio" href="audio/tone.wav" media-type="audio/wav"/>`+
			`<item id="textimg" href="pic.png" media-type="image/png"/>`,
		`<itemref idref="one"/><itemref idref="two"/>`, "")
	files["OPS/overlay.smil"] = smil
	files["OPS/audio/tone.wav"] = "RIFF....WAVE"
	files["OPS/pic.png"] = "png"
	files["OPS/chapters/第一章.xhtml"] = `<html><body><h1 id="top">标题</h1><p id="p1">第一段</p><p id="p2">第二段</p></body></html>`
	files["OPS/second.xhtml"] = `<html><body><p>第二</p></body></html>`
	return files
}

func TestParseSMILNestedSequenceAndClips(t *testing.T) {
	smil := `<smil xmlns="http://www.w3.org/ns/SMIL" xmlns:epub="http://www.idpf.org/2007/ops" version="3.0">
  <body>
    <seq epub:textref="chapters/第一章.xhtml">
      <par><text src="#p1"/><audio src="audio/tone.wav" clipBegin="0:00:00.000" clipEnd="0:00:01.250"/></par>
      <seq>
        <par><text src="chapters/第一章.xhtml#p2"/><audio src="audio/tone.wav" clipBegin="1.5s" clipEnd="2500ms"/></par>
      </seq>
    </seq>
  </body>
</smil>`
	book := openFiles(t, smilFixtureFiles(smil))
	overlay, err := book.MediaOverlayForSpine(0)
	if err != nil {
		t.Fatal(err)
	}
	if overlay == nil {
		t.Fatal("missing overlay for spine 0")
	}
	if overlay.ActiveClass != "-epub-media-overlay-active" || overlay.SMILPath != "OPS/overlay.smil" || overlay.Document.Version != "3.0" {
		t.Fatalf("overlay metadata: %+v", overlay)
	}
	if len(overlay.Pars) != 2 {
		t.Fatalf("pars = %+v", overlay.Pars)
	}
	p0, p1 := overlay.Pars[0], overlay.Pars[1]
	if p0.TextPath != "OPS/chapters/第一章.xhtml" || p0.Fragment != "p1" || p0.AudioPath != "OPS/audio/tone.wav" || p0.AudioMediaType != "audio/wav" {
		t.Fatalf("par 0 = %+v", p0)
	}
	if !p0.HasClipBegin || p0.ClipBegin != 0 || !p0.HasClipEnd || p0.ClipEnd != 1250*time.Millisecond {
		t.Fatalf("par 0 clips = %+v", p0)
	}
	if p1.Fragment != "p2" || p1.ClipBegin != 1500*time.Millisecond || p1.ClipEnd != 2500*time.Millisecond {
		t.Fatalf("par 1 = %+v", p1)
	}
	if overlay.Document.Duration != 2500*time.Millisecond {
		t.Fatalf("document duration = %v", overlay.Document.Duration)
	}
	if ov2, err := book.MediaOverlayForSpine(1); err != nil || ov2 != nil {
		t.Fatalf("spine without overlay = %+v, %v", ov2, err)
	}
}

func TestParseSMILClipsWithoutEndAndTextOnly(t *testing.T) {
	smil := `<smil version="3.0"><body><seq epub:textref="chapters/第一章.xhtml">
	<par><text src="chapters/第一章.xhtml#p1"/><audio src="audio/tone.wav" clipBegin="500ms"/></par>
	<par><text src="chapters/第一章.xhtml#p2"/></par>
	</seq></body></smil>`
	book := openFiles(t, smilFixtureFiles(smil))
	overlay, err := book.MediaOverlayForSpine(0)
	if err != nil || overlay == nil {
		t.Fatalf("overlay = %+v, %v", overlay, err)
	}
	if len(overlay.Pars) != 2 {
		t.Fatalf("pars = %+v", overlay.Pars)
	}
	if p := overlay.Pars[0]; !p.HasClipBegin || p.ClipBegin != 500*time.Millisecond || p.HasClipEnd {
		t.Fatalf("par0 = %+v", p)
	}
	if p := overlay.Pars[1]; p.AudioPath != "" || p.Fragment != "p2" || p.TextPath != "OPS/chapters/第一章.xhtml" {
		t.Fatalf("text-only par = %+v", p)
	}
}

func TestParseSMILRejectsMalformedAndUnsafe(t *testing.T) {
	cases := map[string]string{
		"invalid xml":           `<smil><body>`,
		"missing root":          `<html><body></body></html>`,
		"missing text src":      `<smil><body><par><text/><audio src="audio/tone.wav"/></par></body></smil>`,
		"missing audio src":     `<smil><body><par><text src="chapters/第一章.xhtml#p1"/><audio/></par></body></smil>`,
		"bad clock begin":       `<smil><body><seq epub:textref="chapters/第一章.xhtml"><par><text src="#p1"/><audio src="audio/tone.wav" clipBegin="1:99"/></par></seq></body></smil>`,
		"clip end before begin": `<smil><body><seq epub:textref="chapters/第一章.xhtml"><par><text src="#p1"/><audio src="audio/tone.wav" clipBegin="2s" clipEnd="1s"/></par></seq></body></smil>`,
		"external audio":        `<smil><body><seq epub:textref="chapters/第一章.xhtml"><par><text src="#p1"/><audio src="https://example.com/a.wav"/></par></seq></body></smil>`,
		"unmanifested audio":    `<smil><body><seq epub:textref="chapters/第一章.xhtml"><par><text src="#p1"/><audio src="audio/missing.wav"/></par></seq></body></smil>`,
		"non audio resource":    `<smil><body><seq epub:textref="chapters/第一章.xhtml"><par><text src="#p1"/><audio src="pic.png"/></par></seq></body></smil>`,
		"escape path":           `<smil><body><seq epub:textref="chapters/第一章.xhtml"><par><text src="#p1"/><audio src="../../secret.wav"/></par></seq></body></smil>`,
		"text not manifest":     `<smil><body><seq epub:textref="missing.xhtml"><par><text src="#p1"/><audio src="audio/tone.wav"/></par></seq></body></smil>`,
		"text non html":         `<smil><body><seq epub:textref="pic.png"><par><text src="#p1"/><audio src="audio/tone.wav"/></par></seq></body></smil>`,
		"too deep": `<smil version="3.0"><body>` + strings.Repeat("<seq>", 100) +
			`<par><text src="chapters/第一章.xhtml#p1"/><audio src="audio/tone.wav"/></par>` +
			strings.Repeat("</seq>", 100) + `</body></smil>`,
	}
	for name, smil := range cases {
		t.Run(name, func(t *testing.T) {
			book, err := openBookFromFiles(t, smilFixtureFiles(smil))
			if err != nil {
				return // open-time rejection is also acceptable
			}
			if _, err := book.MediaOverlayForSpine(0); err == nil {
				t.Fatalf("ParseSMIL accepted %s", name)
			}
		})
	}
}

func openBookFromFiles(t *testing.T, files map[string]string) (*Publication, error) {
	t.Helper()
	data := archive(t, files)
	return Open(bytes.NewReader(data), int64(len(data)))
}
