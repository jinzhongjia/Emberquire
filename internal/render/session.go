package render

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"image/png"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/formats/cbr"
	"emberquire/internal/formats/cbz"
	"emberquire/internal/formats/epub"
	"emberquire/internal/formats/fb2"
	"emberquire/internal/formats/mobi"
	"emberquire/internal/formats/pdf"
	"emberquire/internal/formats/text"
	"emberquire/internal/library"
	"emberquire/internal/store"
	"github.com/oklog/ulid/v2"
)

const ContentSecurityPolicy = "default-src 'none'; img-src book: data:; style-src 'self' 'unsafe-inline'; font-src book:; script-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

type Session struct {
	Book    core.Book
	Token   string
	Count   int
	TOC     []epub.TOCEntry
	CSS     string
	mu      sync.RWMutex
	index   int
	file    *os.File
	epub    *epub.Publication
	mobi    *mobi.Document
	pdf     *pdf.Document
	cbz     *cbz.Document
	cbr     *cbr.Document
	cbrMu   sync.Mutex
	pager   *cbr.Pager
	text    *text.Document
	storage *store.Store
	closed  bool
	timedAt time.Time
	zoom    float64
}

func Open(ctx context.Context, lib *library.Library, storage *store.Store, id string) (*Session, error) {
	book, file, err := lib.OpenBook(ctx, id)
	if err != nil {
		return nil, err
	}
	session := &Session{Book: book, Token: strings.ToLower(ulid.Make().String()), file: file, storage: storage, timedAt: time.Now()}
	scale, _ := strconv.ParseFloat(setting(ctx, storage, "reader.font_scale"), 64)
	leading, _ := strconv.ParseFloat(setting(ctx, storage, "reader.line_height"), 64)
	session.CSS = ReaderCSS(scale, setting(ctx, storage, "reader.theme"), setting(ctx, storage, "reader.font"), leading, setting(ctx, storage, "reader.vertical") == "1")
	session.zoom = 1
	if scale > 0 {
		session.zoom = max(0.5, min(scale, 3))
	}
	info, err := file.Stat()
	if err != nil {
		session.Close()
		return nil, err
	}
	switch book.Format {
	case "epub":
		session.epub, err = epub.Open(file, info.Size())
		if err == nil {
			session.Count = len(session.epub.Spine)
			session.TOC = session.epub.TOC
		}
	case "pdf":
		session.pdf, err = pdf.Open(ctx, file, info.Size())
		if err == nil {
			session.Count = session.pdf.Pages
			if outlines, e := session.pdf.Outlines(); e == nil {
				for _, outline := range outlines {
					session.TOC = append(session.TOC, epub.TOCEntry{Label: strings.Repeat("　", outline.Depth) + outline.Title, Index: outline.Page})
				}
			}
		}
	case "mobi":
		session.mobi, err = mobi.Open(file, info.Size())
		if err == nil {
			session.Count = len(session.mobi.Sections)
			for i, section := range session.mobi.Sections {
				session.TOC = append(session.TOC, epub.TOCEntry{Label: section.Title, Index: i})
			}
		}
	case "cbz":
		session.cbz, err = cbz.Open(file, info.Size())
		if err == nil {
			session.Count = session.cbz.Pages()
		}
	case "cbr":
		session.cbr, err = cbr.Open(file, info.Size())
		session.pager = session.cbr.NewPager(file)
		if err == nil {
			session.Count = session.cbr.Pages()
		}
	case "txt":
		session.text, err = text.Open(file, info.Size())
		if err == nil {
			session.Count = len(session.text.Sections)
			for i, section := range session.text.Sections {
				session.TOC = append(session.TOC, epub.TOCEntry{Label: section.Title, Index: i})
			}
		}
	case "md":
		session.text, err = text.OpenMarkdown(file, info.Size())
		if err == nil {
			session.Count = len(session.text.Sections)
			for i, section := range session.text.Sections {
				session.TOC = append(session.TOC, epub.TOCEntry{Label: section.Title, Index: i})
			}
		}
	case "html":
		session.text, err = text.OpenHTML(file, info.Size())
		if err == nil {
			session.Count = len(session.text.Sections)
			for i, section := range session.text.Sections {
				session.TOC = append(session.TOC, epub.TOCEntry{Label: section.Title, Index: i})
			}
		}
	case "fb2":
		var doc *fb2.Document
		doc, err = fb2.Open(file, info.Size())
		if err == nil {
			session.text = &text.Document{Sections: doc.Sections}
			session.Count = len(doc.Sections)
			for i, section := range doc.Sections {
				session.TOC = append(session.TOC, epub.TOCEntry{Label: section.Title, Index: i})
			}
		}
	default:
		err = errors.New("unsupported reading format")
	}
	if err != nil {
		session.Close()
		return nil, err
	}
	loc, err := storage.Progress(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		session.Close()
		return nil, err
	}
	if loc.Kind == book.Format {
		if book.Format == "pdf" || book.Format == "cbz" || book.Format == "cbr" {
			session.index = loc.Page
		} else {
			session.index = loc.SpineIndex
			for index, href := range epubSpine(session) {
				if href == loc.Href {
					session.index = index
					break
				}
			}
		}
		session.index = max(0, min(session.index, session.Count-1))
	}
	return session, nil
}

