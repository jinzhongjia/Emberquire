package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"emberquire/internal/core"
	"github.com/oklog/ulid/v2"
)

// shelfItemID is the stable entity ID for a shelf membership.
func shelfItemID(shelfID, bookID string) string { return shelfID + ":" + bookID }

func (s *Store) CreateShelf(ctx context.Context, name string) (core.Shelf, error) {
	shelf := core.Shelf{ID: ulid.Make().String(), Name: name, CreatedAt: time.Now().UTC()}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return shelf, err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return shelf, err
	}
	var nextPos int
	_ = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(position)+1,0) FROM shelves WHERE deleted = 0").Scan(&nextPos)
	shelf.Position = nextPos
	if _, err := tx.ExecContext(ctx, "INSERT INTO shelves (id, name, position, hlc, created_at) VALUES (?, ?, ?, ?, ?)", shelf.ID, name, shelf.Position, hlc, shelf.CreatedAt.UnixMilli()); err != nil {
		return shelf, err
	}
	if err := markEntity(ctx, tx, "shelf", shelf.ID, hlc); err != nil {
		return shelf, err
	}
	if err := enqueue(ctx, tx, "shelf", shelf.ID, hlc, "upsert", shelf); err != nil {
		return shelf, err
	}
	return shelf, tx.Commit()
}

func (s *Store) Shelves(ctx context.Context) ([]core.Shelf, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, position, created_at FROM shelves WHERE deleted = 0 ORDER BY position, created_at, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	shelves := []core.Shelf{}
	for rows.Next() {
		var shelf core.Shelf
		var created int64
		if err := rows.Scan(&shelf.ID, &shelf.Name, &shelf.Position, &created); err != nil {
			return nil, err
		}
		shelf.CreatedAt = time.UnixMilli(created).UTC()
		shelves = append(shelves, shelf)
	}
	return shelves, rows.Err()
}

