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
	if _, err := s.AddBook(ctx, book); err != nil {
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
	}); err != nil {
		t.Fatal(err)
	}
	md, err := Notes(ctx, s, book)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# 书", "作者：作者", "## 书签", "第二章", "## 笔记", "这个想法不错"} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q:\n%s", want, md)
		}
	}
}
