package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"emberquire/internal/core"
)

// EnqueueSnapshot replaces the outbox with a fresh upsert op for every
// live synced entity in the local database. It is used when enabling
// end-to-end encryption so the server can drop historical plaintext ops
// and receive an encrypted snapshot instead. Local entities are re-stamped
// with new HLC values in the same transaction.
func (s *Store) EnqueueSnapshot(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Capture synced setting keys before clearing the entity mirror.
	settingKeys, err := queryStrings(ctx, tx, "SELECT entity_id FROM entities WHERE entity = 'setting'")
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM outbox"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM entities"); err != nil {
		return err
	}

	enqueue := func(entity, id string, payload any) error {
		hlc, err := revision(ctx, tx)
		if err != nil {
			return err
		}
		if err := markEntity(ctx, tx, entity, id, hlc); err != nil {
			return err
		}
		return enqueue(ctx, tx, entity, id, hlc, "upsert", payload)
	}

	// Books.
	if err := eachRow(ctx, tx, "SELECT id, hash, format, path, size, title, author, COALESCE(cover_path, ''), added_at FROM books WHERE deleted = 0 AND hash NOT LIKE 'pending:%' ORDER BY added_at, id", func(rows *sql.Rows) error {
		var book core.Book
		var cover string
		var added int64
		if err := rows.Scan(&book.ID, &book.Hash, &book.Format, &book.Path, &book.Size, &book.Title, &book.Author, &cover, &added); err != nil {
			return err
		}
		book.Cover = cover
		book.AddedAt = time.UnixMilli(added).UTC()
		return enqueue("book", book.ID, book)
	}); err != nil {
		return err
	}
	// Reading progress.
	if err := eachRow(ctx, tx, `SELECT rs.book_id, rs.locator FROM reading_state rs JOIN books b ON b.id = rs.book_id AND b.deleted = 0 ORDER BY rs.book_id`, func(rows *sql.Rows) error {
		var bookID, raw string
		if err := rows.Scan(&bookID, &raw); err != nil {
			return err
		}
		var loc core.Locator
		if err := json.Unmarshal([]byte(raw), &loc); err != nil {
			return err
		}
		return enqueue("progress", bookID, struct {
			BookID  string       `json:"bookId"`
			Locator core.Locator `json:"locator"`
		}{bookID, loc})
	}); err != nil {
		return err
	}
	// Annotations.
	if err := eachRow(ctx, tx, `SELECT a.id, a.book_id, a.locator, a.color, a.text, a.note, a.source, a.created_at, a.updated_at FROM annotations a JOIN books b ON b.id = a.book_id AND b.deleted = 0 WHERE a.deleted = 0 ORDER BY a.created_at, a.id`, func(rows *sql.Rows) error {
		var ann core.Annotation
		var raw string
		var created, updated int64
		if err := rows.Scan(&ann.ID, &ann.BookID, &raw, &ann.Color, &ann.Text, &ann.Note, &ann.Source, &created, &updated); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &ann.Locator); err != nil {
			return err
		}
		ann.CreatedAt = time.UnixMilli(created).UTC()
		ann.UpdatedAt = time.UnixMilli(updated).UTC()
		return enqueue("annotation", ann.ID, ann)
	}); err != nil {
		return err
	}
	// Bookmarks.
	if err := eachRow(ctx, tx, `SELECT m.id, m.book_id, m.locator, m.label, m.created_at FROM bookmarks m JOIN books b ON b.id = m.book_id AND b.deleted = 0 WHERE m.deleted = 0 ORDER BY m.created_at, m.id`, func(rows *sql.Rows) error {
		var mark core.Bookmark
		var raw string
		var created int64
		if err := rows.Scan(&mark.ID, &mark.BookID, &raw, &mark.Label, &created); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &mark.Locator); err != nil {
			return err
		}
		mark.CreatedAt = time.UnixMilli(created).UTC()
		return enqueue("bookmark", mark.ID, mark)
	}); err != nil {
		return err
	}
	// Conversations.
	if err := eachRow(ctx, tx, "SELECT id, COALESCE(book_id, ''), title, created_at FROM conversations WHERE deleted = 0 ORDER BY created_at, id", func(rows *sql.Rows) error {
		var conv core.Conversation
		var created int64
		if err := rows.Scan(&conv.ID, &conv.BookID, &conv.Title, &created); err != nil {
			return err
		}
		conv.CreatedAt = time.UnixMilli(created).UTC()
		return enqueue("conversation", conv.ID, conv)
	}); err != nil {
		return err
	}
	// Messages.
	if err := eachRow(ctx, tx, "SELECT id, conversation_id, role, content, citations, created_at FROM messages WHERE deleted = 0 ORDER BY created_at, id", func(rows *sql.Rows) error {
		var msg core.Message
		var raw string
		var created int64
		if err := rows.Scan(&msg.ID, &msg.ConversationID, &msg.Role, &msg.Content, &raw, &created); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &msg.Citations); err != nil {
			msg.Citations = nil
		}
		msg.CreatedAt = time.UnixMilli(created).UTC()
		return enqueue("message", msg.ID, msg)
	}); err != nil {
		return err
	}
	// Shelves and memberships.
	if err := eachRow(ctx, tx, "SELECT id, name, position, created_at FROM shelves WHERE deleted = 0 ORDER BY position, created_at, id", func(rows *sql.Rows) error {
		var shelf core.Shelf
		var created int64
		if err := rows.Scan(&shelf.ID, &shelf.Name, &shelf.Position, &created); err != nil {
			return err
		}
		shelf.CreatedAt = time.UnixMilli(created).UTC()
		return enqueue("shelf", shelf.ID, shelf)
	}); err != nil {
		return err
	}
	if err := eachRow(ctx, tx, `SELECT si.shelf_id, si.book_id FROM shelf_items si
		JOIN shelves s ON s.id = si.shelf_id AND s.deleted = 0
		JOIN books b ON b.id = si.book_id AND b.deleted = 0
		WHERE si.deleted = 0 ORDER BY si.added_at, si.shelf_id, si.book_id`, func(rows *sql.Rows) error {
		var shelfID, bookID string
		if err := rows.Scan(&shelfID, &bookID); err != nil {
			return err
		}
		return enqueue("shelf_item", shelfItemID(shelfID, bookID), struct {
			ShelfID string `json:"shelfId"`
			BookID  string `json:"bookId"`
		}{shelfID, bookID})
	}); err != nil {
		return err
	}
	// Tags.
	if err := eachRow(ctx, tx, `SELECT t.id, t.book_id, t.name FROM tags t JOIN books b ON b.id = t.book_id AND b.deleted = 0 WHERE t.deleted = 0 ORDER BY t.id`, func(rows *sql.Rows) error {
		var id, bookID, name string
		if err := rows.Scan(&id, &bookID, &name); err != nil {
			return err
		}
		return enqueue("tag", id, struct {
			BookID string `json:"bookId"`
			Name   string `json:"name"`
		}{bookID, name})
	}); err != nil {
		return err
	}
	// Synced settings.
	for _, key := range settingKeys {
		var value string
		err := tx.QueryRowContext(ctx, "SELECT v FROM sync_state WHERE k = ?", key).Scan(&value)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		if err := enqueue("setting", key, struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}{key, value}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func queryStrings(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

func eachRow(ctx context.Context, tx *sql.Tx, query string, scan func(*sql.Rows) error, args ...any) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
