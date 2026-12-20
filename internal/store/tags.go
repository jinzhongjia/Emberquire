package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

func tagID(bookID, name string) string { return bookID + ":" + name }

// TagBook attaches a tag to a book (idempotent).
func (s *Store) TagBook(ctx context.Context, bookID, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, ":") {
		return errInvalidTag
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
	id := tagID(bookID, name)
	_, err = tx.ExecContext(ctx,
		`INSERT INTO tags (id, book_id, name, hlc, created_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET deleted = 0, hlc = excluded.hlc`,
		id, bookID, name, hlc, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	if err := markEntity(ctx, tx, "tag", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "tag", id, hlc, "upsert", struct {
		BookID string `json:"bookId"`
		Name   string `json:"name"`
	}{bookID, name}); err != nil {
		return err
	}
	return tx.Commit()
}

var errInvalidTag = errInvalidTagT{}

type errInvalidTagT struct{}

func (errInvalidTagT) Error() string { return "invalid tag name" }

func (s *Store) UntagBook(ctx context.Context, bookID, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	id := tagID(bookID, name)
	if _, err := tx.ExecContext(ctx, "UPDATE tags SET deleted = 1, hlc = ? WHERE id = ?", hlc, id); err != nil {
		return err
	}
	if err := markEntity(ctx, tx, "tag", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "tag", id, hlc, "delete", struct {
		BookID string `json:"bookId"`
		Name   string `json:"name"`
	}{bookID, name}); err != nil {
		return err
	}
	return tx.Commit()
}

// TagsFor returns tag names per book for shelf display.
func (s *Store) TagsFor(ctx context.Context, bookIDs ...string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(bookIDs) == 0 {
		return out, nil
	}
	marks := strings.Repeat("?,", len(bookIDs))
	marks = marks[:len(marks)-1]
	args := make([]any, len(bookIDs))
	for i, id := range bookIDs {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, "SELECT book_id, name FROM tags WHERE deleted = 0 AND book_id IN ("+marks+") ORDER BY name", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var bookID, name string
		if err := rows.Scan(&bookID, &name); err != nil {
			return nil, err
		}
		out[bookID] = append(out[bookID], name)
	}
	return out, rows.Err()
}

// TagNames lists every live tag for filter suggestions.
func (s *Store) TagNames(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT name FROM tags WHERE deleted = 0 ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func applyTag(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	var tag struct {
		BookID string `json:"bookId"`
		Name   string `json:"name"`
	}
	bookID, name, _ := strings.Cut(op.EntityID, ":")
	if op.Kind != "delete" {
		if err := json.Unmarshal(op.Payload, &tag); err != nil {
			return err
		}
		if tag.BookID != "" {
			bookID = tag.BookID
		}
		if tag.Name != "" {
			name = tag.Name
		}
	}
	if bookID == "" || name == "" {
		return nil
	}
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "UPDATE tags SET deleted = 1, hlc = ? WHERE id = ?", op.HLC, op.EntityID)
		return err
	}
	if err := stubBook(ctx, tx, bookID, op.HLC); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO tags (id, book_id, name, hlc, created_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET deleted = 0, hlc = excluded.hlc`,
		op.EntityID, bookID, name, op.HLC, time.Now().UnixMilli())
	return err
}
