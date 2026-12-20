package text

import (
	"errors"
	"html"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxTextBytes = 64 << 20
const maxSections = 20000

var heading = regexp.MustCompile(`^(第[一二三四五六七八九十百千零〇0-9]+[章节卷部回篇]|Chapter\s+\w+|CHAPTER\s+\w+|卷\s*[0-9一二三四五六七八九十]+)`)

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
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	if !utf8.Valid(data) {
		return nil, errors.New("text must be UTF-8")
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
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
