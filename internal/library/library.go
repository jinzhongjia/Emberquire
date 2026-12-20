package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/formats/epub"
	"emberquire/internal/formats/pdf"
	"emberquire/internal/store"
	"github.com/oklog/ulid/v2"
)

const MaxBookBytes = 200 * 1024 * 1024

type Library struct {
	root  string
	store *store.Store
}

func New(root string, storage *store.Store) *Library { return &Library{root: root, store: storage} }

func (l *Library) Import(ctx context.Context, path string) (bool, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".epub" && ext != ".pdf" {
		return false, errors.New("initial import supports EPUB and PDF only")
	}
	source, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > MaxBookBytes {
		return false, errors.New("book must be a regular nonempty file of at most 200 MiB")
	}
	if err := os.MkdirAll(filepath.Join(l.root, "books"), 0700); err != nil {
		return false, err
	}
	temp, err := os.CreateTemp(filepath.Join(l.root, "books"), ".import-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	hash := sha256.New()
	reader := &contextReader{ctx: ctx, reader: io.LimitReader(source, MaxBookBytes+1)}
	size, err := io.Copy(io.MultiWriter(temp, hash), reader)
	if err != nil {
		return false, err
	}
	if size == 0 || size > MaxBookBytes {
		return false, errors.New("book size outside supported range")
	}
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	author := ""
	if ext == ".epub" {
		publication, err := epub.Open(temp, size)
		if err != nil {
			return false, err
		}
		if publication.Title != "" {
			title = publication.Title
		}
		author = publication.Author
	} else {
		if err := pdf.Validate(temp, size); err != nil {
			return false, err
		}
		doc, err := pdf.Open(ctx, temp, size)
		if err != nil {
			return false, err
		}
		if strings.TrimSpace(doc.Title) != "" {
			title = strings.TrimSpace(doc.Title)
		}
		author = strings.TrimSpace(doc.Author)
		if err := doc.Close(); err != nil {
			return false, err
		}
	}
	if err := temp.Sync(); err != nil {
		return false, err
	}
	if err := temp.Close(); err != nil {
		return false, err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	relative := filepath.Join("books", digest[:2], digest+ext)
	target := filepath.Join(l.root, relative)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return false, err
	}
	if err := os.Link(temp.Name(), target); err != nil && !os.IsExist(err) {
		return false, err
	}
	return l.store.AddBook(ctx, core.Book{
		ID: ulid.Make().String(), Hash: digest, Format: strings.TrimPrefix(ext, "."),
		Path: filepath.ToSlash(relative), Size: size,
		Title: title, Author: author, AddedAt: time.Now().UTC(),
	})
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
