package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/formats/cbr"
	"emberquire/internal/formats/cbz"
	"emberquire/internal/formats/epub"
	"emberquire/internal/formats/fb2"
	"emberquire/internal/formats/mobi"
	"emberquire/internal/formats/pdf"
	"emberquire/internal/formats/text"
	"emberquire/internal/store"
)

const MaxBookBytes = 200 * 1024 * 1024

var coverExtensions = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

type Library struct {
	root  string
	store *store.Store
}

func New(root string, storage *store.Store) *Library { return &Library{root: root, store: storage} }

func (l *Library) Import(ctx context.Context, path string) (bool, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".epub" && ext != ".pdf" && ext != ".txt" && ext != ".mobi" && ext != ".azw3" && ext != ".cbz" && ext != ".cbr" && ext != ".fb2" && ext != ".md" && ext != ".markdown" && ext != ".html" && ext != ".htm" {
		return false, errors.New("import supports EPUB, PDF, TXT, MD, HTML, MOBI, AZW3, CBZ, CBR and FB2 only")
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
	var cover []byte
	var coverExt string
	var chunks []core.TextChunk
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	switch ext {
	case ".epub":
		publication, err := epub.Open(temp, size)
		if err != nil {
			return false, err
		}
		metadata := publication.Metadata
		if metadata.Title != "" {
			title = metadata.Title
		} else if publication.Title != "" {
			title = publication.Title
		}
		author = metadata.Author
		if author == "" {
			author = publication.Author
		}
		if data, media, err := publication.Cover(); err == nil {
			cover, coverExt = data, coverExtensions[media]
		}
		tocLabels := map[int]string{}
		for _, entry := range publication.TOC {
			if _, seen := tocLabels[entry.Index]; !seen {
				if label := strings.TrimSpace(entry.Label); label != "" {
					tocLabels[entry.Index] = label
				}
			}
		}
		for i, name := range publication.Spine {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			text, err := publication.Text(name)
			if err == nil && text != "" {
				label := tocLabels[i]
				if label == "" {
					label = name
				}
				chunks = append(chunks, core.TextChunk{ID: strconv.Itoa(i), Path: label, Text: text})
			}
		}
	case ".pdf":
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
		for i := range min(doc.Pages, 5000) {
			if err := ctx.Err(); err != nil {
				doc.Close()
				return false, err
			}
			text, err := doc.Text(i)
			if err == nil && strings.TrimSpace(text) != "" {
				chunks = append(chunks, core.TextChunk{ID: strconv.Itoa(i), Path: fmt.Sprintf("第 %d 页", i+1), Text: text})
			}
		}
		if img, renderErr := doc.RenderSize(0, 480, 640); renderErr == nil {
			var buf bytes.Buffer
			if png.Encode(&buf, img) == nil {
				cover, coverExt = buf.Bytes(), ".png"
			}
		}
		if err := doc.Close(); err != nil {
			return false, err
		}
	case ".txt":
		doc, err := text.Open(temp, size)
		if err != nil {
			return false, err
		}
		for i, section := range doc.Sections {
			chunks = append(chunks, core.TextChunk{ID: strconv.Itoa(i), Path: section.Title, Text: section.Title + " " + section.Text})
		}
	case ".md", ".markdown":
		doc, err := text.OpenMarkdown(temp, size)
		if err != nil {
			return false, err
		}
		for i, section := range doc.Sections {
			chunks = append(chunks, core.TextChunk{ID: strconv.Itoa(i), Path: section.Title, Text: section.Title + " " + section.Text})
		}
	case ".html", ".htm":
		doc, err := text.OpenHTML(temp, size)
		if err != nil {
			return false, err
		}
		for i, section := range doc.Sections {
			chunks = append(chunks, core.TextChunk{ID: strconv.Itoa(i), Path: section.Title, Text: section.Title + " " + section.Text})
		}
	case ".fb2":
		doc, err := fb2.Open(temp, size)
		if err != nil {
			return false, err
		}
		if doc.Title != "" {
			title = doc.Title
		}
		author = doc.Author
		for i, section := range doc.Sections {
			chunks = append(chunks, core.TextChunk{ID: strconv.Itoa(i), Path: section.Title, Text: section.Title + " " + section.Text})
		}
	case ".cbz":
		doc, err := cbz.Open(temp, size)
		if err != nil {
			return false, err
		}
		title = doc.Title(title)
		if data, media, e := doc.Cover(); e == nil {
			cover, coverExt = data, coverExtensions[media]
		}
	case ".cbr":
		doc, err := cbr.Open(temp, size)
		if err != nil {
			return false, err
		}
		title = doc.Title(title)
		if data, media, e := doc.Cover(temp); e == nil {
			cover, coverExt = data, coverExtensions[media]
		}
	case ".mobi", ".azw3":
		doc, err := mobi.Open(temp, size)
		if err != nil {
			return false, err
		}
		if doc.Title != "" {
			title = doc.Title
		}
		author = doc.Author
		if data, e := doc.Cover(); len(data) > 0 && e != "" {
			cover, coverExt = data, "."+e
		}
		for i, section := range doc.Sections {
			chunks = append(chunks, core.TextChunk{ID: strconv.Itoa(i), Path: section.Title, Text: section.Title + " " + doc.Text(i)})
		}
	}
	if err := temp.Sync(); err != nil {
		return false, err
	}
	if err := temp.Close(); err != nil {
		return false, err
	}
	format := strings.TrimPrefix(ext, ".")
	if format == "azw3" {
		format = "mobi"
	}
	if format == "markdown" {
		format = "md"
	}
	if format == "htm" {
		format = "html"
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
	var coverPath string
	if len(cover) > 0 && coverExt != "" {
		coverPath = filepath.ToSlash(filepath.Join("covers", digest+coverExt))
		if err := os.MkdirAll(filepath.Join(l.root, "covers"), 0700); err != nil {
			return false, err
		}
		if err := os.WriteFile(filepath.Join(l.root, coverPath), cover, 0600); err != nil && !os.IsExist(err) {
			return false, err
		}
	}
	// The book ID is its content hash: every device that imports the
	// same file derives the same entity ID, so synced progress, marks
	// and memberships converge instead of orphaning under remote IDs.
	return l.store.AddBook(ctx, core.Book{
		ID: digest, Hash: digest, Format: format,
		Path: filepath.ToSlash(relative), Size: size, Cover: coverPath,
		Title: title, Author: author, AddedAt: time.Now().UTC(),
	}, chunks...)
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
