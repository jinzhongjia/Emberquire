package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"emberquire/internal/core"
	"github.com/oklog/ulid/v2"
	_ "modernc.org/sqlite"
)

//go:embed migrations/0001_init.sql
var migration0001 string

//go:embed migrations/0002_bookmarks.sql
var migration0002 string

//go:embed migrations/0003_sync.sql
var migration0003 string

//go:embed migrations/0004_annotations.sql
var migration0004 string

//go:embed migrations/0005_shelves.sql
var migration0005 string

//go:embed migrations/0006_conversations.sql
var migration0006 string

//go:embed migrations/0007_tags.sql
var migration0007 string

//go:embed migrations/0008_embeddings.sql
var migration0008 string

//go:embed migrations/0009_reading_time.sql
var migration0009 string

//go:embed migrations/0010_message_citations.sql
var migration0010 string

//go:embed migrations/0011_annotation_source.sql
var migration0011 string

//go:embed migrations/0012_sync_skips.sql
var migration0012 string

var migrations = []string{migration0001, migration0002, migration0003, migration0004, migration0005, migration0006, migration0007, migration0008, migration0009, migration0010, migration0011, migration0012}

type Store struct{ db *sql.DB }

func Open(ctx context.Context, path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}
	db, err := sql.Open("sqlite", u.String()+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_ = os.Chmod(absolute, 0o600)
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("unsupported database version: %d", version)
	}
	for i := version; i < len(migrations); i++ {
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	if version != len(migrations) {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func revision(ctx context.Context, tx *sql.Tx) (string, error) {
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO sync_state VALUES ('device_id', ?)", ulid.Make().String()); err != nil {
		return "", err
	}
	var device string
	if err := tx.QueryRowContext(ctx, "SELECT v FROM sync_state WHERE k = 'device_id'").Scan(&device); err != nil {
		return "", err
	}
	var physical int64
	var logical uint32
	var previous string
	err := tx.QueryRowContext(ctx, "SELECT v FROM sync_state WHERE k = 'hlc'").Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if err == nil {
		if _, err := fmt.Sscanf(previous, "%016x-%08x", &physical, &logical); err != nil {
			return "", err
		}
	}
	if now := time.Now().UnixMilli(); now > physical {
		physical, logical = now, 0
	} else if logical == math.MaxUint32 {
		physical++
		logical = 0
	} else {
		logical++
	}
	hlc := fmt.Sprintf("%016x-%08x", physical, logical)
	if _, err := tx.ExecContext(ctx, "INSERT INTO sync_state VALUES ('hlc', ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v", hlc); err != nil {
		return "", err
	}
	return hlc + "@" + device, nil
}

func markEntity(ctx context.Context, tx *sql.Tx, entity, id, hlc string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO entities VALUES (?, ?, ?) ON CONFLICT(entity, entity_id) DO UPDATE SET hlc = excluded.hlc", entity, id, hlc)
	return err
}

func enqueue(ctx context.Context, tx *sql.Tx, entity, id, hlc, kind string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO outbox (op_id, entity, entity_id, hlc, kind, payload, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)", ulid.Make().String(), entity, id, hlc, kind, string(data), time.Now().UnixMilli())
	return err
}

func (s *Store) AddBook(ctx context.Context, book core.Book, chunks ...core.TextChunk) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return false, err
	}
	var cover any
	if book.Cover != "" {
		cover = book.Cover
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO books (id, hash, format, path, size, title, author, cover_path, added_at, hlc) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(hash) DO NOTHING", book.ID, book.Hash, book.Format, book.Path, book.Size, book.Title, book.Author, cover, book.AddedAt.UnixMilli(), hlc)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if count == 0 {
		return false, nil
	}
	for _, chunk := range chunks {
		if _, err := tx.ExecContext(ctx, "INSERT INTO book_fts (book_id, chunk_id, title_path, text) VALUES (?, ?, ?, ?)", book.ID, chunk.ID, chunk.Path, ftsText(chunk.Text)); err != nil {
			return false, err
		}
	}
	if err := enqueue(ctx, tx, "book", book.ID, hlc, "upsert", book); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) Books(ctx context.Context) ([]core.Book, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, hash, format, path, size, title, author, COALESCE(cover_path, ''), added_at FROM books WHERE deleted = 0 ORDER BY added_at DESC, id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	books := []core.Book{}
	for rows.Next() {
		var b core.Book
		var added int64
		if err := rows.Scan(&b.ID, &b.Hash, &b.Format, &b.Path, &b.Size, &b.Title, &b.Author, &b.Cover, &added); err != nil {
			return nil, err
		}
		b.AddedAt = time.UnixMilli(added).UTC()
		books = append(books, b)
	}
	return books, rows.Err()
}

// SectionText returns the indexed text of one chunk (chapter/page) with
// the inserted CJK separators removed.
func (s *Store) SectionText(ctx context.Context, bookID, chunkID string) (string, error) {
	var text string
	err := s.db.QueryRowContext(ctx, "SELECT text FROM book_fts WHERE book_id = ? AND chunk_id = ?", bookID, chunkID).Scan(&text)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(text, "\u200b", ""), nil
}

