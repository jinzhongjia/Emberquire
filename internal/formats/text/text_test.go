package text

import (
	"bytes"
	"strings"
	"testing"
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
	if _, err := Open(bytes.NewReader([]byte{0xff, 0xfe, 0x00, 0x01}), 4); err == nil {
		t.Fatal("accepted non UTF-8 text")
	}
	if _, err := Open(bytes.NewReader(nil), 0); err == nil {
		t.Fatal("accepted empty text")
	}
}
