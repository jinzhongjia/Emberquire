package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

	"emberquire/internal/core"
)

func TestPersistenceAndOutbox(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "book-1", Hash: "hash-1", Format: "epub", Path: "books/test.epub", Title: "测试书籍", AddedAt: time.Now()}
	if added, err := s.AddBook(ctx, book); err != nil || !added {
		t.Fatalf("add: %v, %v", added, err)
	}
	if added, err := s.AddBook(ctx, book); err != nil || added {
		t.Fatalf("dedup: %v, %v", added, err)
	}
	loc := core.Locator{Kind: "epub", CFI: "epubcfi(/6/2)", Percent: 0.42}
	if err := s.SaveProgress(ctx, book.ID, loc); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM outbox").Scan(&count); err != nil || count != 2 {
		t.Fatalf("outbox: %d, %v", count, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	books, err := s.Books(ctx)
	if err != nil || len(books) != 1 || books[0].Title != book.Title {
		t.Fatalf("books: %v, %v", books, err)
	}
	got, err := s.Progress(ctx, book.ID)
	if err != nil || got != loc {
		t.Fatalf("progress: %+v, %v", got, err)
	}
}

func TestBusinessWriteRollsBackWithOutbox(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec("CREATE TRIGGER fail_outbox BEFORE INSERT ON outbox BEGIN SELECT RAISE(ABORT, 'forced failure'); END"); err != nil {
		t.Fatal(err)
	}
	_, err = s.AddBook(ctx, core.Book{ID: "book-1", Hash: "hash-1", AddedAt: time.Now()})
	if err == nil {
		t.Fatal("expected outbox failure")
	}
	books, err := s.Books(ctx)
	if err != nil || len(books) != 0 {
		t.Fatalf("business write was not rolled back: %v, %v", books, err)
	}
}

func TestDeleteBook(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	book := core.Book{ID: "book-1", Hash: "hash-1", Format: "epub", Path: "books/a.epub", Title: "删除我", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBook(ctx, book.ID); err != nil {
		t.Fatal(err)
	}
	if books, err := s.Books(ctx); err != nil || len(books) != 0 {
		t.Fatalf("deleted book still listed: %v, %v", books, err)
	}
	if _, err := s.Book(ctx, book.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted book still readable: %v", err)
	}
	var kind string
	if err := s.db.QueryRow("SELECT kind FROM outbox WHERE entity_id = ? ORDER BY seq DESC", book.ID).Scan(&kind); err != nil || kind != "delete" {
		t.Fatalf("outbox: %q, %v", kind, err)
	}
	if err := s.DeleteBook(ctx, book.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("double delete: %v", err)
	}
}

func TestInvalidProgressDoesNotEnqueue(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, percent := range []float64{-1, 1.1, math.NaN(), math.Inf(1)} {
		if err := s.SaveProgress(ctx, "missing", core.Locator{Percent: percent}); err == nil {
			t.Errorf("accepted percent %v", percent)
		}
	}
	if err := s.SaveProgress(ctx, "missing", core.Locator{Percent: 0.5}); err == nil {
		t.Fatal("foreign key was not enforced")
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM outbox").Scan(&count); err != nil || count != 0 {
		t.Fatalf("outbox: %d, %v", count, err)
	}
}
