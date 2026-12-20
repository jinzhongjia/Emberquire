package testutil

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"strings"
	"testing"
)

// CoverPNG is a small PNG used as a book cover in fixtures.
var CoverPNG = func() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{R: 64, G: 96, B: 160, A: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}()

func EPUB(t testing.TB) []byte {
	t.Helper()
	files := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OPS/book.opf":           `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>离线阅读</dc:title><dc:creator>测试作者</dc:creator><meta name="cover" content="cover"/></metadata><manifest><item id="a" href="first.xhtml" media-type="application/xhtml+xml"/><item id="b" href="second.xhtml" media-type="application/xhtml+xml"/><item id="cover" href="cover.png" media-type="image/png"/><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest><spine><itemref idref="a"/><itemref idref="b"/></spine></package>`,
		"OPS/nav.xhtml":          `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="first.xhtml">第一章</a><ol><li><a href="second.xhtml">第二章</a></li></ol></li></ol></nav></body></html>`,
		"OPS/first.xhtml":        `<html><body><h1>第一章</h1><p>本地优先，离线阅读。</p><script>window.pwned = true</script><img src="https://example.invalid/tracker" onerror="alert(1)"/></body></html>`,
		"OPS/second.xhtml":       `<html><body><h1>第二章</h1><p>恢复阅读进度。</p></body></html>`,
		"OPS/cover.png":          string(CoverPNG),
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		writer, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(writer, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// MOBI builds a minimal uncompressed MOBI book with two sections, an EXTH
// author and one PNG image record.
func MOBI() []byte {
	const body = `<html><body><h1>第一章 启程</h1><p>MOBI 正文。</p><img recindex="1"><mbp:pagebreak/><h1>第二章 深入</h1><p>第二章的文字。</p><script>bad()</script></body></html>`
	name, author := "MOBI 样书", "作者甲"
	exthBody := []byte(author)
	var exth bytes.Buffer
	exth.WriteString("EXTH")
	_ = binary.Write(&exth, binary.BigEndian, uint32(12+8+len(exthBody)))
	_ = binary.Write(&exth, binary.BigEndian, uint32(1))
	_ = binary.Write(&exth, binary.BigEndian, uint32(100))
	_ = binary.Write(&exth, binary.BigEndian, uint32(8+len(exthBody)))
	exth.Write(exthBody)
	const mobiLen = 224
	nameOffset := 16 + mobiLen + exth.Len() + 16
	record0 := make([]byte, nameOffset+len(name))
	binary.BigEndian.PutUint16(record0[0:], 1)
	binary.BigEndian.PutUint32(record0[4:], uint32(len(body)))
	binary.BigEndian.PutUint16(record0[8:], 1)
	binary.BigEndian.PutUint16(record0[10:], 4096)
	copy(record0[16:20], "MOBI")
	binary.BigEndian.PutUint32(record0[20:], mobiLen)
	binary.BigEndian.PutUint32(record0[28:], 65001)
	binary.BigEndian.PutUint32(record0[80:], 2)
	copy(record0[16+mobiLen:], exth.Bytes())
	copy(record0[nameOffset:], name)
	binary.BigEndian.PutUint32(record0[84:], uint32(nameOffset))
	binary.BigEndian.PutUint32(record0[88:], uint32(len(name)))
	binary.BigEndian.PutUint32(record0[108:], 2)
	binary.BigEndian.PutUint32(record0[128:], 1<<6)
	records := [][]byte{record0, append([]byte(body), 0, 0), CoverPNG}
	out := make([]byte, 78+8*len(records))
	copy(out[:32], name)
	binary.BigEndian.PutUint16(out[76:], uint16(len(records)))
	offset := len(out)
	for i, rec := range records {
		binary.BigEndian.PutUint32(out[78+i*8:], uint32(offset))
		out = append(out, rec...)
		offset += len(rec)
	}
	return out
}

func TXT() []byte {
	return []byte("开场白。\n\n第二段。\n\n第一章 启程\n正文第一章。\n\n第二章 深入\n正文第二章。")
}

func PDF() []byte {
	objects := []string{
		`<< /Type /Catalog /Pages 2 0 R >>`,
		`<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Resources << /Font << /F1 5 0 R >> >> /Contents 6 0 R >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Resources << /Font << /F1 5 0 R >> >> /Contents 7 0 R >>`,
		`<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>`,
	}
	for _, text := range []string{"First page", "Second page"} {
		stream := fmt.Sprintf("BT /F1 18 Tf 40 320 Td (%s) Tj ET", text)
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}
	objects = append(objects, `<< /Title (Offline Reading) /Author (Test Author) >>`)
	var out strings.Builder
	out.WriteString("%PDF-1.7\n")
	offsets := []int{0}
	for i, object := range objects {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 8 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return []byte(out.String())
}
