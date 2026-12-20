package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"emberquire/internal/core"
	"github.com/oklog/ulid/v2"
)

func (s *Store) AddBookmark(ctx context.Context, bookID string, loc core.Locator, label string) (core.Bookmark, error) {
	data, err := json.Marshal(loc)
	if err != nil {
		return core.Bookmark{}, err
	}
	mark := core.Bookmark{ID: ulid.Make().String(), BookID: bookID, Locator: loc, Label: label, CreatedAt: time.Now().UTC()}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mark, err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return mark, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO bookmarks (id, book_id, locator, label, hlc, created_at) VALUES (?, ?, ?, ?, ?, ?)", mark.ID, bookID, string(data), label, hlc, mark.CreatedAt.UnixMilli()); err != nil {
		return mark, err
	}
	if err := markEntity(ctx, tx, "bookmark", mark.ID, hlc); err != nil {
		return mark, err
	}
	if err := enqueue(ctx, tx, "bookmark", mark.ID, hlc, "upsert", mark); err != nil {
		return mark, err
	}
	return mark, tx.Commit()
}

// RenameBookmark updates a bookmark label and replicates the change.
func (s *Store) RenameBookmark(ctx context.Context, id, label string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE bookmarks SET label = ?, hlc = ? WHERE id = ? AND deleted = 0", label, hlc, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	var mark core.Bookmark
	var data string
	var created int64
	if err := tx.QueryRowContext(ctx, "SELECT id, book_id, locator, label, created_at FROM bookmarks WHERE id = ?", id).Scan(&mark.ID, &mark.BookID, &data, &mark.Label, &created); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(data), &mark.Locator); err != nil {
		return err
	}
	mark.CreatedAt = time.UnixMilli(created).UTC()
	if err := markEntity(ctx, tx, "bookmark", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "bookmark", id, hlc, "upsert", mark); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Bookmarks(ctx context.Context, bookID string) ([]core.Bookmark, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, book_id, locator, label, created_at FROM bookmarks WHERE book_id = ? AND deleted = 0 ORDER BY created_at, id", bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	marks := []core.Bookmark{}
	for rows.Next() {
		var mark core.Bookmark
		var data string
		var created int64
		if err := rows.Scan(&mark.ID, &mark.BookID, &data, &mark.Label, &created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &mark.Locator); err != nil {
			return nil, err
		}
		mark.CreatedAt = time.UnixMilli(created).UTC()
		marks = append(marks, mark)
	}
	return marks, rows.Err()
}

func (s *Store) DeleteBookmark(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE bookmarks SET deleted = 1, hlc = ? WHERE id = ? AND deleted = 0", hlc, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	if err := markEntity(ctx, tx, "bookmark", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "bookmark", id, hlc, "delete", struct {
		ID string `json:"id"`
	}{id}); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkCounts returns bookmark+annotation totals per book for the shelf.
func (s *Store) MarkCounts(ctx context.Context) (map[string][2]int, error) {
	counts := map[string][2]int{}
	for _, query := range []struct {
		table string
		slot  int
	}{{"bookmarks", 0}, {"annotations", 1}} {
		rows, err := s.db.QueryContext(ctx, "SELECT book_id, COUNT(*) FROM "+query.table+" WHERE deleted = 0 GROUP BY book_id")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var bookID string
			var n int
			if err := rows.Scan(&bookID, &n); err != nil {
				rows.Close()
				return nil, err
			}
			pair := counts[bookID]
			pair[query.slot] = n
			counts[bookID] = pair
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return counts, nil
}
