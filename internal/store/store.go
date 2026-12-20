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
	"path/filepath"
	"time"

	"emberquire/internal/core"
	"github.com/oklog/ulid/v2"
	_ "modernc.org/sqlite"
)

//go:embed migrations/0001_init.sql
var migration0001 string

//go:embed migrations/0002_bookmarks.sql
var migration0002 string

var migrations = []string{migration0001, migration0002}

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

func enqueue(ctx context.Context, tx *sql.Tx, entity, id, hlc, kind string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO outbox (op_id, entity, entity_id, hlc, kind, payload, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)", ulid.Make().String(), entity, id, hlc, kind, string(data), time.Now().UnixMilli())
	return err
}

func (s *Store) AddBook(ctx context.Context, book core.Book) (bool, error) {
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
	if err := enqueue(ctx, tx, "progress", bookID, hlc, "upsert", struct {
		BookID  string       `json:"bookId"`
		Locator core.Locator `json:"locator"`
	}{bookID, loc}); err != nil {
		return err
	}
	return tx.Commit()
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
