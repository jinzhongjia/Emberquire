package testutil

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// ToneWAV generates a short 16-bit mono PCM WAV sine tone without external
// media files.
func ToneWAV(seconds float64, freq float64) []byte {
	const rate = 8000
	frames := int(seconds * rate)
	if frames < 1 {
		frames = 1
	}
	dataLen := frames * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:28], rate)
	binary.LittleEndian.PutUint32(buf[28:32], rate*2)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	for i := 0; i < frames; i++ {
		v := math.Sin(2*math.Pi*freq*float64(i)/rate) * 0.12
		sample := int16(v * 32767)
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(sample))
	}
	return buf
}

func gradientPNG(w, h int, c1, c2 color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			t := float64(x+y) / float64(w+h)
			r := uint8(float64(c1.R)*(1-t) + float64(c2.R)*t)
			g := uint8(float64(c1.G)*(1-t) + float64(c2.G)*t)
			b := uint8(float64(c1.B)*(1-t) + float64(c2.B)*t)
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// MultimediaEPUB is a three-chapter EPUB 3 fixture for stage 7:
// MathML, audio/video (including an unsupported fallback), SMIL media
// overlays across chapters, and accessibility metadata. Media is generated
// programmatically (WAV tone, PNG poster/diagram).
func MultimediaEPUB(t testing.TB) []byte {
	t.Helper()
	wav := ToneWAV(4.0, 440)
	poster := gradientPNG(240, 135, color.NRGBA{R: 40, G: 70, B: 140, A: 255}, color.NRGBA{R: 210, G: 130, B: 70, A: 255})
	diagram := gradientPNG(200, 100, color.NRGBA{R: 235, G: 240, B: 250, A: 255}, color.NRGBA{R: 120, G: 160, B: 220, A: 255})
	files := map[string][]byte{
		"mimetype":               []byte("application/epub+zip"),
		"META-INF/container.xml": []byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`),
		"OPS/content.opf": []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
  <metadata>
    <dc:identifier id="bookid">urn:uuid:multimedia-accessibility-fixture</dc:identifier>
    <dc:title>多媒体与无障碍示例</dc:title>
    <dc:creator>测试作者</dc:creator>
    <dc:language>zh-CN</dc:language>
    <dc:publisher>示例出版社</dc:publisher>
    <dc:description>包含 MathML 公式、音视频、媒体朗读叠层和无障碍元数据的示例书。</dc:description>
    <dc:subject>多媒体</dc:subject>
    <dc:subject>无障碍</dc:subject>
    <meta property="dcterms:modified">2026-01-01T00:00:00Z</meta>
    <meta property="media:active-class">-epub-media-overlay-active</meta>
    <meta property="schema:accessMode">textual</meta>
    <meta property="schema:accessMode">visual</meta>
    <meta property="schema:accessModeSufficient">textual,visual</meta>
    <meta property="schema:accessibilityFeature">alternativeText</meta>
    <meta property="schema:accessibilityFeature">longDescription</meta>
    <meta property="schema:accessibilityFeature">audioDescription</meta>
    <meta property="schema:accessibilityFeature">tableOfContents</meta>
    <meta property="schema:accessibilityFeature">structuralNavigation</meta>
    <meta property="schema:accessibilityHazard">none</meta>
    <meta property="schema:accessibilitySummary">本示例提供公式文本替代、图片替代文本与音视频说明。</meta>
    <meta property="dcterms:conformsTo">EPUB-A11y-1.1</meta>
    <meta property="a11y:certifiedBy">示例无障碍认证中心</meta>
    <meta property="a11y:certifierCredential">证书 EQ-2026-07</meta>
    <meta property="a11y:certifierReport">https://example.com/a11y-report</meta>
  </metadata>
  <manifest>
    <item id="css" href="style.css" media-type="text/css"/>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="ch1" href="Text/ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="ch2" href="Text/ch2.xhtml" media-type="application/xhtml+xml" media-overlay="ov2"/>
    <item id="ch3" href="Text/ch3.xhtml" media-type="application/xhtml+xml" media-overlay="ov3"/>
    <item id="ov2" href="Media/overlay2.smil" media-type="application/smil+xml"/>
    <item id="ov3" href="Media/overlay3.smil" media-type="application/smil+xml"/>
    <item id="tone" href="Media/tone.wav" media-type="audio/wav"/>
    <item id="opus" href="Media/track.opus" media-type="audio/opus"/>
    <item id="clip" href="Media/clip.mp4" media-type="video/mp4"/>
    <item id="poster" href="Media/poster.png" media-type="image/png"/>
    <item id="diagram" href="Images/diagram.png" media-type="image/png"/>
  </manifest>
  <spine>
    <itemref idref="ch1"/>
    <itemref idref="ch2"/>
    <itemref idref="ch3"/>
  </spine>
</package>`),
		"OPS/nav.xhtml": []byte(`<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol>
<li><a href="Text/ch1.xhtml">第一章 公式与图文</a></li>
<li><a href="Text/ch2.xhtml">第二章 音频与视频</a></li>
<li><a href="Text/ch3.xhtml">第三章 朗读续章</a></li>
</ol></nav></body></html>`),
		"OPS/style.css": []byte(`html { font-family: sans-serif; }
body { margin: 24px; line-height: 1.7; }
h1 { font-size: 1.5em; margin: 0 0 16px 0; }
p { margin: 0 0 12px 0; }
math[display="block"] { margin: 12px 0; }
img, video { max-width: 100%; }
`),
		"OPS/Text/ch1.xhtml": []byte(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><link rel="stylesheet" type="text/css" href="../style.css"/></head>
<body>
<h1 id="top">第一章 公式与图文</h1>
<p>行内公式：当 <math><mi>a</mi><mo>≠</mo><mn>0</mn></math> 时，下面是一元二次方程求根公式。</p>
<math display="block" xmlns="http://www.w3.org/1998/Math/MathML">
  <mrow>
    <mi>x</mi><mo>=</mo>
    <mfrac>
      <mrow><mo>−</mo><mi>b</mi><mo>±</mo><msqrt><mrow><msup><mi>b</mi><mn>2</mn></msup><mo>−</mo><mn>4</mn><mi>a</mi><mi>c</mi></mrow></msqrt></mrow>
      <mrow><mn>2</mn><mi>a</mi></mrow>
    </mfrac>
  </mrow>
</math>
<p>欧拉恒等式：</p>
<math display="block"><msup><mi>e</mi><mrow><mi>i</mi><mi>π</mi></mrow></msup><mo>+</mo><mn>1</mn><mo>=</mo><mn>0</mn></math>
<p>它是数学中最优美的等式之一。</p>
<p><math alttext="E = mc²" display="inline"><mrow><mi>E</mi><mo>=</mo><mi>m</mi><msup><mi>c</mi><mn>2</mn></msup></mrow></math> 是质能方程。</p>
<p><img src="../Images/diagram.png" alt="正弦波形示意图"/></p>
</body></html>`),
		"OPS/Text/ch2.xhtml": []byte(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><link rel="stylesheet" type="text/css" href="../style.css"/></head>
<body>
<h1>第二章 音频与视频</h1>
<p id="ra1">朗读第一段：这是一段用于媒体叠层高亮的文字。</p>
<p id="ra2">朗读第二段：播放时会自动高亮当前段落并翻到对应位置。</p>
<audio controls="controls" title="示例音频">
  <source src="../Media/tone.wav" type="audio/wav"/>
  <source src="https://example.invalid/remote.mp3" type="audio/mpeg"/>
</audio>
<video controls="controls" title="示例视频" poster="../Media/poster.png" alt="示例视频封面">
  <source src="../Media/clip.mp4" type="video/mp4"/>
</video>
<audio controls="controls" title="不支持的音频格式">
  <source src="../Media/track.opus" type="audio/ogg"/>
</audio>
</body></html>`),
		"OPS/Text/ch3.xhtml": []byte(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><link rel="stylesheet" type="text/css" href="../style.css"/></head>
<body>
<h1>第三章 朗读续章</h1>
<p id="ra3">朗读第三段：跨章继续播放。</p>
</body></html>`),
		"OPS/Media/overlay2.smil": []byte(`<?xml version="1.0" encoding="utf-8"?>
<smil xmlns="http://www.w3.org/ns/SMIL" xmlns:epub="http://www.idpf.org/2007/ops" version="3.0">
<body>
<seq epub:textref="../Text/ch2.xhtml">
  <par><text src="../Text/ch2.xhtml#ra1"/><audio src="tone.wav" clipBegin="0:00:00.000" clipEnd="0:00:01.000"/></par>
  <par><text src="../Text/ch2.xhtml#ra2"/><audio src="tone.wav" clipBegin="1s" clipEnd="2s"/></par>
</seq>
</body>
</smil>`),
		"OPS/Media/overlay3.smil": []byte(`<?xml version="1.0" encoding="utf-8"?>
<smil xmlns="http://www.w3.org/ns/SMIL" xmlns:epub="http://www.idpf.org/2007/ops" version="3.0">
<body>
<seq epub:textref="../Text/ch3.xhtml">
  <par><text src="../Text/ch3.xhtml#ra3"/><audio src="tone.wav" clipBegin="2s" clipEnd="3s"/></par>
</seq>
</body>
</smil>`),
		"OPS/Media/tone.wav":     wav,
		"OPS/Media/track.opus":   []byte("OggS-unsupported-opus-placeholder"),
		"OPS/Media/clip.mp4":     []byte("fake-mp4-placeholder"),
		"OPS/Media/poster.png":   poster,
		"OPS/Images/diagram.png": diagram,
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
