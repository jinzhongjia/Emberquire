package library

import (
	"context"
	"errors"
	"os"

	"emberquire/internal/core"
)

func (l *Library) OpenBook(ctx context.Context, id string) (core.Book, *os.File, error) {
	book, err := l.store.Book(ctx, id)
	if err != nil {
		return book, nil, err
	}
	root, err := os.OpenRoot(l.root)
	if err != nil {
		return book, nil, err
	}
	defer root.Close()
	file, err := root.Open(book.Path)
	if err != nil {
		return book, nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxBookBytes {
		file.Close()
		if err == nil {
			err = errors.New("invalid library file")
		}
		return book, nil, err
	}
	return book, file, nil
}
