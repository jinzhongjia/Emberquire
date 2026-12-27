package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
	"github.com/egoist/mygo/ui"
)

func TestEmptyShelf(t *testing.T) {
	a := &App{}
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	if !tt.HasText("Emberquire") || !tt.HasText("书架还是空的，导入第一本书开始。 ") {
		t.Fatalf("unexpected view: %v", tt.Texts())
	}
}

func TestShelfCover(t *testing.T) {
	bitmap, err := ui.DecodeBitmap(testutil.CoverPNG)
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "b1", Title: "有封面", Format: "epub", Cover: "covers/x.png"}
	a := &App{books: []core.Book{book}, covers: map[string]ui.ImageSource{book.ID: bitmap}}
	if a.coverFor(book) == nil {
		t.Fatal("cached cover not used")
	}
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	if !tt.HasText("有封面") {
		t.Fatalf("unexpected shelf: %v", tt.Texts())
	}
	if tt.Image() == nil {
		t.Fatal("shelf did not render")
	}
	if a.coverFor(core.Book{ID: "b2"}) != nil {
		t.Fatal("book without a cover got an image")
	}
}

func TestShelfSearch(t *testing.T) {
	a := &App{books: []core.Book{{Title: "Go Programming", Format: "epub"}, {Title: "其他书籍", Format: "pdf"}}, query: "go"}
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	if !tt.HasText("Go Programming") || tt.HasText("其他书籍") {
		t.Fatalf("unexpected filtered view: %v", tt.Texts())
	}
}

func TestFormatFilter(t *testing.T) {
	a := &App{books: []core.Book{
		{Title: "EPUB 书", Format: "epub"},
		{Title: "PDF 书", Format: "pdf"},
	}}
	a.cycleFormat()
	if a.formatFilter != "epub" {
		t.Fatalf("format: %q", a.formatFilter)
	}
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	if !tt.HasText("EPUB 书") || tt.HasText("PDF 书") {
		t.Fatalf("filtered view: %v", tt.Texts())
	}
	a.cycleFormat()
	if a.formatFilter != "pdf" {
		t.Fatalf("format: %q", a.formatFilter)
	}
	a.cycleFormat()
	if a.formatFilter != "" {
		t.Fatalf("format: %q", a.formatFilter)
	}
}

func TestShelfSortModes(t *testing.T) {
	books := []core.Book{
		{ID: "a", Title: "Zeta", Author: "Bob", Format: "epub"},
		{ID: "b", Title: "Alpha", Author: "Amy", Format: "epub"},
		{ID: "c", Title: "NoAuthor", Author: "", Format: "epub"},
	}
	a := &App{books: books, progressBy: map[string]float64{"a": 0.2, "b": 0.9, "c": 0.5}}
	a.sortBy = "author"
	text := strings.Join(ui.NewTester(func() { reactive(a.view) }, 1080, 720).Texts(), "|")
	if !(strings.Index(text, "Alpha") < strings.Index(text, "Zeta") && strings.Index(text, "Zeta") < strings.Index(text, "NoAuthor")) {
		t.Fatalf("author order: %s", text)
	}
	a.sortBy = "progress"
	text = strings.Join(ui.NewTester(func() { reactive(a.view) }, 1080, 720).Texts(), "|")
	if !(strings.Index(text, "Alpha") < strings.Index(text, "NoAuthor") && strings.Index(text, "NoAuthor") < strings.Index(text, "Zeta")) {
		t.Fatalf("progress order: %s", text)
	}
	a.storage = nil
	a.sortBy = ""
	a.cycleSort()
	if a.sortBy != "recent" || a.sortLabel() != "最近阅读" {
		t.Fatalf("cycle 1: %q", a.sortBy)
	}
	a.cycleSort()
	a.cycleSort()
	if a.sortBy != "author" {
		t.Fatalf("cycle author: %q", a.sortBy)
	}
	a.cycleSort()
	if a.sortBy != "progress" || a.sortLabel() != "进度" {
		t.Fatalf("cycle progress: %q", a.sortBy)
	}
	a.cycleSort()
	if a.sortBy != "" || a.sortLabel() != "导入时间" {
		t.Fatalf("cycle reset: %q", a.sortBy)
	}
}

func TestE2EELockedAccountDoesNotStartPlaintextSync(t *testing.T) {
	a := &App{e2eeEnabled: true}
	a.startSync()
	if a.engine.Load() != nil || a.syncCancel != nil {
		t.Fatal("sync engine started without unlocking E2EE")
	}
	if !strings.Contains(a.status, "解锁") {
		t.Fatalf("status: %q", a.status)
	}
}

func TestE2EEPinningScopedByAccount(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &App{storage: st, ctx: context.Background(), syncServer: "https://sync.example.com/v1", account: "a@example.com"}
	if a.e2eePinned() {
		t.Fatal("fresh account unexpectedly pinned")
	}
	a.setE2EEPinned()
	if !a.e2eePinned() {
		t.Fatal("pin not persisted")
	}
	b := &App{storage: st, ctx: context.Background(), syncServer: "https://sync.example.com/v1", account: "b@example.com"}
	if b.e2eePinned() {
		t.Fatal("E2EE pin leaked across accounts")
	}
}

func TestCustomConfirmDialog(t *testing.T) {
	a := &App{}
	book := core.Book{ID: "b1", Title: "Maple Tree Algorithm Notes", Format: "md"}
	a.deleteBook(book)
	if !a.confirm.open {
		t.Fatal("confirm dialog did not open")
	}
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
	for _, want := range []string{"删除《Maple Tree Algorithm Notes》？", "书籍会从书架移除，导入的本机文件保留。", "取消", "删除"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click cancel: %v", err)
	}
	if a.confirm.open {
		t.Fatal("confirm dialog still open after cancel")
	}

	confirmed := false
	a.askConfirm("删除分组「测试」？", "分组内的书籍不会被删除，将回到未归档。", "删除", "取消", true, func() {
		confirmed = true
	})
	tt.Frame()
	if err := tt.Click("删除"); err != nil {
		t.Fatalf("click confirm: %v", err)
	}
	if !confirmed || a.confirm.open {
		t.Fatalf("expected confirm callback and closed dialog, got confirmed=%v open=%v", confirmed, a.confirm.open)
	}
}
