package store

import (
	"context"
	"time"

	"emberquire/internal/core"
)

func (s *Store) Book(ctx context.Context, id string) (core.Book, error) {
	var book core.Book
	var added int64
	err := s.db.QueryRowContext(ctx, "SELECT id, hash, format, path, size, title, author, COALESCE(cover_path, ''), added_at FROM books WHERE id = ? AND deleted = 0", id).Scan(&book.ID, &book.Hash, &book.Format, &book.Path, &book.Size, &book.Title, &book.Author, &book.Cover, &added)
	book.AddedAt = time.UnixMilli(added).UTC()
	return book, err
}
