package text

import (
	"bytes"
	"errors"
	"html"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
	"golang.org/x/text/encoding/simplifiedchinese"
	xunicode "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

const MaxTextBytes = 64 << 20
const maxSections = 20000

var heading = regexp.MustCompile(`^(第[一二三四五六七八九十百千零〇0-9]+[章节卷部回篇]|Chapter\s+\w+|CHAPTER\s+\w+|卷\s*[0-9一二三四五六七八九十]+)`)

// decode returns the text as UTF-8. Accepts UTF-8 (with optional BOM),
// UTF-16 with BOM, and falls back to GB18030 for legacy Chinese files.
func decode(data []byte) (string, error) {
	if len(data) >= 3 && bytes.Equal(data[:3], []byte{0xEF, 0xBB, 0xBF}) {
		data = data[3:]
	}
	if utf8.Valid(data) {
		if !printable(string(data)) {
			return "", errors.New("text must be UTF-8, UTF-16 or GB18030")
		}
		return string(data), nil
	}
	if len(data) >= 2 && (bytes.Equal(data[:2], []byte{0xFF, 0xFE}) || bytes.Equal(data[:2], []byte{0xFE, 0xFF})) {
		decoded, err := io.ReadAll(transform.NewReader(bytes.NewReader(data), xunicode.BOMOverride(xunicode.UTF8.NewDecoder())))
		if err == nil && utf8.Valid(decoded) && printable(string(decoded)) {
			return string(decoded), nil
		}
	}
	decoded, err := io.ReadAll(transform.NewReader(bytes.NewReader(data), simplifiedchinese.GB18030.NewDecoder()))
	if err != nil || !utf8.Valid(decoded) || !printable(string(decoded)) {
		return "", errors.New("text must be UTF-8, UTF-16 or GB18030")
	}
	return string(decoded), nil
}

// printable rejects decoded content with too many control characters,
// which indicates a binary file rather than a legacy-encoded text.
func printable(s string) bool {
	runes := []rune(s)
	if len(runes) == 0 {
		return false
	}
	bad := 0
	for _, r := range runes {
		if unicode.Is(unicode.Cc, r) && r != '\n' && r != '\t' && r != '\r' || unicode.Is(unicode.Cs, r) || r == utf8.RuneError {
			bad++
		}
	}
	return bad*50 <= len(runes)
}

type Section struct {
	Title string
	Text  string
}

type Document struct {
	Sections []Section
}

func Open(reader io.Reader, size int64) (*Document, error) {
	if size <= 0 || size > MaxTextBytes {
		return nil, errors.New("text size outside supported range")
	}
	data, err := io.ReadAll(io.LimitReader(reader, MaxTextBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > MaxTextBytes {
		return nil, errors.New("text exceeds size limit")
	}
	text, err := decode(data)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var sections []Section
	var title strings.Builder
	var body strings.Builder
	flush := func() {
		text := strings.TrimSpace(body.String())
		body.Reset()
		if text == "" {
			return
		}
		if len(sections) >= maxSections {
			sections[len(sections)-1].Text += "\n\n" + text
			return
		}
		name := strings.TrimSpace(title.String())
		title.Reset()
		if name == "" {
			name = "正文"
		}
		sections = append(sections, Section{Title: name, Text: text})
	}
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if trimmed := strings.TrimSpace(line); trimmed != "" && len([]rune(trimmed)) <= 60 && heading.MatchString(trimmed) {
			flush()
			title.WriteString(trimmed)
			continue
		}
		if line == "" {
			body.WriteString("\n\n")
			continue
		}
		body.WriteString(line)
		body.WriteByte('\n')
	}
	flush()
	if len(sections) == 0 {
		return nil, errors.New("text has no readable content")
	}
	return &Document{Sections: sections}, nil
}

func (d *Document) HTML(index int) ([]byte, error) {
	if index < 0 || index >= len(d.Sections) {
		return nil, errors.New("text section outside document")
	}
	section := d.Sections[index]
	var out strings.Builder
	out.WriteString("<html><head><title>")
	out.WriteString(html.EscapeString(section.Title))
	out.WriteString("</title></head><body><h1>")
	out.WriteString(html.EscapeString(section.Title))
	out.WriteString("</h1>")
	for _, para := range strings.Split(section.Text, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		out.WriteString("<p>")
		out.WriteString(strings.ReplaceAll(html.EscapeString(para), "\n", "<br>"))
		out.WriteString("</p>")
	}
	out.WriteString("</body></html>")
	return []byte(out.String()), nil
}

var mdHeading = regexp.MustCompile(`^#{1,6}\s+\S`)

// OpenMarkdown parses a Markdown file into sections split at ATX
// headings; markup is kept as literal text (safe, readable).
func OpenMarkdown(reader io.Reader, size int64) (*Document, error) {
	if size <= 0 || size > MaxTextBytes {
		return nil, errors.New("markdown size outside supported range")
	}
	data, err := io.ReadAll(io.LimitReader(reader, MaxTextBytes+1))
	if err != nil {
		return nil, err
	}
	text, err := decode(data)
	if err != nil {
		return nil, err
	}
	var sections []Section
	var title strings.Builder
	var body strings.Builder
	flush := func() {
		content := strings.TrimSpace(body.String())
		body.Reset()
		if content == "" {
			title.Reset()
			return
		}
		if len(sections) >= maxSections {
			sections[len(sections)-1].Text += "\n\n" + content
			return
		}
		name := strings.TrimSpace(title.String())
		title.Reset()
		if name == "" {
			name = "正文"
		}
		sections = append(sections, Section{Title: name, Text: content})
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if mdHeading.MatchString(strings.TrimSpace(line)) {
			flush()
			title.WriteString(strings.TrimSpace(strings.TrimLeft(line, "#")))
			continue
		}
		body.WriteString(line)
		body.WriteByte('\n')
	}
	flush()
	if len(sections) == 0 {
		return nil, errors.New("markdown has no readable content")
	}
	return &Document{Sections: sections}, nil
}

// OpenHTML extracts visible text from an HTML file into sections split
// at h1/h2 headings. All markup is dropped; this is a text import, not
// an HTML renderer, so scripts and styles never reach the reader.
func OpenHTML(reader io.Reader, size int64) (*Document, error) {
	if size <= 0 || size > MaxTextBytes {
		return nil, errors.New("html size outside supported range")
	}
	data, err := io.ReadAll(io.LimitReader(reader, MaxTextBytes+1))
	if err != nil {
		return nil, err
	}
	node, err := xhtml.Parse(io.MultiReader(bytes.NewReader(data)))
	if err != nil {
		return nil, errors.New("invalid HTML")
	}
	var sections []Section
	var title strings.Builder
	var body strings.Builder
	skip := 0
	flush := func() {
		content := strings.TrimSpace(body.String())
		body.Reset()
		if content == "" {
			title.Reset()
			return
		}
		if len(sections) >= maxSections {
			sections[len(sections)-1].Text += "\n\n" + content
			return
		}
		name := strings.TrimSpace(title.String())
		title.Reset()
		if name == "" {
			name = "正文"
		}
		sections = append(sections, Section{Title: name, Text: content})
	}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "template", "iframe", "object":
				skip++
				defer func() { skip-- }()
				return
			case "h1", "h2":
				flush()
				var inner func(*xhtml.Node)
				inner = func(m *xhtml.Node) {
					if m.Type == xhtml.TextNode {
						title.WriteString(m.Data)
					}
					for c := m.FirstChild; c != nil; c = c.NextSibling {
						inner(c)
					}
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					inner(c)
				}
				return
			case "p", "h3", "h4", "h5", "h6", "li", "blockquote", "pre", "tr", "div", "section", "article":
				defer func() { body.WriteByte('\n') }()
			}
		}
		if n.Type == xhtml.TextNode && skip == 0 {
			if text := strings.TrimSpace(n.Data); text != "" {
				body.WriteString(text)
				body.WriteByte(' ')
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(node)
	flush()
	if len(sections) == 0 {
		return nil, errors.New("html has no readable content")
	}
	return &Document{Sections: sections}, nil
}
