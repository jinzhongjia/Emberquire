// Package cbr parses CBR comic archives: a RAR of image files read in
// name order, one image per page. RAR is a streaming format, so each
// page read decompresses sequentially from the archive start.
package cbr

import (
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"github.com/nwaples/rardecode/v2"
)

const maxPage = 64 << 20

var imageExt = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif",
	".bmp": "image/bmp",
}

func isImage(name string) bool {
	_, ok := imageExt[strings.ToLower(path.Ext(name))]
	return ok
}

// Document is an enumerated CBR archive; Page reads from a fresh reader.
type Document struct {
	pages []string
	size  int64
}

func (d *Document) Pages() int  { return len(d.pages) }
func (d *Document) Size() int64 { return d.size }

// Open lists the archive's image entries in sorted order.
func Open(r io.ReaderAt, size int64) (*Document, error) {
	rr, err := rardecode.NewReader(io.NewSectionReader(r, 0, size))
	if err != nil {
		return nil, fmt.Errorf("invalid CBR archive: %w", err)
	}
	var pages []string
	for {
		header, err := rr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid CBR archive: %w", err)
		}
		name := strings.ReplaceAll(header.Name, "\\", "/")
		if !header.IsDir && isImage(name) && !strings.HasPrefix(name, "__MACOSX/") {
			if header.UnPackedSize > maxPage {
				return nil, fmt.Errorf("CBR page too large: %s", name)
			}
			pages = append(pages, name)
		}
		// Discard contents while enumerating; Next requires draining.
		if _, err := io.Copy(io.Discard, io.LimitReader(rr, maxPage)); err != nil {
			return nil, fmt.Errorf("invalid CBR archive: %w", err)
		}
	}
	sort.Strings(pages)
	if len(pages) == 0 {
		return nil, errors.New("CBR contains no image pages")
	}
	return &Document{pages: pages, size: size}, nil
}

// Page decompresses a page image from a fresh archive stream.
func (d *Document) Page(r io.ReaderAt, index int) ([]byte, string, error) {
	if index < 0 || index >= len(d.pages) {
		return nil, "", errors.New("page outside archive")
	}
	target := d.pages[index]
	rr, err := rardecode.NewReader(io.NewSectionReader(r, 0, d.size))
	if err != nil {
		return nil, "", err
	}
	for {
		header, err := rr.Next()
		if errors.Is(err, io.EOF) {
			return nil, "", errors.New("page missing from archive")
		}
		if err != nil {
			return nil, "", err
		}
		name := strings.ReplaceAll(header.Name, "\\", "/")
		if !header.IsDir && name == target {
			data, err := io.ReadAll(io.LimitReader(rr, maxPage))
			return data, imageExt[strings.ToLower(path.Ext(name))], err
		}
		if _, err := io.Copy(io.Discard, io.LimitReader(rr, maxPage)); err != nil {
			return nil, "", err
		}
	}
}

// Cover returns the first page image.
func (d *Document) Cover(r io.ReaderAt) ([]byte, string, error) {
	return d.Page(r, 0)
}

// Title derives a display title from the first page's directory.
func (d *Document) Title(fallback string) string {
	if dir := path.Dir(d.pages[0]); dir != "." && dir != "/" {
		return path.Base(dir)
	}
	return fallback
}

// Pager caches a running decompress stream so sequential page reads
// (the common case while reading) don't rescan the archive from the
// start. Pages are addressed by sorted index; when a requested page was
// already streamed past, the pager rewinds once and continues.
type Pager struct {
	d      *Document
	r      io.ReaderAt
	rr     *rardecode.Reader
	passed map[string]bool
}

// NewPager opens a paged reader over the same archive Document.
func (d *Document) NewPager(r io.ReaderAt) *Pager {
	return &Pager{d: d, r: r}
}

// Page returns the image at sorted index, reusing the stream when the
// page still lies ahead in archive order.
func (p *Pager) Page(index int) ([]byte, string, error) {
	if index < 0 || index >= len(p.d.pages) {
		return nil, "", errors.New("page outside archive")
	}
	target := p.d.pages[index]
	if p.rr == nil || p.passed[target] {
		rr, err := rardecode.NewReader(io.NewSectionReader(p.r, 0, p.d.size))
		if err != nil {
			return nil, "", err
		}
		p.rr, p.passed = rr, map[string]bool{}
	}
	for {
		header, err := p.rr.Next()
		if errors.Is(err, io.EOF) {
			p.rr = nil
			return nil, "", errors.New("page missing from archive")
		}
		if err != nil {
			p.rr = nil
			return nil, "", err
		}
		name := strings.ReplaceAll(header.Name, "\\", "/")
		if !header.IsDir && name == target {
			data, err := io.ReadAll(io.LimitReader(p.rr, maxPage))
			p.passed[name] = true
			return data, imageExt[strings.ToLower(path.Ext(name))], err
		}
		if !header.IsDir {
			p.passed[name] = true
		}
		if _, err := io.Copy(io.Discard, io.LimitReader(p.rr, maxPage)); err != nil {
			p.rr = nil
			return nil, "", err
		}
	}
}
