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
	a := &App{reader: session, panel: "toc", settingsOpen: true}
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	for _, want := range []string{"目录", "第一章", "　第二节", "1 / 2 章", "目录书", "A+", "主题:自动"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
}

func TestReaderBookmarks(t *testing.T) {
	session := &render.Session{Book: core.Book{Title: "书签书", Format: "pdf"}, Count: 5}
	a := &App{reader: session, panel: "marks", marks: []core.Bookmark{
		{ID: "m1", BookID: "b", Label: "第 2 页", Locator: core.Locator{Kind: "pdf", Page: 1}},
	}}
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	for _, want := range []string{"书签", "第 2 页", "删除 第 2 页"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	a.marks = nil
	tt = ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	if !tt.HasText("还没有书签") {
		t.Fatalf("unexpected view: %v", tt.Texts())
	}
}

func TestReaderNoTOCButton(t *testing.T) {
	session := &render.Session{Book: core.Book{Title: "Plain PDF", Format: "pdf"}, Count: 3}
	a := &App{reader: session, settingsOpen: true}
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	if tt.HasText("目录") || tt.HasText("主题:") || !tt.HasText("A+") || !tt.HasText("1 / 3 页") {
		t.Fatalf("unexpected view: %v", tt.Texts())
	}
}
