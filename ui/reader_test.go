package ui

import (
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/formats/epub"
	"emberquire/internal/render"
	"github.com/egoist/mygo/ui"
)

func TestReaderTOC(t *testing.T) {
	session := &render.Session{
		Book:  core.Book{Title: "目录书", Format: "epub"},
		Count: 2,
		TOC:   []epub.TOCEntry{{Label: "第一章", Index: 0}, {Label: "第二节", Index: 1, Depth: 1}},
	}
	a := &App{reader: session, toc: true}
	tt := ui.NewTester(a.view, 1080, 720)
	for _, want := range []string{"目录", "第一章", "　第二节", "1 / 2 章", "目录书"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
}

func TestReaderNoTOCButton(t *testing.T) {
	session := &render.Session{Book: core.Book{Title: "Plain PDF", Format: "pdf"}, Count: 3}
	a := &App{reader: session}
	tt := ui.NewTester(a.view, 1080, 720)
	if tt.HasText("目录") || !tt.HasText("1 / 3 页") {
		t.Fatalf("unexpected view: %v", tt.Texts())
	}
}
