// Package cbz parses CBZ comic archives: a zip of image files read in
// name order, one image per page. Validation mirrors the ebook limit
// policy (bounded entries, bounded extracted size).
package cbz

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

const (
	maxEntries = 20000
	maxInflate = 512 << 20
	maxPage    = 64 << 20
)

var imageExt = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif",
	".bmp": "image/bmp",
}

// Document is an opened CBZ archive.
type Document struct {
	zip   *zip.Reader
	pages []string // zip entry names in reading order
}

func (d *Document) Pages() int { return len(d.pages) }

func (d *Document) PageName(index int) string { return d.pages[index] }

func isImage(name string) bool {
	_, ok := imageExt[strings.ToLower(path.Ext(name))]
	return ok
}

// Open validates the archive and enumerates image pages in sorted order.
func Open(r io.ReaderAt, size int64) (*Document, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("invalid CBZ archive: %w", err)
	}
	if len(zr.File) > maxEntries {
		return nil, errors.New("CBZ has too many entries")
	}
	var total int64
	var pages []string
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !isImage(f.Name) || strings.HasPrefix(f.Name, "__MACOSX/") {
			continue
		}
		if f.UncompressedSize64 > maxPage {
			return nil, fmt.Errorf("CBZ page too large: %s", f.Name)
		}
		total += int64(f.UncompressedSize64)
		if total > maxInflate {
			return nil, errors.New("CBZ uncompressed size over limit")
		}
		pages = append(pages, f.Name)
	}
	sort.Strings(pages)
	if len(pages) == 0 {
		return nil, errors.New("CBZ contains no image pages")
	}
	return &Document{zip: zr, pages: pages}, nil
}

// Page reads a page image. ext is the image extension without dot.
func (d *Document) Page(index int) (data []byte, media string, err error) {
	if index < 0 || index >= len(d.pages) {
		return nil, "", errors.New("page outside archive")
	}
	name := d.pages[index]
	media = imageExt[strings.ToLower(path.Ext(name))]
	for _, f := range d.zip.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, "", err
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, maxPage))
		return data, media, err
	}
	return nil, "", errors.New("page missing from archive")
}

// Cover returns the first page image.
func (d *Document) Cover() ([]byte, string, error) {
	return d.Page(0)
}

// Title derives a display title from the archive's first directory or
// falls back to the caller-provided filename.
func (d *Document) Title(fallback string) string {
	first := d.pages[0]
	if dir := path.Dir(first); dir != "." && dir != "/" {
		return path.Base(dir)
	}
	return fallback
}
