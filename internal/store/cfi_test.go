package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"emberquire/internal/core"
)

func TestLocatorCFIBackwardCompatible(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	book := core.Book{ID: "book-cfi", Hash: "hash-cfi", Format: "epub", Path: "books/a.epub", Title: "CFI 书", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	// Simulate an old client's reading_state JSON without any CFI field.
	legacy := `{"kind":"epub","href":"OPS/ch2.xhtml","spineIndex":1,"percent":0.25}`
	if _, err := s.db.ExecContext(ctx, "INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?, ?, ?, ?, ?)", book.ID, legacy, 0.25, "0000000000000001-00000000@DEVICE", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	got, err := s.Progress(ctx, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CFI != "" || got.SpineIndex != 1 || got.Href != "OPS/ch2.xhtml" || got.Percent != 0.25 {
		t.Fatalf("legacy progress = %+v", got)
	}
	// New writes carry the CFI inside the existing JSON locator column.
	loc := core.Locator{Kind: "epub", CFI: "epubcfi(/6/4!/4/2/1:5)", Href: "OPS/ch2.xhtml", SpineIndex: 1, Percent: 0.3}
	if err := s.SaveProgress(ctx, book.ID, loc); err != nil {
		t.Fatal(err)
	}
	got, err = s.Progress(ctx, book.ID)
	if err != nil || got.CFI != loc.CFI || got.SpineIndex != 1 || got.Percent != 0.3 {
		t.Fatalf("progress with CFI = %+v %v", got, err)
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT locator FROM reading_state WHERE book_id = ?", book.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"cfi":"epubcfi(/6/4!/4/2/1:5)"`) || !strings.Contains(raw, `"spineIndex":1`) {
		t.Fatalf("stored locator JSON = %s", raw)
	}
	// Old remote progress payloads without cfi still apply cleanly.
	dst, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	payload, _ := json.Marshal(struct {
		BookID  string       `json:"bookId"`
		Locator core.Locator `json:"locator"`
	}{book.ID, core.Locator{Kind: "epub", Href: "OPS/ch2.xhtml", SpineIndex: 1, Percent: 0.25}})
	if err := dst.ApplyRemote(ctx, []RemoteOp{{
		Seq: 1, OpID: "legacy-op", DeviceID: "dev", Entity: "progress", EntityID: book.ID,
		HLC: "0000000000000002-00000000@DEVICE", Kind: "upsert", Payload: payload,
	}}, 1); err != nil {
		t.Fatal(err)
	}
	remote, err := dst.Progress(ctx, book.ID)
	if err != nil || remote.CFI != "" || remote.SpineIndex != 1 {
		t.Fatalf("applied legacy remote progress = %+v %v", remote, err)
	}
	// New payloads push CFI as plain JSON under regular sync and keep
	// existing fields untouched.
	payload, _ = json.Marshal(struct {
		BookID  string       `json:"bookId"`
		Locator core.Locator `json:"locator"`
	}{book.ID, loc})
	if err := dst.ApplyRemote(ctx, []RemoteOp{{
		Seq: 2, OpID: "cfi-op", DeviceID: "dev", Entity: "progress", EntityID: book.ID,
		HLC: "0000000000000003-00000000@DEVICE", Kind: "upsert", Payload: payload,
	}}, 2); err != nil {
		t.Fatal(err)
	}
	remote, err = dst.Progress(ctx, book.ID)
	if err != nil || remote.CFI != loc.CFI || remote.SpineIndex != 1 || remote.Href != loc.Href {
		t.Fatalf("applied new remote progress = %+v %v", remote, err)
	}
}
