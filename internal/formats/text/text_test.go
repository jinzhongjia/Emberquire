package text

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	xunicode "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

func TestOpenSplitsChapters(t *testing.T) {
	content := "前言内容第一行。\n\n第二行。\n\n第一章 开始\n正文A\n\n正文B\n第二章 继续\n正文C"
	doc, err := Open(bytes.NewReader([]byte(content)), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Sections) != 3 {
		t.Fatalf("sections: %+v", doc.Sections)
	}
	if doc.Sections[0].Title != "正文" || doc.Sections[1].Title != "第一章 开始" || doc.Sections[2].Title != "第二章 继续" {
		t.Fatalf("titles: %+v", doc.Sections)
	}
	page, err := doc.HTML(1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "正文A") || !strings.Contains(string(page), "正文B") {
		t.Fatalf("html: %s", page)
	}
	if _, err := doc.HTML(3); err == nil {
		t.Fatal("served section outside document")
	}
}

func TestOpenEscapesMarkup(t *testing.T) {
	content := "标题不重要\n<script>alert(1)</script>\n"
	doc, err := Open(bytes.NewReader([]byte(content)), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	page, err := doc.HTML(0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), "<script>") {
		t.Fatalf("unescaped markup: %s", page)
	}
}

func TestOpenRejectsInvalidText(t *testing.T) {
	if _, err := Open(bytes.NewReader(bytes.Repeat([]byte{0x00}, 64)), 64); err == nil {
		t.Fatal("accepted binary text")
	}
	if _, err := Open(bytes.NewReader(nil), 0); err == nil {
		t.Fatal("accepted empty text")
	}
}

func TestOpenDecodesLegacyEncodings(t *testing.T) {
	gbk, err := io.ReadAll(transform.NewReader(strings.NewReader("第一章 开始\n正文内容。"), simplifiedchinese.GB18030.NewEncoder()))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Open(bytes.NewReader(gbk), int64(len(gbk)))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Sections[0].Title != "第一章 开始" || !strings.Contains(doc.Sections[0].Text, "正文内容") {
		t.Fatalf("gb18030: %+v", doc.Sections)
	}
	var utf16 bytes.Buffer
	if _, err := transform.NewWriter(&utf16, xunicode.UTF16(xunicode.LittleEndian, xunicode.UseBOM).NewEncoder()).Write([]byte("第二段。")); err != nil {
		t.Fatal(err)
	}
	doc, err = Open(bytes.NewReader(utf16.Bytes()), int64(utf16.Len()))
	if err != nil || !strings.Contains(doc.Sections[0].Text, "第二段") {
		t.Fatalf("utf16: %+v %v", doc, err)
	}
	binary := append([]byte{0x00, 0x01, 0x02, 0x03}, bytes.Repeat([]byte{0x00}, 100)...)
	if _, err := Open(bytes.NewReader(binary), int64(len(binary))); err == nil {
		t.Fatal("accepted binary garbage")
	}
}

func TestOpenMarkdown(t *testing.T) {
	src := "# 第一章\n\n开篇。\n\n## 小节\n\n内容。\n\n# 第二章\n\n后续。"
	doc, err := OpenMarkdown(strings.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Sections) != 3 || doc.Sections[0].Title != "第一章" || doc.Sections[2].Title != "第二章" {
		t.Fatalf("sections: %+v", doc.Sections)
	}
	if !strings.Contains(doc.Sections[1].Text, "内容") {
		t.Fatalf("text: %q", doc.Sections[1].Text)
	}
}

func TestOpenHTML(t *testing.T) {
	src := `<html><body><h1>标题一</h1><p>第一段。</p><script>alert(1)</script><h2>标题二</h2><p>第二段。</p></body></html>`
	doc, err := OpenHTML(strings.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Sections) != 2 || doc.Sections[0].Title != "标题一" {
		t.Fatalf("sections: %+v", doc.Sections)
	}
	if strings.Contains(doc.Sections[0].Text, "alert") || !strings.Contains(doc.Sections[0].Text, "第一段") {
		t.Fatalf("text: %q", doc.Sections[0].Text)
	}
}
