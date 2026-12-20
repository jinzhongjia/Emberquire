// Package mobi reads MOBI/AZW3 (KF8) books: PalmDB containers with
// PalmDOC-compressed HTML text records and embedded image records.
package mobi

import (
	"encoding/binary"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxBookBytes = 200 << 20
const maxRecords = 65535
const maxExpanded = 512 << 20

var errFormat = errors.New("invalid MOBI book")

type Document struct {
	Title    string
	Author   string
	Sections []Section

	cover     []byte
	coverExt  string
	imageBase int // record index of image recindex 1
	records   []record
	expanded  int64
}

type Section struct {
	Title string
	HTML  string
}

type record struct {
	offset uint32
	length uint32
}

func Open(reader io.ReaderAt, size int64) (*Document, error) {
	if size < 78+16 || size > MaxBookBytes {
		return nil, errFormat
	}
	header := make([]byte, 78)
	if _, err := reader.ReadAt(header, 0); err != nil {
		return nil, errFormat
	}
	count := int(binary.BigEndian.Uint16(header[76:]))
	if count < 2 || count > maxRecords {
		return nil, errFormat
	}
	table := make([]byte, 8*count)
	if _, err := reader.ReadAt(table, 78); err != nil {
		return nil, errFormat
	}
	records := make([]record, count)
	for i := range records {
		records[i].offset = binary.BigEndian.Uint32(table[i*8:])
		if int64(records[i].offset) < int64(78+8*count) || int64(records[i].offset) >= size {
			return nil, errFormat
		}
		if i > 0 {
			if records[i].offset <= records[i-1].offset {
				return nil, errFormat
			}
			records[i-1].length = records[i].offset - records[i-1].offset
		}
	}
	records[count-1].length = uint32(size) - records[count-1].offset
	first, err := readRecord(reader, records[0])
	if err != nil || len(first) < 256 {
		return nil, errFormat
	}
	compression := binary.BigEndian.Uint16(first[0:])
	if compression != 1 && compression != 2 {
		return nil, errors.New("unsupported MOBI compression (HUFF/CDIC not supported)")
	}
	if encryption := binary.BigEndian.Uint16(first[12:]); encryption != 0 {
		return nil, errors.New("DRM-encrypted MOBI books are not supported")
	}
	textLength := int64(binary.BigEndian.Uint32(first[4:]))
	textRecords := int(binary.BigEndian.Uint16(first[8:]))
	if textRecords == 0 || 1+textRecords > len(records) {
		return nil, errFormat
	}
	if string(first[16:20]) != "MOBI" {
		return nil, errFormat
	}
	mobiLength := int(binary.BigEndian.Uint32(first[20:]))
	if mobiLength < 116 || 16+mobiLength > len(first) {
		return nil, errFormat
	}
	encoding := binary.BigEndian.Uint32(first[28:])
	if encoding != 65001 && encoding != 1252 {
		return nil, fmt.Errorf("unsupported MOBI text encoding %d", encoding)
	}
	doc := &Document{records: records, imageBase: -1}
	fullName := ""
	if nameOffset, nameLength := binary.BigEndian.Uint32(first[84:]), binary.BigEndian.Uint32(first[88:]); nameOffset > 0 && int64(nameOffset)+int64(nameLength) <= int64(len(first)) {
		fullName = string(first[nameOffset : nameOffset+nameLength])
	}
	if doc.imageBase = int(int32(binary.BigEndian.Uint32(first[108:]))); doc.imageBase < 0 || doc.imageBase >= len(records) {
		doc.imageBase = -1
	}
	if exthFlags := binary.BigEndian.Uint32(first[128:]); exthFlags&(1<<6) != 0 {
		doc.readEXTH(first[16+mobiLength:])
	}
	if doc.Title == "" {
		doc.Title = strings.TrimSpace(strings.Trim(fullName, "\x00"))
	}
	if doc.Title == "" {
		doc.Title = strings.TrimSpace(strings.Trim(string(header[:32]), "\x00 "))
	}
	body, err := doc.text(reader, records[1:1+textRecords], compression, textLength)
	if err != nil {
		return nil, err
	}
	body = rewriteImages(body)
	doc.Sections = splitSections(body)
	if len(doc.Sections) == 0 {
		return nil, errors.New("MOBI book has no readable text")
	}
	doc.images(reader)
	return doc, nil
}

func readRecord(reader io.ReaderAt, rec record) ([]byte, error) {
	if rec.length > 64<<20 {
		return nil, errFormat
	}
	data := make([]byte, rec.length)
	_, err := reader.ReadAt(data, int64(rec.offset))
	return data, err
}

func (d *Document) readEXTH(data []byte) {
	if len(data) < 12 || string(data[:4]) != "EXTH" {
		return
	}
	count := int(binary.BigEndian.Uint32(data[8:]))
	data = data[12:]
	for i := 0; i < count && len(data) >= 8; i++ {
		kind, length := binary.BigEndian.Uint32(data), int(binary.BigEndian.Uint32(data[4:]))
		if length < 8 || length > len(data) {
			return
		}
		value := strings.TrimSpace(strings.Trim(string(data[8:length]), "\x00"))
		switch kind {
		case 100:
			d.Author = value
		case 503:
			if d.Title == "" {
				d.Title = value
			}
		}
		data = data[length:]
	}
}

func (d *Document) text(reader io.ReaderAt, records []record, compression uint16, textLength int64) (string, error) {
	var out strings.Builder
	for _, rec := range records {
		if int64(out.Len()) > maxExpanded {
			return "", errors.New("MOBI text exceeds expansion limit")
		}
		data, err := readRecord(reader, rec)
		if err != nil {
			return "", errFormat
		}
		data = trimTrailing(data)
		if compression == 2 {
			if data, err = decompress(data); err != nil {
				return "", err
			}
		}
		out.Write(data)
	}
	text := out.String()
	if int64(len(text)) > textLength+1<<20 {
		text = text[:textLength]
	}
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "")
	}
	return text, nil
}