func epubSpine(s *Session) []string {
	if s.epub == nil {
		return nil
	}
	return s.epub.Spine
}

func setting(ctx context.Context, storage *store.Store, key string) string {
	value, err := storage.Setting(ctx, key)
	if err != nil {
		return ""
	}
	return value
}

func (s *Session) Position() int { s.mu.RLock(); defer s.mu.RUnlock(); return s.index }

func (s *Session) SetCSS(css string) { s.mu.Lock(); s.CSS = css; s.mu.Unlock() }

// SetZoom changes the PDF render resolution multiplier (0.5–3).
func (s *Session) SetZoom(z float64) {
	s.mu.Lock()
	s.zoom = max(0.5, min(z, 3))
	s.mu.Unlock()
}

func (s *Session) Locator() core.Locator {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.locator(s.index)
}

func (s *Session) locator(index int) core.Locator {
	loc := core.Locator{Kind: s.Book.Format}
	if s.Count > 1 {
		loc.Percent = float64(index) / float64(s.Count-1)
	}
	if s.epub != nil {
		loc.Href, loc.SpineIndex = s.epub.Spine[index], index
	} else if s.text != nil || s.mobi != nil {
		loc.SpineIndex = index
	} else {
		loc.Page = index
	}
	return loc
}

func (s *Session) URL(index int) string {
	name := fmt.Sprintf("/page/%d", index)
	if s.epub != nil && index >= 0 && index < len(s.epub.Spine) {
		name = "/" + s.epub.Spine[index]
	} else if s.text != nil || s.mobi != nil {
		name = fmt.Sprintf("/chapter/%d", index)
	}
	return (&url.URL{Scheme: "book", Host: s.Token, Path: name}).String()
}

func (s *Session) Move(ctx context.Context, index int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("reading session is closed")
	}
	if index < 0 || index >= s.Count {
		return errors.New("reading position outside book")
	}
	loc := s.locator(index)
	if err := s.storage.SaveProgress(ctx, s.Book.ID, loc); err != nil {
		return err
	}
	s.index = index
	s.flushReading()
	return nil
}

// flushReading banks elapsed reading time into the local stats table.
// Called under s.mu; a flush every Move keeps loss small on crash.
func (s *Session) flushReading() {
	if s.storage == nil || s.timedAt.IsZero() {
		return
	}
	elapsed := time.Since(s.timedAt)
	const maxSlice = 8 * time.Hour
	if elapsed < time.Second {
		return
	}
	if elapsed > maxSlice {
		elapsed = maxSlice
	}
	s.timedAt = time.Now()
	_ = s.storage.RecordReading(context.Background(), s.Book.ID, int64(elapsed/time.Second))
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.flushReading()
	var err error
	if s.pdf != nil {
		err = s.pdf.Close()
	}
	if s.file != nil {
		err = errors.Join(err, s.file.Close())
	}
	return err
}

