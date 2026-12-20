package library

import (
	"context"
	"errors"
	"io"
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

const maxCoverBytes = 16 * 1024 * 1024

func (l *Library) Cover(ctx context.Context, id string) ([]byte, error) {
	book, err := l.store.Book(ctx, id)
	if err != nil {
		return nil, err
	}
	if book.Cover == "" {
		return nil, os.ErrNotExist
	}
	root, err := os.OpenRoot(l.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.Open(book.Cover)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCoverBytes {
		if err == nil {
			err = errors.New("invalid cover file")
		}
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxCoverBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxCoverBytes {
		return nil, errors.New("cover file exceeds size limit")
	}
	return data, nil
}
