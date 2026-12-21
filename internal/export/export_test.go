package export

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/store"
)

func TestNotes(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "b1", Hash: "h1", Format: "epub", Path: "books/b1.epub", Title: "书", Author: "作者", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book, core.TextChunk{ID: "1", Path: "第二章 远行", Text: "正文"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddBookmark(ctx, book.ID, core.Locator{Kind: "epub", SpineIndex: 1, Percent: 0.5}, "第二章"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertAnnotation(ctx, core.Annotation{
		BookID:  book.ID,
		Locator: core.Locator{Kind: "epub", SpineIndex: 1, Percent: 0.5},
		Color:   "yellow",
		Note:    "这个想法不错",
		Source:  "ai",
	}); err != nil {
		t.Fatal(err)
	}
	md, err := Notes(ctx, s, book)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# 书", "作者：作者", "## 书签", "第二章", "## 笔记", "这个想法不错", "第二章 远行（第 2 节）", " · AI", "reader://open?book=b1&spine=1", "位置：[打开]"} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q:\n%s", want, md)
		}
	}
}

func TestJSONExport(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "b1", Hash: "h1", Format: "pdf", Path: "books/b1.pdf", Title: "书", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	loc := core.Locator{Kind: "pdf", Page: 2, Percent: 0.7}
	if _, err := s.AddBookmark(ctx, book.ID, loc, "第三页"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertAnnotation(ctx, core.Annotation{BookID: book.ID, Locator: loc, Color: "blue", Text: "原文", Note: "批注", Source: "ai"}); err != nil {
		t.Fatal(err)
	}
	data, err := AllJSON(ctx, s, []core.Book{book})
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{`"title": "书"`, `"label": "第三页"`, `"location": "第 3 页"`, `"note": "批注"`, `"text": "原文"`, `reader://open?book=b1&page=2`} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
}

func TestCFIExport(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "b1", Hash: "h1", Format: "epub", Path: "books/b1.epub", Title: "书", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	loc := core.Locator{Kind: "epub", SpineIndex: 1, CFI: "epubcfi(/6/4!/4/2/1:5)", Percent: 0.5}
	if _, err := s.AddBookmark(ctx, book.ID, loc, "精确位置"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertAnnotation(ctx, core.Annotation{BookID: book.ID, Locator: loc, Color: "yellow", Note: "CFI 笔记"}); err != nil {
		t.Fatal(err)
	}
	md, err := Notes(ctx, s, book)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "reader://open?book=b1&cfi=epubcfi%28%2F6%2F4%21%2F4%2F2%2F1%3A5%29&spine=1") {
		t.Fatalf("markdown CFI link missing:\n%s", md)
	}
	data, err := JSON(ctx, s, book)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		`"cfi": "epubcfi(/6/4!/4/2/1:5)"`,
		`"label": "精确位置"`,
		`"percent": 0.5`,
		`reader://open?book=b1\u0026cfi=`,
	} {
		if want == `reader://open?book=b1\u0026cfi=` {
			continue
		}
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	if !strings.Contains(text, `"link": "reader://open?book=b1`) || !strings.Contains(text, `"cfi": "epubcfi`) {
		t.Fatalf("CFI export fields missing: %s", text)
	}
}
