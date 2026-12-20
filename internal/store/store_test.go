package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
	if _, err := s.AddBook(ctx, book, core.TextChunk{ID: "0", Path: "a.xhtml", Text: "将被删除的正文"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBook(ctx, book.ID); err != nil {
		t.Fatal(err)
	}
	if hits, err := s.Search(ctx, "将被删除"); err != nil || len(hits) != 0 {
		t.Fatalf("deleted book still searchable: %v, %v", hits, err)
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

func TestBookmarks(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	book := core.Book{ID: "book-1", Hash: "hash-1", Format: "epub", Path: "books/a.epub", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	mark, err := s.AddBookmark(ctx, book.ID, core.Locator{Kind: "epub", SpineIndex: 1, Href: "OPS/b.xhtml", Percent: 0.5}, "第 2 章")
	if err != nil {
		t.Fatal(err)
	}
	marks, err := s.Bookmarks(ctx, book.ID)
	if err != nil || len(marks) != 1 || marks[0].Label != "第 2 章" || marks[0].Locator.SpineIndex != 1 {
		t.Fatalf("bookmarks: %+v, %v", marks, err)
	}
	if err := s.DeleteBookmark(ctx, mark.ID); err != nil {
		t.Fatal(err)
	}
	if marks, err := s.Bookmarks(ctx, book.ID); err != nil || len(marks) != 0 {
		t.Fatalf("deleted bookmark still listed: %v, %v", marks, err)
	}
	if err := s.DeleteBookmark(ctx, mark.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("double delete: %v", err)
	}
	var upserts, deletes int
	if err := s.db.QueryRow("SELECT count(*) FROM outbox WHERE entity = 'bookmark' AND kind = 'upsert'").Scan(&upserts); err != nil || upserts != 1 {
		t.Fatalf("upserts: %d, %v", upserts, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM outbox WHERE entity = 'bookmark' AND kind = 'delete'").Scan(&deletes); err != nil || deletes != 1 {
		t.Fatalf("deletes: %d, %v", deletes, err)
	}
}

func TestSettings(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if value, err := s.Setting(ctx, "reader.theme"); !errors.Is(err, sql.ErrNoRows) || value != "" {
		t.Fatalf("unset setting: %q, %v", value, err)
	}
	if err := s.SetSetting(ctx, "reader.theme", "dark"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, "reader.theme", "sepia"); err != nil {
		t.Fatal(err)
	}
	if value, err := s.Setting(ctx, "reader.theme"); err != nil || value != "sepia" {
		t.Fatalf("setting: %q, %v", value, err)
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

func TestAnnotations(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "book-a", Hash: "hash-a", Format: "epub", Path: "books/a.epub", Title: "A", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	ann, err := s.UpsertAnnotation(ctx, core.Annotation{
		BookID:  book.ID,
		Locator: core.Locator{Kind: "epub", SpineIndex: 2, Percent: 0.2},
		Color:   "yellow",
		Note:    "要点",
		Source:  "ai",
	})
	if err != nil || ann.ID == "" {
		t.Fatalf("upsert: %v %v", ann.ID, err)
	}
	ann.Note = "修订要点"
	if _, err := s.UpsertAnnotation(ctx, ann); err != nil {
		t.Fatal(err)
	}
	list, err := s.Annotations(ctx, book.ID)
	if err != nil || len(list) != 1 || list[0].Note != "修订要点" || list[0].Color != "yellow" || list[0].Source != "ai" {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := s.DeleteAnnotation(ctx, ann.ID); err != nil {
		t.Fatal(err)
	}
	list, _ = s.Annotations(ctx, book.ID)
	if len(list) != 0 {
		t.Fatalf("after delete: %d", len(list))
	}
	ops, err := s.Outbox(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var upserts, deletes int
	for _, op := range ops {
		if op.Entity != "annotation" {
			continue
		}
		if op.Kind == "delete" {
			deletes++
		} else {
			upserts++
		}
	}
	if upserts != 2 || deletes != 1 {
		t.Fatalf("outbox: %d upserts, %d deletes", upserts, deletes)
	}
}

func TestShelves(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "book-s", Hash: "hash-s", Format: "epub", Path: "books/s.epub", Title: "S", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	shelf, err := s.CreateShelf(ctx, "科幻")
	if err != nil || shelf.ID == "" {
		t.Fatal(err)
	}
	if err := s.AddToShelf(ctx, shelf.ID, book.ID); err != nil {
		t.Fatal(err)
	}
	if id, _ := s.ShelfOf(ctx, book.ID); id != shelf.ID {
		t.Fatalf("ShelfOf: %q", id)
	}
	ids, _ := s.BooksInShelf(ctx, shelf.ID)
	if !ids[book.ID] {
		t.Fatal("BooksInShelf missing book")
	}
	if err := s.RemoveFromShelf(ctx, shelf.ID, book.ID); err != nil {
		t.Fatal(err)
	}
	if id, _ := s.ShelfOf(ctx, book.ID); id != "" {
		t.Fatalf("after remove: %q", id)
	}
	if err := s.DeleteShelf(ctx, shelf.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Shelves(ctx)
	if len(list) != 0 {
		t.Fatalf("after delete: %d shelves", len(list))
	}
}

func TestConversations(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "book-c", Hash: "hash-c", Format: "epub", Path: "books/c.epub", Title: "C", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	conv, err := s.EnsureConversation(ctx, book.ID, "问答")
	if err != nil || conv.ID == "" {
		t.Fatal(err)
	}
	again, _ := s.EnsureConversation(ctx, book.ID, "问答")
	if again.ID != conv.ID {
		t.Fatal("EnsureConversation created duplicate")
	}
	if _, err := s.AddMessage(ctx, core.Message{ConversationID: conv.ID, Role: "user", Content: "好"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMessage(ctx, core.Message{ConversationID: conv.ID, Role: "assistant", Content: "答", Citations: []core.Citation{{ChunkID: "2", Title: "第二章"}}}); err != nil {
		t.Fatal(err)
	}
	msgs, _ := s.Messages(ctx, conv.ID)
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Content != "答" {
		t.Fatalf("messages: %+v", msgs)
	}
	if len(msgs[1].Citations) != 1 || msgs[1].Citations[0].ChunkID != "2" || msgs[1].Citations[0].Title != "第二章" {
		t.Fatalf("citations: %+v", msgs[1].Citations)
	}
}

func TestApplyMessageCitations(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	payload, _ := json.Marshal(core.Message{
		ID: "m1", ConversationID: "c1", Role: "assistant", Content: "答",
		Citations: []core.Citation{{ChunkID: "4", Title: "第四节"}},
	})
	if err := s.ApplyRemote(ctx, []RemoteOp{{
		Seq: 1, OpID: "op-1", DeviceID: "dev-1", Entity: "message", EntityID: "m1",
		HLC: "0000000000000001-00000000@0123456789ABCDEFGHJKMNPQRS", Kind: "upsert", Payload: payload,
	}}, 1); err != nil {
		t.Fatal(err)
	}
	msgs, err := s.Messages(ctx, "c1")
	if err != nil || len(msgs) != 1 || len(msgs[0].Citations) != 1 || msgs[0].Citations[0].ChunkID != "4" {
		t.Fatalf("remote citations: %+v, %v", msgs, err)
	}
}

func TestTags(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	book := core.Book{ID: "book-t", Hash: "hash-t", Format: "epub", Path: "books/t.epub", Title: "T", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := s.TagBook(ctx, book.ID, "科幻"); err != nil {
		t.Fatal(err)
	}
	if err := s.TagBook(ctx, book.ID, "科幻"); err != nil {
		t.Fatal(err) // idempotent
	}
	if err := s.TagBook(ctx, book.ID, "bad:tag"); err == nil {
		t.Fatal("colon tag accepted")
	}
	tags, _ := s.TagsFor(ctx, book.ID)
	if len(tags[book.ID]) != 1 || tags[book.ID][0] != "科幻" {
		t.Fatalf("tags: %v", tags)
	}
	if err := s.UntagBook(ctx, book.ID, "科幻"); err != nil {
		t.Fatal(err)
	}
	tags, _ = s.TagsFor(ctx, book.ID)
	if len(tags[book.ID]) != 0 {
		t.Fatal("tag not removed")
	}
}

func TestUpdateBookMetaEnqueuesUpsert(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	book := core.Book{ID: "b1", Hash: "h1", Format: "epub", Path: "x", Size: 3, Title: "Old", Author: "A", AddedAt: time.Now()}
	if _, err := s.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateBookMeta(ctx, "b1", "New", "B"); err != nil {
		t.Fatal(err)
	}
	books, _ := s.Books(ctx)
	if books[0].Title != "New" || books[0].Author != "B" {
		t.Fatalf("book: %+v", books[0])
	}
	ops, _ := s.Outbox(ctx, 50)
	var last *OutboxOp
	for i := range ops {
		if ops[i].Entity == "book" {
			last = &ops[i]
		}
	}
	if last == nil || last.Kind != "upsert" {
		t.Fatalf("ops: %+v", ops)
	}
	if err := s.UpdateBookMeta(ctx, "b1", "  ", "B"); err == nil {
		t.Fatal("accepted empty title")
	}
	if err := s.UpdateBookMeta(ctx, "missing", "T", ""); err == nil {
		t.Fatal("updated missing book")
	}
}

func TestRenameBookmark(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.AddBook(ctx, core.Book{ID: "b1", Hash: "hb1", Format: "epub", Path: "x", Size: 1, Title: "T", AddedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	mark, err := s.AddBookmark(ctx, "b1", core.Locator{Kind: "epub", SpineIndex: 2}, "old")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RenameBookmark(ctx, mark.ID, "new"); err != nil {
		t.Fatal(err)
	}
	marks, _ := s.Bookmarks(ctx, "b1")
	if marks[0].Label != "new" {
		t.Fatalf("mark: %+v", marks[0])
	}
	ops, _ := s.Outbox(ctx, 50)
	found := false
	for _, op := range ops {
		if op.Entity == "bookmark" && op.Kind == "upsert" {
			found = true
		}
	}
	if !found {
		t.Fatal("no bookmark upsert op")
	}
	if err := s.RenameBookmark(ctx, "missing", "x"); err == nil {
		t.Fatal("renamed missing bookmark")
	}
}

func TestRenameShelf(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	shelf, err := s.CreateShelf(ctx, "旧名")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RenameShelf(ctx, shelf.ID, "新名"); err != nil {
		t.Fatal(err)
	}
	shelves, _ := s.Shelves(ctx)
	if shelves[0].Name != "新名" {
		t.Fatalf("shelf: %+v", shelves[0])
	}
	if err := s.RenameShelf(ctx, shelf.ID, "  "); err == nil {
		t.Fatal("accepted empty name")
	}
	if err := s.RenameShelf(ctx, "missing", "x"); err == nil {
		t.Fatal("renamed missing shelf")
	}
}

func TestReorderShelf(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, _ := s.CreateShelf(ctx, "甲")
	b, _ := s.CreateShelf(ctx, "乙")
	if err := s.ReorderShelf(ctx, b.ID, -1); err != nil {
		t.Fatal(err)
	}
	shelves, _ := s.Shelves(ctx)
	if shelves[0].ID != b.ID || shelves[1].ID != a.ID {
		t.Fatalf("order: %+v", shelves)
	}
	if err := s.ReorderShelf(ctx, b.ID, -1); err != nil {
		t.Fatal(err) // already first: no-op, not an error
	}
}

func TestDeleteConversationCascades(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.AddBook(ctx, core.Book{ID: "b1", Hash: "hc1", Format: "txt", Path: "x", Size: 1, Title: "T", AddedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	conv, err := s.CreateConversation(ctx, "b1", "问答")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMessage(ctx, core.Message{ConversationID: conv.ID, Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConversation(ctx, conv.ID); err != nil {
		t.Fatal(err)
	}
	convs, _ := s.Conversations(ctx, "b1")
	if len(convs) != 0 {
		t.Fatalf("convs: %+v", convs)
	}
	msgs, _ := s.Messages(ctx, conv.ID)
	if len(msgs) != 0 {
		t.Fatalf("msgs: %+v", msgs)
	}
	ops, _ := s.Outbox(ctx, 50)
	var convDel, msgDel bool
	for _, op := range ops {
		if op.Entity == "conversation" && op.Kind == "delete" {
			convDel = true
		}
		if op.Entity == "message" && op.Kind == "delete" {
			msgDel = true
		}
	}
	if !convDel || !msgDel {
		t.Fatalf("ops missing deletes")
	}
}

func TestEnqueueSnapshotRoundTrip(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, filepath.Join(t.TempDir(), "src.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	book := core.Book{ID: "b1", Hash: "h1", Format: "epub", Path: "books/b1.epub", Size: 10, Title: "书", Author: "作者", AddedAt: time.Now().UTC()}
	if _, err := src.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := src.SaveProgress(ctx, book.ID, core.Locator{Kind: "epub", SpineIndex: 2, Percent: 0.5}); err != nil {
		t.Fatal(err)
	}
	mark, err := src.AddBookmark(ctx, book.ID, core.Locator{Kind: "epub", SpineIndex: 1, Percent: 0.3}, "书签")
	if err != nil {
		t.Fatal(err)
	}
	ann, err := src.UpsertAnnotation(ctx, core.Annotation{BookID: book.ID, Locator: core.Locator{Kind: "epub", SpineIndex: 1}, Color: "blue", Text: "原文", Note: "笔记", Source: "ai"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := src.CreateConversation(ctx, book.ID, "讨论")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := src.AddMessage(ctx, core.Message{ConversationID: conv.ID, Role: "assistant", Content: "回答", Citations: []core.Citation{{ChunkID: "1", Title: "章"}}})
	if err != nil {
		t.Fatal(err)
	}
	shelf, err := src.CreateShelf(ctx, "分组")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.AddToShelf(ctx, shelf.ID, book.ID); err != nil {
		t.Fatal(err)
	}
	if err := src.TagBook(ctx, book.ID, "标签"); err != nil {
		t.Fatal(err)
	}
	if err := src.SetSyncedSetting(ctx, "reader.theme", "dark"); err != nil {
		t.Fatal(err)
	}
	if err := src.EnqueueSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	ops, err := src.Outbox(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, op := range ops {
		if op.Kind != "upsert" {
			t.Fatalf("non-upsert snapshot op: %+v", op)
		}
		seen[op.Entity] = true
	}
	for _, entity := range []string{"book", "progress", "annotation", "bookmark", "conversation", "message", "shelf", "shelf_item", "tag", "setting"} {
		if !seen[entity] {
			t.Fatalf("snapshot missing %s: %+v", entity, ops)
		}
	}

	dst, err := Open(ctx, filepath.Join(t.TempDir(), "dst.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	remote := make([]RemoteOp, 0, len(ops))
	for i, op := range ops {
		remote = append(remote, RemoteOp{Seq: int64(i + 1), OpID: op.OpID, DeviceID: "dev", Entity: op.Entity, EntityID: op.EntityID, HLC: op.HLC, Kind: op.Kind, Payload: op.Payload})
	}
	if err := dst.ApplyRemote(ctx, remote, int64(len(remote))); err != nil {
		t.Fatal(err)
	}
	gotBook, err := dst.Book(ctx, book.ID)
	if err != nil || gotBook.Title != "书" {
		t.Fatalf("book: %+v %v", gotBook, err)
	}
	loc, err := dst.Progress(ctx, book.ID)
	if err != nil || loc.SpineIndex != 2 {
		t.Fatalf("progress: %+v %v", loc, err)
	}
	marks, _ := dst.Bookmarks(ctx, book.ID)
	if len(marks) != 1 || marks[0].ID != mark.ID || marks[0].Label != "书签" {
		t.Fatalf("marks: %+v", marks)
	}
	anns, _ := dst.Annotations(ctx, book.ID)
	if len(anns) != 1 || anns[0].ID != ann.ID || anns[0].Source != "ai" || anns[0].Text != "原文" {
		t.Fatalf("anns: %+v", anns)
	}
	convs, _ := dst.Conversations(ctx, book.ID)
	if len(convs) != 1 || convs[0].ID != conv.ID {
		t.Fatalf("convs: %+v", convs)
	}
	msgs, _ := dst.Messages(ctx, conv.ID)
	if len(msgs) != 1 || msgs[0].ID != msg.ID || len(msgs[0].Citations) != 1 {
		t.Fatalf("msgs: %+v", msgs)
	}
	shelves, _ := dst.Shelves(ctx)
	if len(shelves) != 1 || shelves[0].ID != shelf.ID {
		t.Fatalf("shelves: %+v", shelves)
	}
	if in, _ := dst.BooksInShelf(ctx, shelf.ID); !in[book.ID] {
		t.Fatal("shelf membership missing")
	}
	tags, _ := dst.TagsFor(ctx, book.ID)
	if len(tags[book.ID]) != 1 || tags[book.ID][0] != "标签" {
		t.Fatalf("tags: %+v", tags)
	}
	if theme, _ := dst.Setting(ctx, "reader.theme"); theme != "dark" {
		t.Fatalf("theme: %q", theme)
	}
}

func TestApplyRemoteSkipsMalformedOp(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	validBook, _ := json.Marshal(core.Book{ID: "b1", Hash: "h1", Format: "epub", Title: "好", AddedAt: time.Now().UTC()})
	validSetting, _ := json.Marshal(map[string]string{"key": "reader.theme", "value": "dark"})
	ops := []RemoteOp{
		{Seq: 1, OpID: "op-1", Entity: "book", EntityID: "b1", HLC: "0000000000000001-00000000@0123456789ABCDEFGHJKMNPQRS", Kind: "upsert", Payload: validBook},
		{Seq: 2, OpID: "op-2", Entity: "annotation", EntityID: "a1", HLC: "0000000000000002-00000000@0123456789ABCDEFGHJKMNPQRS", Kind: "upsert", Payload: json.RawMessage(`{broken`)},
		{Seq: 3, OpID: "op-3", Entity: "setting", EntityID: "reader.theme", HLC: "0000000000000003-00000000@0123456789ABCDEFGHJKMNPQRS", Kind: "upsert", Payload: validSetting},
	}
	if err := s.ApplyRemote(ctx, ops, 3); err != nil {
		t.Fatal(err)
	}
	if cursor, _ := s.Cursor(ctx); cursor != 3 {
		t.Fatalf("cursor: %d", cursor)
	}
	if book, err := s.Book(ctx, "b1"); err != nil || book.Title != "好" {
		t.Fatalf("valid book not applied: %+v %v", book, err)
	}
	if theme, _ := s.Setting(ctx, "reader.theme"); theme != "dark" {
		t.Fatalf("valid setting after bad op not applied: %q", theme)
	}
	var skips int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sync_skips WHERE op_id = 'op-2'").Scan(&skips); err != nil || skips != 1 {
		t.Fatalf("sync skip not recorded: %d %v", skips, err)
	}
}
