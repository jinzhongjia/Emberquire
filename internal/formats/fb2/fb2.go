// Package fb2 parses FictionBook (.fb2) files into plain-text sections
// that render through the text pipeline. FictionBook is a single XML
// document; binary elements (covers) are skipped, not embedded.
package fb2

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"emberquire/internal/formats/text"
)

const maxFB2Bytes = 64 << 20
const maxSections = 4000

// Document is the parsed book; Sections render through text.Document.
type Document struct {
	Title    string
	Author   string
	Sections []text.Section
}

// Open parses a FictionBook stream into sections plus title/author
// metadata, all bounded by the same size caps as plain text.
func Open(reader io.Reader, size int64) (*Document, error) {
	if size <= 0 || size > maxFB2Bytes {
		return nil, errors.New("fb2 size outside supported range")
	}
	dec := xml.NewDecoder(io.LimitReader(reader, maxFB2Bytes+1))
	var doc Document
	var sections []text.Section
	var cur, curTitle strings.Builder
	var metaField, authorPart string
	var firstName, lastName strings.Builder
	inBody, inSection, inTitle, inPara := false, false, false, 0
	sawBook := false
	flush := func() {
		body := strings.TrimSpace(cur.String())
		cur.Reset()
		name := strings.TrimSpace(curTitle.String())
		curTitle.Reset()
		if body == "" {
			return
		}
		if len(sections) >= maxSections {
			sections[len(sections)-1].Text += "\n\n" + body
			return
		}
		if name == "" {
			name = "正文"
		}
		sections = append(sections, text.Section{Title: name, Text: body})
	}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("invalid FB2: " + err.Error())
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "FictionBook":
				sawBook = true
			case "book-title":
				metaField = "title"
			case "first-name", "last-name", "nickname":
				authorPart = t.Name.Local
			case "author":
				firstName.Reset()
				lastName.Reset()
			case "body":
				inBody = true
			case "section":
				if inBody {
					inSection = true
				}
			case "title":
				if inSection {
					inTitle = true
				}
			case "p", "v", "subtitle":
				inPara++
			case "empty-line":
				if inSection && !inTitle {
					cur.WriteString("\n\n")
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "book-title":
				metaField = ""
			case "first-name", "last-name", "nickname":
				authorPart = ""
			case "author":
				doc.Author = strings.TrimSpace(strings.Join(
					[]string{strings.TrimSpace(firstName.String()), strings.TrimSpace(lastName.String())}, " "))
			case "body":
				inBody = false
			case "section":
				if inSection {
					flush()
					inSection = false
				}
			case "title":
				inTitle = false
			case "p", "v", "subtitle":
				if inPara > 0 {
					inPara--
					if inSection && !inTitle {
						cur.WriteByte('\n')
					}
				}
			}
		case xml.CharData:
			data := strings.TrimSpace(string(t))
			if data == "" {
				continue
			}
			switch {
			case metaField == "title":
				doc.Title = data
			case authorPart == "first-name":
				firstName.WriteString(data)
			case authorPart == "last-name":
				lastName.WriteString(data)
			case authorPart == "nickname" && doc.Author == "":
				doc.Author = data
			case inTitle && inSection:
				if curTitle.Len() > 0 {
					curTitle.WriteByte(' ')
				}
				curTitle.WriteString(data)
			case inSection && inPara > 0:
				if cur.Len() > 0 {
					cur.WriteByte(' ')
				}
				cur.WriteString(data)
			}
		}
	}
	if !sawBook {
		return nil, errors.New("not a FictionBook document")
	}
	flush()
	if len(sections) == 0 {
		return nil, errors.New("fb2 has no readable sections")
	}
	doc.Sections = sections
	return &doc, nil
}

// HTML renders one section like text.Document does.
func (d *Document) HTML(index int) ([]byte, error) {
	return (&text.Document{Sections: d.Sections}).HTML(index)
}