func (s *Store) DeleteShelf(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE shelves SET deleted = 1, hlc = ? WHERE id = ? AND deleted = 0", hlc, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	if err := markEntity(ctx, tx, "shelf", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "shelf", id, hlc, "delete", struct {
		ID string `json:"id"`
	}{id}); err != nil {
		return err
	}
	// Cascade: delete each membership so the removal propagates.
	rows, err := tx.QueryContext(ctx, "SELECT book_id FROM shelf_items WHERE shelf_id = ? AND deleted = 0", id)
	if err != nil {
		return err
	}
	var members []string
	for rows.Next() {
		var bookID string
		if err := rows.Scan(&bookID); err != nil {
			rows.Close()
			return err
		}
		members = append(members, bookID)
	}
	rows.Close()
	for _, bookID := range members {
		itemHLC, err := revision(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE shelf_items SET deleted = 1, hlc = ? WHERE shelf_id = ? AND book_id = ?", itemHLC, id, bookID); err != nil {
			return err
		}
		entityID := shelfItemID(id, bookID)
		if err := markEntity(ctx, tx, "shelf_item", entityID, itemHLC); err != nil {
			return err
		}
		if err := enqueue(ctx, tx, "shelf_item", entityID, itemHLC, "delete", struct {
			ShelfID string `json:"shelfId"`
			BookID  string `json:"bookId"`
		}{id, bookID}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AddToShelf marks a book as a member of a shelf (idempotent).
func (s *Store) AddToShelf(ctx context.Context, shelfID, bookID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	_, err = tx.ExecContext(ctx,
		`INSERT INTO shelf_items (shelf_id, book_id, hlc, added_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(shelf_id, book_id) DO UPDATE SET deleted = 0, hlc = excluded.hlc`,
		shelfID, bookID, hlc, now)
	if err != nil {
		return err
	}
	entityID := shelfItemID(shelfID, bookID)
	if err := markEntity(ctx, tx, "shelf_item", entityID, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "shelf_item", entityID, hlc, "upsert", struct {
		ShelfID string `json:"shelfId"`
		BookID  string `json:"bookId"`
	}{shelfID, bookID}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RemoveFromShelf(ctx context.Context, shelfID, bookID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE shelf_items SET deleted = 1, hlc = ? WHERE shelf_id = ? AND book_id = ?", hlc, shelfID, bookID)
	if err != nil {
		return err
	}
	entityID := shelfItemID(shelfID, bookID)
	if err := markEntity(ctx, tx, "shelf_item", entityID, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "shelf_item", entityID, hlc, "delete", struct {
		ShelfID string `json:"shelfId"`
		BookID  string `json:"bookId"`
	}{shelfID, bookID}); err != nil {
		return err
	}
	return tx.Commit()
}

// ShelfOf returns the first shelf a book belongs to, for the simple
// one-group-per-book UI. Returns "" when the book is unshelved.
func (s *Store) ShelfOf(ctx context.Context, bookID string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx,
		"SELECT shelf_id FROM shelf_items WHERE book_id = ? AND deleted = 0 ORDER BY added_at LIMIT 1", bookID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// BooksInShelf returns book IDs currently in a shelf.
func (s *Store) BooksInShelf(ctx context.Context, shelfID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT book_id FROM shelf_items WHERE shelf_id = ? AND deleted = 0", shelfID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

func applyShelf(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "UPDATE shelves SET deleted = 1, hlc = ? WHERE id = ?", op.HLC, op.EntityID)
		return err
	}
	var shelf core.Shelf
	if err := json.Unmarshal(op.Payload, &shelf); err != nil {
		return err
	}
	if shelf.ID == "" {
		shelf.ID = op.EntityID
	}
	created := shelf.CreatedAt.UnixMilli()
	if created == 0 {
		created = time.Now().UnixMilli()
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO shelves (id, name, position, hlc, created_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET name = excluded.name, position = excluded.position, hlc = excluded.hlc, deleted = 0`,
		shelf.ID, shelf.Name, shelf.Position, op.HLC, created)
	return err
}

func applyShelfItem(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	var item struct {
		ShelfID string `json:"shelfId"`
		BookID  string `json:"bookId"`
	}
	shelfID, bookID, _ := strings.Cut(op.EntityID, ":")
	if op.Kind != "delete" {
		if err := json.Unmarshal(op.Payload, &item); err != nil {
			return err
		}
		if item.ShelfID != "" {
			shelfID = item.ShelfID
		}
		if item.BookID != "" {
			bookID = item.BookID
		}
	}
	if shelfID == "" || bookID == "" {
		return nil
	}
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "UPDATE shelf_items SET deleted = 1, hlc = ? WHERE shelf_id = ? AND book_id = ?", op.HLC, shelfID, bookID)
		return err
	}
	if err := stubBook(ctx, tx, bookID, op.HLC); err != nil {
		return err
	}
	// Stub the shelf itself so an item landing before its shelf still
	// resolves to a nameable row later.
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO shelves (id, name, hlc, created_at) SELECT ?, '', ?, ? WHERE NOT EXISTS (SELECT 1 FROM shelves WHERE id = ?)",
		shelfID, op.HLC, time.Now().UnixMilli(), shelfID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO shelf_items (shelf_id, book_id, hlc, added_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(shelf_id, book_id) DO UPDATE SET deleted = 0, hlc = excluded.hlc`,
		shelfID, bookID, op.HLC, time.Now().UnixMilli())
	return err
}

// RenameShelf updates a shelf's name and replicates the change.
func (s *Store) RenameShelf(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("分组名不能为空")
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
	result, err := tx.ExecContext(ctx, "UPDATE shelves SET name = ?, hlc = ? WHERE id = ? AND deleted = 0", name, hlc, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	var shelf core.Shelf
	var created int64
	if err := tx.QueryRowContext(ctx, "SELECT id, name, position, created_at FROM shelves WHERE id = ?", id).Scan(&shelf.ID, &shelf.Name, &shelf.Position, &created); err != nil {
		return err
	}
	shelf.CreatedAt = time.UnixMilli(created).UTC()
	if err := markEntity(ctx, tx, "shelf", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "shelf", id, hlc, "upsert", shelf); err != nil {
		return err
	}
	return tx.Commit()
}

// ReorderShelf swaps a shelf with its neighbor (dir -1 up, +1 down) and
// replicates both position updates.
func (s *Store) ReorderShelf(ctx context.Context, id string, dir int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id, position, created_at FROM shelves WHERE deleted = 0 ORDER BY position, created_at, id")
	if err != nil {
		return err
	}
	type row struct {
		id      string
		pos     int
		created int64
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.pos, &r.created); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	at := -1
	for i, r := range list {
		if r.id == id {
			at = i
		}
	}
	if at < 0 {
		return sql.ErrNoRows
	}
	other := at + dir
	if other < 0 || other >= len(list) {
		return nil
	}
	// Positions may be uninitialized or drifted; normalize to row order
	// first so the swap is meaningful and stable across devices.
	for i := range list {
		list[i].pos = i
	}
	list[at].pos, list[other].pos = list[other].pos, list[at].pos
	for _, r := range []row{list[at], list[other]} {
		if _, err := tx.ExecContext(ctx, "UPDATE shelves SET position = ?, hlc = ? WHERE id = ?", r.pos, hlc, r.id); err != nil {
			return err
		}
		if err := markEntity(ctx, tx, "shelf", r.id, hlc); err != nil {
			return err
		}
		var name string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM shelves WHERE id = ?", r.id).Scan(&name); err != nil {
			return err
		}
		shelf := core.Shelf{ID: r.id, Name: name, Position: r.pos, CreatedAt: time.UnixMilli(r.created).UTC()}
		if err := enqueue(ctx, tx, "shelf", r.id, hlc, "upsert", shelf); err != nil {
			return err
		}
	}
	return tx.Commit()
}
