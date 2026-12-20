package mobi

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func buildMOBI(name, author, body string, image []byte) []byte {
	recordCount := 2
	if len(image) > 0 {
		recordCount = 3
	}
	var exth bytes.Buffer
	exthBody := []byte(author)
	extra := 12 + 8 + len(exthBody)
	exth.WriteString("EXTH")
	_ = binary.Write(&exth, binary.BigEndian, uint32(extra))
	_ = binary.Write(&exth, binary.BigEndian, uint32(1))
	_ = binary.Write(&exth, binary.BigEndian, uint32(100))
	_ = binary.Write(&exth, binary.BigEndian, uint32(8+len(exthBody)))
	exth.Write(exthBody)

	mobiLen := 224
	header := make([]byte, 16+mobiLen+exth.Len()+64)
	binary.BigEndian.PutUint16(header[0:], 1) // no compression
	binary.BigEndian.PutUint32(header[4:], uint32(len(body)))
	binary.BigEndian.PutUint16(header[8:], 1) // one text record
	binary.BigEndian.PutUint16(header[10:], 4096)
	copy(header[16:20], "MOBI")
	binary.BigEndian.PutUint32(header[20:], uint32(mobiLen))
	binary.BigEndian.PutUint32(header[28:], 65001)
	binary.BigEndian.PutUint32(header[80:], uint32(2)) // first non-book record
	copy(header[16+mobiLen:], exth.Bytes())
	nameOffset := 16 + mobiLen + exth.Len() + 16
	copy(header[nameOffset:], name)
	binary.BigEndian.PutUint32(header[84:], uint32(nameOffset))
	binary.BigEndian.PutUint32(header[88:], uint32(len(name)))
	binary.BigEndian.PutUint32(header[108:], uint32(recordCount-1))
	binary.BigEndian.PutUint32(header[128:], 1<<6)
	record0 := header[:nameOffset+len(name)]

	records := [][]byte{record0, append([]byte(body), 0, 0)}
	if len(image) > 0 {
		records = append(records, image)
	}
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

var pngImage = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}

func TestOpen(t *testing.T) {
	body := `<html><body><h1>第一章 启程</h1><p>正文内容。</p><img recindex="1"><mbp:pagebreak/><h1>第二章 深入</h1><p>第二章文字。</p></body></html>`
	data := buildMOBI("MOBI 样书", "作者甲", body, pngImage)
	doc, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "MOBI 样书" || doc.Author != "作者甲" {
		t.Fatalf("metadata: %q %q", doc.Title, doc.Author)
	}
	if len(doc.Sections) != 2 || doc.Sections[0].Title != "第一章 启程" || doc.Sections[1].Title != "第二章 深入" {
		t.Fatalf("sections: %+v", doc.Sections)
	}
	if !strings.Contains(doc.Sections[0].HTML, `src="mobi-image:1"`) {
		t.Fatalf("image not rewritten: %s", doc.Sections[0].HTML)
	}
	if !strings.Contains(doc.Text(1), "第二章文字") {
		t.Fatalf("text: %q", doc.Text(1))
	}
	cover, ext := doc.Cover()
	if ext != "png" || !bytes.Equal(cover, pngImage) {
		t.Fatalf("cover: %q %d bytes", ext, len(cover))
	}
	if got, e, err := doc.Image(bytes.NewReader(data), 1); err != nil || e != "png" || !bytes.Equal(got, pngImage) {
		t.Fatalf("image: %v %q", err, e)
	}
	if _, _, err := doc.Image(bytes.NewReader(data), 9); err == nil {
		t.Fatal("served image outside records")
	}
}

func TestDecompress(t *testing.T) {
	// "abc" + back reference distance 3 length 3 => "abcabc", then 0xC0|'X' => " X"
	src := []byte{'a', 'b', 'c', 0x80, byte(3<<3 | 0), 0xC0 | 'X'}
	out, err := decompress(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "abcabc X" {
		t.Fatalf("decompressed %q", out)
	}
}

func FuzzOpen(f *testing.F) {
	f.Add(buildMOBI("x", "y", "<p>body</p>", pngImage))
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := Open(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return
		}
		for i := range doc.Sections {
			doc.Text(i)
		}
		for i := -1; i <= len(doc.records)+1; i++ {
			_, _, _ = doc.Image(bytes.NewReader(data), i)
		}
	})
}

func TestOpenRejectsBadBooks(t *testing.T) {
	if _, err := Open(bytes.NewReader([]byte("not a book")), 10); err == nil {
		t.Fatal("accepted tiny file")
	}
	data := buildMOBI("x", "", "body", nil)
	off := int64(binary.BigEndian.Uint32(data[78:]))
	copy(data[off+16:off+20], "FAKE")
	if _, err := Open(bytes.NewReader(data), int64(len(data))); err == nil {
		t.Fatal("accepted non-MOBI record zero")
	}
	data = buildMOBI("x", "", "body", nil)
	binary.BigEndian.PutUint16(data[off+12:], 1) // encryption type
	if _, err := Open(bytes.NewReader(data), int64(len(data))); err == nil {
		t.Fatal("accepted DRM-encrypted book")
	}
}
