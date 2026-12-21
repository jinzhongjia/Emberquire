package testutil

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"sort"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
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

// EmbeddedFontEPUB builds a one-chapter EPUB with an embedded TrueType
// font and a @font-face rule for it.
func EmbeddedFontEPUB(t testing.TB) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeText := func(name, content string) {
		writer, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(writer, content); err != nil {
			t.Fatal(err)
		}
	}
	writeBytes := func(name string, content []byte) {
		writer, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	writeText("mimetype", "application/epub+zip")
	writeText("META-INF/container.xml", `<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	writeText("OPS/book.opf", `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:identifier id="id">urn:uuid:embedded-font-e2e</dc:identifier><dc:title>嵌入字体</dc:title><dc:creator>测试作者</dc:creator></metadata><manifest><item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/><item id="css" href="book.css" media-type="text/css"/><item id="font" href="fonts/book.ttf" media-type="font/ttf"/></manifest><spine><itemref idref="c1"/></spine></package>`)
	writeText("OPS/book.css", `@font-face { font-family: "Book Font"; src: url(fonts/book.ttf) format("truetype"); } body { font-family: "Book Font", serif; }`)
	writeText("OPS/ch1.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><head><link rel="stylesheet" type="text/css" href="book.css"/></head><body><h1>嵌入字体</h1><p>Embedded font sample: iiiiiiii mmmmmmmm</p><p>嵌入字体测试正文。</p></body></html>`)
	writeBytes("OPS/fonts/book.ttf", gomono.TTF)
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

// rar5Store builds a minimal RAR5 archive with stored (uncompressed)
// file entries — enough for parsers and tests.
func rar5Store(files map[string][]byte) []byte {
	varint := func(v uint64) []byte {
		var b [10]byte
		n := 0
		for v >= 0x80 {
			b[n] = byte(v) | 0x80
			v >>= 7
			n++
		}
		b[n] = byte(v)
		return b[:n+1]
	}
	block := func(typ, flags uint64, data []byte) []byte {
		payload := append(append(varint(typ), varint(flags)...), data...)
		head := append(varint(uint64(len(payload))), payload...)
		crc := crc32.ChecksumIEEE(head)
		return append([]byte{byte(crc), byte(crc >> 8), byte(crc >> 16), byte(crc >> 24)}, head...)
	}
	var out bytes.Buffer
	out.Write([]byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x01, 0x00})
	out.Write(block(1, 0, varint(0))) // MAIN
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data := files[name]
		crc := crc32.ChecksumIEEE(data)
		var f bytes.Buffer
		f.Write(varint(uint64(len(data)))) // data (packed) size
		f.Write(varint(0x0004))            // file flags: has CRC32
		f.Write(varint(uint64(len(data)))) // unpacked size
		f.Write(varint(0))                 // attrs
		f.Write([]byte{byte(crc), byte(crc >> 8), byte(crc >> 16), byte(crc >> 24)})
		f.Write(varint(0)) // comp info: method store
		f.Write(varint(1)) // host os: unix
		f.Write(varint(uint64(len(name))))
		f.WriteString(name)
		out.Write(block(2, 0x0002, f.Bytes())) // FILE with data
		out.Write(data)
	}
	out.Write(block(5, 0, varint(0))) // END
	return out.Bytes()
}

// CBR builds a two-page CBR comic archive with PNG page images.
func CBR() []byte {
	return rar5Store(map[string][]byte{
		"02.png":   append(bytes.Clone(CoverPNG), 2),
		"01.png":   append(bytes.Clone(CoverPNG), 1),
		"info.txt": []byte("credits"),
	})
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

// PDFOutline builds a two-page PDF with one outline bookmark targeting
// the second page.
func PDFOutline() []byte {
	objects := []string{
		`<< /Type /Catalog /Pages 2 0 R /Outlines 8 0 R >>`,
		`<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Resources << /Font << /F1 5 0 R >> >> /Contents 6 0 R >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Resources << /Font << /F1 5 0 R >> >> /Contents 7 0 R >>`,
		`<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>`,
	}
	for _, text := range []string{"First page", "Second page"} {
		stream := fmt.Sprintf("BT /F1 18 Tf 40 320 Td (%s) Tj ET", text)
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}
	objects = append(objects,
		`<< /Type /Outlines /First 9 0 R /Last 9 0 R /Count 1 >>`,
		`<< /Title (Chapter Two) /Parent 8 0 R /Dest [4 0 R /Fit] >>`,
		`<< /Title (Outlined) /Author (Test) >>`)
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
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 10 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return []byte(out.String())
}
