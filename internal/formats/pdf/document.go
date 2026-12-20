package pdf

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

type Document struct {
	Pages    int
	Title    string
	Author   string
	mu       sync.Mutex
	pool     pdfium.Pool
	instance pdfium.Pdfium
	ref      references.FPDF_DOCUMENT
	cancel   context.CancelFunc
	closed   bool
}

func Open(ctx context.Context, reader io.ReadSeeker, size int64) (*Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(30*time.Second, cancel)
	defer timer.Stop()
	config := wazero.NewRuntimeConfig().WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).WithMemoryLimitPages(4096).WithCloseOnContextDone(true)
	pool, err := webassembly.Init(webassembly.Config{Context: ctx, MaxIdle: 1, MaxTotal: 1, FSConfig: wazero.NewFSConfig(), RuntimeConfig: config})
	if err != nil {
		cancel()
		return nil, err
	}
	doc := &Document{pool: pool, cancel: cancel}
	instance, err := pool.GetInstance(30 * time.Second)
	if err != nil {
		doc.Close()
		return nil, err
	}
	doc.instance = instance
	opened, err := instance.OpenDocument(&requests.OpenDocument{FileReader: reader, FileReaderSize: size})
	if err != nil {
		doc.Close()
		return nil, err
	}
	doc.ref = opened.Document
	count, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.ref})
	if err != nil {
		doc.Close()
		return nil, err
	}
	if count.PageCount < 1 {
		doc.Close()
		return nil, errors.New("PDF has no pages")
	}
	doc.Pages = count.PageCount
	meta, err := instance.GetMetaData(&requests.GetMetaData{Document: doc.ref})
	if err != nil {
		doc.Close()
		return nil, err
	}
	for _, tag := range meta.Tags {
		switch tag.Tag {
		case "Title":
			doc.Title = tag.Value
		case "Author":
			doc.Author = tag.Value
		}
	}
	return doc, nil
}

// Outline is a PDF bookmark resolved to a zero-based page index.
type Outline struct {
	Title string
	Page  int
	Depth int
}

// Outlines returns the document's bookmark tree flattened in order.
// Bookmarks without a resolvable page destination are skipped.
func (d *Document) Outlines() ([]Outline, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, errors.New("PDF is closed")
	}
	timer := time.AfterFunc(30*time.Second, d.cancel)
	defer timer.Stop()
	result, err := d.instance.GetBookmarks(&requests.GetBookmarks{Document: d.ref})
	if err != nil {
		return nil, err
	}
	var outline []Outline
	var walk func(items []responses.GetBookmarksBookmark, depth int)
	walk = func(items []responses.GetBookmarksBookmark, depth int) {
		for _, item := range items {
			if item.DestInfo != nil && item.DestInfo.PageIndex >= 0 && item.DestInfo.PageIndex < d.Pages {
				outline = append(outline, Outline{Title: strings.TrimSpace(item.Title), Page: item.DestInfo.PageIndex, Depth: depth})
			}
			walk(item.Children, depth+1)
		}
	}
	walk(result.Bookmarks, 0)
	return outline, nil
}

func (d *Document) Text(index int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return "", errors.New("PDF is closed")
	}
	if index < 0 || index >= d.Pages {
		return "", errors.New("PDF page outside document")
	}
	timer := time.AfterFunc(30*time.Second, d.cancel)
	defer timer.Stop()
	result, err := d.instance.GetPageText(&requests.GetPageText{Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: index}}})
	if err != nil {
		return "", err
	}
	return result.Text, nil
}

func (d *Document) Render(index int) (image.Image, error) {
	return d.RenderSize(index, 1400, 1800)
}

func (d *Document) RenderSize(index, width, height int) (image.Image, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, errors.New("PDF is closed")
	}
	if index < 0 || index >= d.Pages {
		return nil, errors.New("PDF page outside document")
	}
	if width <= 0 || height <= 0 || width > 4096 || height > 4096 {
		return nil, errors.New("invalid PDF render size")
	}
	timer := time.AfterFunc(30*time.Second, d.cancel)
	defer timer.Stop()
	result, err := d.instance.RenderPageInPixels(&requests.RenderPageInPixels{Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: index}}, Width: width, Height: height})
	if err != nil {
		return nil, err
	}
	defer result.Cleanup()
	img := image.NewRGBA(result.Result.Image.Bounds())
	draw.Draw(img, img.Bounds(), result.Result.Image, result.Result.Image.Bounds().Min, draw.Src)
	return img, nil
}

func (d *Document) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	d.cancel()
	var err error
	if d.instance != nil {
		err = d.instance.Close()
	}
	if d.pool != nil {
		err = errors.Join(err, d.pool.Close())
	}
	return err
}
