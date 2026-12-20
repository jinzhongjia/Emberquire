package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"emberquire/internal/store"
)

func TestImportAndDeduplicate(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)
	path := filepath.Join(t.TempDir(), "测试.PDF")
	content := []byte("%PDF-1.7\nimport fixture")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		added, err := lib.Import(ctx, path)
		if err != nil || added != (i == 0) {
			t.Fatalf("import %d: %v, %v", i, added, err)
		}
	}
	books, err := s.Books(ctx)
	if err != nil || len(books) != 1 {
		t.Fatalf("books: %v, %v", books, err)
	}
	book := books[0]
	if book.Title != "测试" || book.Format != "pdf" || len(book.Hash) != 64 {
		t.Fatalf("metadata: %+v", book)
	}
	copied, err := os.ReadFile(filepath.Join(root, book.Path))
	if err != nil || string(copied) != string(content) {
		t.Fatalf("copy: %q, %v", copied, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("source changed: %v", err)
	}
}

func TestImportRejectsUnsupportedAndEmpty(t *testing.T) {
	root := t.TempDir()
	lib := New(root, nil)
	for _, name := range []string{"empty.pdf", "book.exe"} {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := lib.Import(context.Background(), path); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