func (s *Session) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	w.Header().Set("Content-Security-Policy", ContentSecurityPolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if s.closed {
		http.Error(w, "reading session closed", http.StatusGone)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if r.URL.Host != s.Token || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
		http.NotFound(w, r)
		return
	}
	if s.cbz != nil || s.cbr != nil {
		s.serveCBZ(w, r, name)
		return
	}
	if s.pdf != nil {
		s.servePDF(w, r, name)
		return
	}
	if s.text != nil {
		s.serveText(w, r, name)
		return
	}
	if s.mobi != nil {
		s.serveMobi(w, r, name)
		return
	}
	data, media, err := s.epub.Resource(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if media == "application/xhtml+xml" {
		data, err = sanitize(data, name, s)
		media = "text/html; charset=utf-8"
		if err != nil {
			http.Error(w, "cannot render chapter", http.StatusUnprocessableEntity)
			return
		}
	} else if !allowedMedia(media) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", media)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (s *Session) serveText(w http.ResponseWriter, r *http.Request, name string) {
	value, found := strings.CutPrefix(name, "chapter/")
	index, err := strconv.Atoi(value)
	if !found || err != nil || index < 0 || index >= s.Count {
		http.NotFound(w, r)
		return
	}
	data, err := s.text.HTML(index)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	data, err = sanitize(data, name, s)
	if err != nil {
		http.Error(w, "cannot render section", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (s *Session) serveMobi(w http.ResponseWriter, r *http.Request, name string) {
	if value, found := strings.CutPrefix(name, "image/"); found {
		index, err := strconv.Atoi(value)
		if err != nil || index < 1 {
			http.NotFound(w, r)
			return
		}
		data, ext, err := s.mobi.Image(s.file, index)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/"+ext)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
		return
	}
	value, found := strings.CutPrefix(name, "chapter/")
	index, err := strconv.Atoi(value)
	if !found || err != nil || index < 0 || index >= s.Count {
		http.NotFound(w, r)
		return
	}
	data, err := sanitize([]byte(s.mobi.Sections[index].HTML), name, s)
	if err != nil {
		http.Error(w, "cannot render section", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (s *Session) servePDF(w http.ResponseWriter, r *http.Request, name string) {
	value, found := strings.CutPrefix(name, "page/")
	if !found {
		http.NotFound(w, r)
		return
	}
	isImage := strings.HasSuffix(value, ".png")
	index, err := strconv.Atoi(strings.TrimSuffix(value, ".png"))
	if err != nil || index < 0 || index >= s.Count {
		http.NotFound(w, r)
		return
	}
	if !isImage {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method != http.MethodHead {
			_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>%s</title><style>html,body{margin:0;background:#eee}img{display:block;max-width:100%%;height:auto;margin:auto}</style></head><body><img alt="第 %d 页" src="%s.png"></body></html>`, html.EscapeString(s.Book.Title), index+1, html.EscapeString(s.URL(index)))
		}
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if r.Method == http.MethodHead {
		return
	}
	width, height := int(1400*s.zoom), int(1800*s.zoom)
	img, err := s.pdf.RenderSize(index, width, height)
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		http.Error(w, "cannot render PDF page", http.StatusUnprocessableEntity)
		return
	}
	_ = png.Encode(w, img)
}

// serveCBZ renders comic pages: page/N is an HTML wrapper, page/N/img
// is the raw image payload.
func (s *Session) serveCBZ(w http.ResponseWriter, r *http.Request, name string) {
	value, found := strings.CutPrefix(name, "page/")
	if !found {
		http.NotFound(w, r)
		return
	}
	raw := strings.HasSuffix(value, "/img")
	index, err := strconv.Atoi(strings.TrimSuffix(value, "/img"))
	if err != nil || index < 0 || index >= s.Count {
		http.NotFound(w, r)
		return
	}
	if !raw {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method != http.MethodHead {
			_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>%s</title><style>html,body{margin:0;background:#111}img{display:block;max-width:100%%;height:auto;margin:auto}</style></head><body><img alt="第 %d 页" src="%s/img"></body></html>`, html.EscapeString(s.Book.Title), index+1, html.EscapeString(s.URL(index)))
		}
		return
	}
	var data []byte
	var media string
	if s.cbr != nil {
		s.cbrMu.Lock()
		data, media, err = s.pager.Page(index)
		s.cbrMu.Unlock()
	} else {
		data, media, err = s.cbz.Page(index)
	}
	if err != nil || !strings.HasPrefix(media, "image/") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", media)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func allowedMedia(media string) bool {
	switch media {
	case "text/css", "image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml", "font/otf", "font/ttf", "font/woff", "font/woff2", "application/vnd.ms-opentype", "application/font-woff":
		return true
	}
	return false
}