// trimTrailing removes the trailing multibyte-overlap and extra-data bytes
// each PalmDOC text record carries, so record boundaries stay clean UTF-8.
func trimTrailing(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	// The last byte counts multibyte-overlap bytes preceding it; the byte
	// before that flags up to four extra-data entries that must be cut too.
	extra := int(data[len(data)-1]) + 1
	data = data[:max(0, len(data)-extra)]
	if len(data) == 0 {
		return data
	}
	flags := data[len(data)-1]
	for i := 0; i < 4 && len(data) > 1; i++ {
		if flags&(1<<i) == 0 {
			continue
		}
		data = data[:len(data)-1]
	}
	return data
}

// decompress inflates one PalmDOC LZ77 record.
func decompress(src []byte) ([]byte, error) {
	out := make([]byte, 0, len(src)*4)
	for i := 0; i < len(src); {
		c := src[i]
		i++
		switch {
		case c >= 0xC0:
			out = append(out, ' ', c&0x7F)
		case c >= 0x80:
			if i >= len(src) {
				return nil, errors.New("truncated PalmDOC stream")
			}
			c2 := src[i]
			i++
			distance := (int(c&0x3F)<<8 | int(c2)) >> 3
			length := int(c2&0x07) + 3
			if distance == 0 || distance > len(out) {
				return nil, errors.New("corrupt PalmDOC back reference")
			}
			for j := 0; j < length; j++ {
				out = append(out, out[len(out)-distance])
			}
		case c >= 0x09:
			out = append(out, c)
		default:
			if i+int(c) > len(src) {
				return nil, errors.New("truncated PalmDOC literal")
			}
			out = append(out, src[i:i+int(c)]...)
			i += int(c)
		}
	}
	return out, nil
}

var (
	pagebreak = regexp.MustCompile(`(?i)<mbp:pagebreak\s*/?>`)
	hTag      = regexp.MustCompile(`(?i)<h[1-3][^>]*>(.*?)</h[1-3]>`)
	tags      = regexp.MustCompile(`<[^>]*>`)
	recIndex  = regexp.MustCompile(`(?i)<img\b[^>]*\brecindex="?([0-9]+)"?[^>]*>`)
)

func rewriteImages(body string) string {
	return recIndex.ReplaceAllString(body, `<img src="mobi-image:$1" alt="">`)
}

func splitSections(body string) []Section {
	parts := pagebreak.Split(body, -1)
	if len(parts) < 2 {
		parts = []string{body}
	}
	sections := make([]Section, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if tags.ReplaceAllString(part, "") == "" && !strings.Contains(part, "mobi-image:") {
			continue
		}
		title := ""
		if match := hTag.FindStringSubmatch(part); match != nil {
			title = strings.TrimSpace(html.UnescapeString(tags.ReplaceAllString(match[1], "")))
		}
		if title == "" {
			title = fmt.Sprintf("第 %d 节", len(sections)+1)
		}
		sections = append(sections, Section{Title: title, HTML: part})
	}
	return sections
}

// images extracts the cover (first image record) and keeps record data lazily.
func (d *Document) images(reader io.ReaderAt) {
	if d.imageBase < 0 {
		return
	}
	data, err := readRecord(reader, d.records[d.imageBase])
	if err != nil {
		return
	}
	if ext := imageExt(data); ext != "" {
		d.cover, d.coverExt = data, ext
	}
}

func imageExt(data []byte) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "jpg"
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return "png"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "gif"
	}
	return ""
}

// Image returns the bytes and format extension of image record index n
// (1-based recindex), reading it from the underlying file.
func (d *Document) Image(reader io.ReaderAt, n int) ([]byte, string, error) {
	if d.imageBase < 0 || n < 1 || d.imageBase+n-1 >= len(d.records) {
		return nil, "", errors.New("image outside MOBI records")
	}
	data, err := readRecord(reader, d.records[d.imageBase+n-1])
	if err != nil {
		return nil, "", errFormat
	}
	if ext := imageExt(data); ext == "" {
		return nil, "", errors.New("MOBI record is not a supported image")
	} else {
		return data, ext, nil
	}
}

// Cover returns the embedded cover image.
func (d *Document) Cover() ([]byte, string) {
	return d.cover, d.coverExt
}

// Text returns the visible text of a section for indexing.
func (d *Document) Text(index int) string {
	if index < 0 || index >= len(d.Sections) {
		return ""
	}
	text := tags.ReplaceAllString(d.Sections[index].HTML, " ")
	return strings.Join(strings.Fields(html.UnescapeString(text)), " ")
}
