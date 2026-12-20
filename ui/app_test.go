package ui

import (
	"testing"

	"emberquire/internal/core"
	"github.com/egoist/mygo/ui"
)

func TestEmptyShelf(t *testing.T) {
	a := &App{}
	tt := ui.NewTester(a.view, 1080, 720)
	if !tt.HasText("Emberquire") || !tt.HasText("书架还是空的，导入第一本书开始。 ") {
		t.Fatalf("unexpected view: %v", tt.Texts())
	}
}

func TestShelfSearch(t *testing.T) {
	a := &App{books: []core.Book{{Title: "Go Programming", Format: "epub"}, {Title: "其他书籍", Format: "pdf"}}, query: "go"}
	tt := ui.NewTester(a.view, 1080, 720)
	if !tt.HasText("Go Programming") || tt.HasText("其他书籍") {
		t.Fatalf("unexpected filtered view: %v", tt.Texts())
	}
}
