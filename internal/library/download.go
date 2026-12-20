package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"emberquire/internal/sync"
)

// Download fetches a cloud-only book (path == "") from the sync server,
// verifies its SHA-256 against the catalog hash, atomically links it into
// the library and marks the row local. The file content is addressed by
// hash, so a corrupt or swapped download is rejected before it lands.
func (l *Library) Download(ctx context.Context, client *sync.Client, bookID string) error {
	book, err := l.store.Book(ctx, bookID)
	if err != nil {
		return err
	}
	if book.Path != "" {
		return nil
	}
	if client == nil {
		return errors.New("sync is not configured")
	}
	if len(book.Hash) != 64 {
		return errors.New("book hash is not a verifiable sha256")
	}
	body, err := client.DownloadBook(ctx, book.Hash)
	if err != nil {
		return err
	}
	defer body.Close()

	if err := os.MkdirAll(filepath.Join(l.root, "books"), 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Join(l.root, "books"), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())

	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(body, MaxBookBytes+1))
	if err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if size == 0 || size > MaxBookBytes {
		return errors.New("downloaded book size outside supported range")
	}
	if hex.EncodeToString(hash.Sum(nil)) != book.Hash {
		return errors.New("downloaded book hash mismatch")
	}

	ext := "." + book.Format
	if book.Format == "mobi" {
		ext = ".mobi"
	}
	relative := filepath.Join("books", book.Hash[:2], book.Hash+ext)
	target := filepath.Join(l.root, relative)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	if err := os.Link(temp.Name(), target); err != nil && !os.IsExist(err) {
		return err
	}
	return l.store.MarkBookLocal(ctx, bookID, filepath.ToSlash(relative), size)
}