// UpdateBookMeta renames a book and enqueues a book upsert in the same
// transaction so the new title/author replicates to other devices.
func (s *Store) UpdateBookMeta(ctx context.Context, id, title, author string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("书名不能为空")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE books SET title = ?, author = ?, hlc = ? WHERE id = ? AND deleted = 0", title, author, hlc, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	var book core.Book
	var added int64
	var cover string
	if err := tx.QueryRowContext(ctx, "SELECT id, hash, format, path, size, title, author, COALESCE(cover_path, ''), added_at FROM books WHERE id = ?", id).Scan(&book.ID, &book.Hash, &book.Format, &book.Path, &book.Size, &book.Title, &book.Author, &cover, &added); err != nil {
		return err
	}
	book.Cover = cover
	book.AddedAt = time.UnixMilli(added).UTC()
	if err := markEntity(ctx, tx, "book", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "book", id, hlc, "upsert", book); err != nil {
		return err
	}
	return tx.Commit()
}

// ProgressByBook returns percent read (0–1) per book that has state.
func (s *Store) ProgressByBook(ctx context.Context) (map[string]float64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT book_id, percent FROM reading_state")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	progress := map[string]float64{}
	for rows.Next() {
		var id string
		var percent float64
		if err := rows.Scan(&id, &percent); err != nil {
			return nil, err
		}
		progress[id] = percent
	}
	return progress, rows.Err()
}

// ProgressTimes returns last-read timestamp (unix ms) per book.
func (s *Store) ProgressTimes(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT book_id, updated_at FROM reading_state")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	times := map[string]int64{}
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		times[id] = at
	}
	return times, rows.Err()
}

func (s *Store) SaveProgress(ctx context.Context, bookID string, loc core.Locator) error {
	if math.IsNaN(loc.Percent) || math.IsInf(loc.Percent, 0) || loc.Percent < 0 || loc.Percent > 1 || loc.Page < 0 {
		return errors.New("invalid reading progress")
	}
	data, err := json.Marshal(loc)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent, hlc = excluded.hlc, updated_at = excluded.updated_at", bookID, string(data), loc.Percent, hlc, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	if err := markEntity(ctx, tx, "progress", bookID, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "progress", bookID, hlc, "upsert", struct {
		BookID  string       `json:"bookId"`
		Locator core.Locator `json:"locator"`
	}{bookID, loc}); err != nil {
		return err
	}
	return tx.Commit()
}

// ftsText separates consecutive CJK ideographs with zero-width spaces so
// the unicode61 tokenizer indexes them as single characters, which makes
// Chinese queries match substrings anywhere in a word.
func ftsText(s string) string {
	var out strings.Builder
	var prev bool
	for _, r := range s {
		if ideograph(r) && prev {
			out.WriteRune('\u200b')
		}
		out.WriteRune(r)
		prev = ideograph(r)
	}
	return out.String()
}

func ideograph(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT v FROM sync_state WHERE k = ?", key).Scan(&value)
	return value, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO sync_state VALUES (?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v", key, value)
	return err
}

// SetSyncedSetting stores a user-facing preference and records it for sync.
func (s *Store) SetSyncedSetting(ctx context.Context, key, value string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO sync_state VALUES (?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v", key, value); err != nil {
		return err
	}
	if err := markEntity(ctx, tx, "setting", key, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "setting", key, hlc, "upsert", struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}{key, value}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Search(ctx context.Context, query string) ([]core.SearchHit, error) {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return nil, nil
	}
	parts := make([]string, len(terms))
	for i, term := range terms {
		parts[i] = `"` + strings.ReplaceAll(ftsText(term), `"`, `""`) + `"`
	}
	rows, err := s.db.QueryContext(ctx, `SELECT b.id, b.hash, b.format, b.path, b.size, b.title, b.author, COALESCE(b.cover_path, ''), b.added_at, book_fts.chunk_id, snippet(book_fts, 2, '', '', '…', 24)
FROM book_fts JOIN books b ON b.id = book_fts.book_id
WHERE book_fts MATCH ? AND b.deleted = 0
ORDER BY rank LIMIT 50`, strings.Join(parts, " "))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := []core.SearchHit{}
	for rows.Next() {
		var hit core.SearchHit
		var added int64
		if err := rows.Scan(&hit.Book.ID, &hit.Book.Hash, &hit.Book.Format, &hit.Book.Path, &hit.Book.Size, &hit.Book.Title, &hit.Book.Author, &hit.Book.Cover, &added, &hit.ChunkID, &hit.Snippet); err != nil {
			return nil, err
		}
		hit.Book.AddedAt = time.UnixMilli(added).UTC()
		hit.Snippet = strings.ReplaceAll(hit.Snippet, "\u200b", "")
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

func (s *Store) DeleteBook(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE books SET deleted = 1, hlc = ? WHERE id = ? AND deleted = 0", hlc, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM book_fts WHERE book_id = ?", id); err != nil {
		return err
	}
	if err := markEntity(ctx, tx, "book", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "book", id, hlc, "delete", struct {
		ID string `json:"id"`
	}{id}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Progress(ctx context.Context, bookID string) (core.Locator, error) {
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT locator FROM reading_state WHERE book_id = ?", bookID).Scan(&data)
	var loc core.Locator
	if err != nil {
		return loc, err
	}
	err = json.Unmarshal([]byte(data), &loc)
	return loc, err
}

// SectionPaths returns chunk_id → title_path for a book's FTS chunks.
func (s *Store) SectionPaths(ctx context.Context, bookID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT chunk_id, title_path FROM book_fts WHERE book_id = ?", bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	paths := map[string]string{}
	for rows.Next() {
		var id, path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, err
		}
		paths[id] = path
	}
	return paths, rows.Err()
}
