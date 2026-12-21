package library

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/formats/epub"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
)

func TestImportAndDeduplicate(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)
	path := filepath.Join(t.TempDir(), "测试.PDF")
	content := testutil.PDF()
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		added, err := lib.Import(ctx, path)
		if err != nil || added != (i == 0) {
			t.Fatalf("import %d: %v, %v", i, added, err)
		}
	}
	books, err := s.Books(ctx)
	if err != nil || len(books) != 1 {
		t.Fatalf("books: %v, %v", books, err)
	}
	book := books[0]
	if book.Title != "Offline Reading" || book.Author != "Test Author" || book.Format != "pdf" || len(book.Hash) != 64 {
		t.Fatalf("metadata: %+v", book)
	}
	cover, err := lib.Cover(ctx, book.ID)
	if err != nil {
		t.Fatalf("cover: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(cover))
	if err != nil || img.Bounds().Empty() {
		t.Fatalf("cover image: %v", err)
	}
	copied, err := os.ReadFile(filepath.Join(root, book.Path))
	if err != nil || string(copied) != string(content) {
		t.Fatalf("copy: %q, %v", copied, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("source changed: %v", err)
	}
	hits, err := s.Search(ctx, "Second")
	if err != nil || len(hits) != 1 || hits[0].Index() != 1 {
		t.Fatalf("pdf search: %v, %v", hits, err)
	}
}

func TestEPUBMetadataAndInvalidImport(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	lib := New(root, storage)
	source := filepath.Join(t.TempDir(), "filename.epub")
	if err := os.WriteFile(source, testutil.EPUB(t), 0600); err != nil {
		t.Fatal(err)
	}
	if added, err := lib.Import(ctx, source); err != nil || !added {
		t.Fatalf("import: %v %v", added, err)
	}
	books, err := storage.Books(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 || books[0].Title != "离线阅读" || books[0].Author != "测试作者" {
		t.Fatalf("metadata: %+v", books)
	}
	if books[0].Cover == "" || !strings.HasSuffix(books[0].Cover, ".png") {
		t.Fatalf("cover path: %+v", books[0])
	}
	cover, err := lib.Cover(ctx, books[0].ID)
	if err != nil || !bytes.Equal(cover, testutil.CoverPNG) {
		t.Fatalf("cover bytes: %v", err)
	}
	if _, err := lib.Cover(ctx, "missing-book"); err == nil {
		t.Fatal("served a cover for an unknown book")
	}
	paths, err := storage.SectionPaths(ctx, books[0].ID)
	if err != nil || paths["0"] != "第一章" || paths["1"] != "第二章" {
		t.Fatalf("EPUB section paths: %v, %v", paths, err)
	}
	hits, err := storage.Search(ctx, "恢复")
	if err != nil || len(hits) != 1 {
		t.Fatalf("search: %v, %v", hits, err)
	}
	if hits[0].Book.ID != books[0].ID || hits[0].Index() != 1 || !strings.Contains(hits[0].Snippet, "恢复") {
		t.Fatalf("search hit: %+v", hits[0])
	}
	if hits, err := storage.Search(ctx, "不存在的词语xyz"); err != nil || len(hits) != 0 {
		t.Fatalf("search: %v, %v", hits, err)
	}
	if hits, err := storage.Search(ctx, `" OR 1=1 --`); err == nil && len(hits) != 0 {
		t.Fatalf("FTS syntax was injected: %v", hits)
	}
	if err := os.WriteFile(source, []byte("not an EPUB"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, source); err == nil {
		t.Fatal("accepted invalid EPUB")
	}
	files, err := filepath.Glob(filepath.Join(root, "books", ".import-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary files leaked: %v %v", files, err)
	}
}

func TestImportEPUBRefinedMetadataAndDRM(t *testing.T) {
	write := func(t *testing.T, files map[string]string) string {
		t.Helper()
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range files {
			writer, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(writer, content); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "refined.epub")
		if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	base := func() map[string]string {
		return map[string]string{
			"mimetype":               "application/epub+zip",
			"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
			"OPS/content.opf": `<package xmlns:dc="http://purl.org/dc/elements/1.1/" unique-identifier="bookid"><metadata>` +
				`<dc:title id="sub">副标题</dc:title><dc:title id="main">主标题</dc:title>` +
				`<meta refines="#sub" property="title-type">subtitle</meta>` +
				`<meta refines="#main" property="title-type">main</meta>` +
				`<dc:creator id="c2">第二作者</dc:creator><meta refines="#c2" property="display-seq">2</meta>` +
				`<dc:creator id="c1">第一作者</dc:creator><meta refines="#c1" property="display-seq">1</meta>` +
				`<dc:language>zh</dc:language><dc:identifier id="bookid">urn:uuid:123e4567-e89b-12d3-a456-426614174000</dc:identifier>` +
				`</metadata><manifest><item id="one" href="one.xhtml" media-type="application/xhtml+xml"/>` +
				`<item id="two" href="two.xhtml" media-type="application/xhtml+xml"/></manifest>` +
				`<spine><itemref idref="one"/><itemref idref="two"/></spine></package>`,
			"OPS/one.xhtml": `<html><body><p>正文一</p></body></html>`,
			"OPS/two.xhtml": `<html><body><p>正文二</p></body></html>`,
		}
	}
	t.Run("refined metadata", func(t *testing.T) {
		ctx := context.Background()
		root := t.TempDir()
		storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer storage.Close()
		lib := New(root, storage)
		if added, err := lib.Import(ctx, write(t, base())); err != nil || !added {
			t.Fatalf("import: %v %v", added, err)
		}
		books, err := storage.Books(ctx)
		if err != nil || len(books) != 1 {
			t.Fatalf("books: %v %v", books, err)
		}
		if books[0].Title != "主标题" || books[0].Author != "第一作者, 第二作者" {
			t.Fatalf("metadata: %+v", books[0])
		}
	})
	t.Run("drm rejected", func(t *testing.T) {
		ctx := context.Background()
		root := t.TempDir()
		storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer storage.Close()
		lib := New(root, storage)
		files := base()
		files["META-INF/rights.xml"] = `<rights/>`
		if _, err := lib.Import(ctx, write(t, files)); !errors.Is(err, epub.ErrDRM) {
			t.Fatalf("expected ErrDRM, got %v", err)
		}
	})
}

func TestImportText(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)
	path := filepath.Join(t.TempDir(), "小说.txt")
	if err := os.WriteFile(path, testutil.TXT(), 0600); err != nil {
		t.Fatal(err)
	}
	if added, err := lib.Import(ctx, path); err != nil || !added {
		t.Fatalf("import: %v, %v", added, err)
	}
	books, err := s.Books(ctx)
	if err != nil || len(books) != 1 || books[0].Format != "txt" {
		t.Fatalf("books: %v, %v", books, err)
	}
	hits, err := s.Search(ctx, "深入")
	if err != nil || len(hits) != 1 || hits[0].Index() != 2 {
		t.Fatalf("text search: %v, %v", hits, err)
	}
	if err := os.WriteFile(path, []byte{0xff, 0xfe}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, path); err == nil {
		t.Fatal("accepted invalid text")
	}
}

func TestImportMobi(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)
	path := filepath.Join(t.TempDir(), "小说.mobi")
	if err := os.WriteFile(path, testutil.MOBI(), 0600); err != nil {
		t.Fatal(err)
	}
	if added, err := lib.Import(ctx, path); err != nil || !added {
		t.Fatalf("import: %v, %v", added, err)
	}
	books, err := s.Books(ctx)
	if err != nil || len(books) != 1 {
		t.Fatalf("books: %v, %v", books, err)
	}
	book := books[0]
	if book.Format != "mobi" || book.Title != "MOBI 样书" || book.Author != "作者甲" || book.Cover == "" {
		t.Fatalf("book: %+v", book)
	}
	cover, err := lib.Cover(ctx, book.ID)
	if err != nil || len(cover) == 0 {
		t.Fatalf("cover: %v", err)
	}
	hits, err := s.Search(ctx, "第二章的文字")
	if err != nil || len(hits) != 1 || hits[0].Index() != 1 {
		t.Fatalf("mobi search: %v, %v", hits, err)
	}
}

func TestOpenBookConfinedToLibrary(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	outside := filepath.Join(t.TempDir(), "secret.pdf")
	if err := os.WriteFile(outside, testutil.PDF(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.pdf")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, path := range []string{outside, "../secret.pdf", "link.pdf"} {
		book := core.Book{ID: path, Hash: path, Path: path}
		if _, err := storage.AddBook(ctx, book); err != nil {
			t.Fatal(err)
		}
		if _, file, err := New(root, storage).OpenBook(ctx, book.ID); err == nil {
			file.Close()
			t.Errorf("escaped library: %s", path)
		}
	}
}

func TestImportRejectsUnsupportedAndEmpty(t *testing.T) {
	root := t.TempDir()
	lib := New(root, nil)
	for _, name := range []string{"empty.pdf", "book.exe"} {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := lib.Import(context.Background(), path); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestImportCBZ(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("01.png")
	w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
	w, _ = zw.Create("02.png")
	w.Write([]byte("\x89PNG\r\n\x1a\nfake2"))
	zw.Close()
	path := filepath.Join(t.TempDir(), "漫画.cbz")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if added, err := lib.Import(ctx, path); err != nil || !added {
		t.Fatalf("import: %v, %v", added, err)
	}
	books, _ := s.Books(ctx)
	if len(books) != 1 || books[0].Format != "cbz" || books[0].Cover == "" {
		t.Fatalf("book: %+v", books)
	}
	_, file, err := lib.OpenBook(ctx, books[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
}

func TestImportCBR(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)
	path := filepath.Join(t.TempDir(), "漫画.cbr")
	if err := os.WriteFile(path, testutil.CBR(), 0600); err != nil {
		t.Fatal(err)
	}
	if added, err := lib.Import(ctx, path); err != nil || !added {
		t.Fatalf("import: %v, %v", added, err)
	}
	books, _ := s.Books(ctx)
	if len(books) != 1 || books[0].Format != "cbr" || books[0].Cover == "" {
		t.Fatalf("book: %+v", books)
	}
}

func TestImportURL(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("开场白。\n\n第一章 启程\n远程正文。"))
	}))
	defer server.Close()
	added, err := lib.ImportURL(ctx, server.URL+"/remote/书.txt")
	if err != nil || !added {
		t.Fatalf("import url: %v %v", added, err)
	}
	books, _ := s.Books(ctx)
	if len(books) != 1 || books[0].Format != "txt" || books[0].Title != "书" {
		t.Fatalf("book: %+v", books)
	}
	if _, err := lib.ImportURL(ctx, server.URL+"/no-extension"); err == nil {
		t.Fatal("accepted URL without format hint")
	}
}

func TestImportFB2(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)
	src := filepath.Join(root, "book.fb2")
	data := `<?xml version="1.0"?><FictionBook><description><title-info><book-title>FB2 书</book-title></title-info></description><body><section><title><p>节一</p></title><p>正文段落。</p></section></body></FictionBook>`
	if err := os.WriteFile(src, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	added, err := lib.Import(ctx, src)
	if err != nil || !added {
		t.Fatalf("import: %v %v", added, err)
	}
	books, _ := s.Books(ctx)
	if len(books) != 1 || books[0].Format != "fb2" || books[0].Title != "FB2 书" {
		t.Fatalf("book: %+v", books)
	}
}
