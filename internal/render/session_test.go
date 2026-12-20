package render

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"emberquire/internal/library"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
)

func imported(t *testing.T, ext string, data []byte) (*library.Library, *store.Store, string) {
	t.Helper()
	root := t.TempDir()
	storage, err := store.Open(context.Background(), filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { storage.Close() })
	lib := library.New(root, storage)
	source := filepath.Join(t.TempDir(), "book."+ext)
	if err := os.WriteFile(source, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	books, err := storage.Books(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return lib, storage, books[0].ID
}

func TestEPUBSessionResourcesAndProgress(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", testutil.EPUB(t))
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Count != 2 || session.Position() != 0 {
		t.Fatalf("unexpected session: %+v", session)
	}
	request := httptest.NewRequest("GET", session.URL(0), nil)
	response := httptest.NewRecorder()
	session.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("response: %d %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if !strings.Contains(body, "本地优先") || strings.Contains(body, "window.pwned") || strings.Contains(body, "example.invalid") || strings.Contains(body, "onerror") {
		t.Fatalf("unsafe chapter: %s", body)
	}
	if response.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing CSP")
	}
	if err := session.Move(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := session.Move(ctx, 2); err == nil {
		t.Fatal("navigated outside publication")
	}
	session.Close()
	session, err = Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Position() != 1 {
		t.Fatalf("restored chapter: %d", session.Position())
	}
}

func TestSessionRejectsUnscopedRequests(t *testing.T) {
	lib, storage, id := imported(t, "epub", testutil.EPUB(t))
	session, err := Open(context.Background(), lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, target := range []string{"book://wrong/OPS/first.xhtml", session.URL(0) + "/../../book.opf", "book://" + session.Token + "/META-INF/container.xml"} {
		response := httptest.NewRecorder()
		session.ServeHTTP(response, httptest.NewRequest("GET", target, nil))
		if response.Code == 200 {
			t.Errorf("served %s", target)
		}
	}
	response := httptest.NewRecorder()
	session.ServeHTTP(response, httptest.NewRequest("POST", session.URL(0), strings.NewReader("data")))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method status: %d", response.Code)
	}
	session.Close()
	response = httptest.NewRecorder()
	session.ServeHTTP(response, httptest.NewRequest("GET", session.URL(0), nil))
	if response.Code != http.StatusGone {
		t.Fatalf("closed status: %d", response.Code)
	}
}

func TestTextSession(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "txt", testutil.TXT())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Count != 3 || len(session.TOC) != 3 || session.TOC[1].Label != "第一章 启程" {
		t.Fatalf("session: %+v", session)
	}
	response := httptest.NewRecorder()
	session.ServeHTTP(response, httptest.NewRequest("GET", session.URL(1), nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "正文第一章") {
		t.Fatalf("section: %d %s", response.Code, response.Body.String())
	}
	if err := session.Move(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if loc := session.Locator(); loc.Kind != "txt" || loc.SpineIndex != 2 {
		t.Fatalf("locator: %+v", loc)
	}
	session.Close()
	session, err = Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Position() != 2 {
		t.Fatalf("restored section: %d", session.Position())
	}
}

func TestMobiSession(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "mobi", testutil.MOBI())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Count != 2 || len(session.TOC) != 2 || session.TOC[0].Label != "第一章 启程" {
		t.Fatalf("session: %+v", session)
	}
	response := httptest.NewRecorder()
	session.ServeHTTP(response, httptest.NewRequest("GET", session.URL(0), nil))
	body := response.Body.String()
	if response.Code != 200 || !strings.Contains(body, "MOBI 正文") {
		t.Fatalf("section: %d %s", response.Code, body)
	}
	if strings.Contains(body, "mobi-image:") || !strings.Contains(body, "book://"+session.Token+"/image/1") {
		t.Fatalf("image not rewritten: %s", body)
	}
	image := httptest.NewRecorder()
	session.ServeHTTP(image, httptest.NewRequest("GET", "book://"+session.Token+"/image/1", nil))
	if image.Code != 200 || image.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("image: %d %s", image.Code, image.Header())
	}
	response = httptest.NewRecorder()
	session.ServeHTTP(response, httptest.NewRequest("GET", session.URL(1), nil))
	if strings.Contains(response.Body.String(), "bad()") {
		t.Fatalf("script survived sanitize: %s", response.Body.String())
	}
	if err := session.Move(ctx, 1); err != nil {
		t.Fatal(err)
	}
	session.Close()
	session, err = Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Position() != 1 {
		t.Fatalf("restored section: %d", session.Position())
	}
}

func TestPDFSession(t *testing.T) {
	lib, storage, id := imported(t, "pdf", testutil.PDF())
	session, err := Open(context.Background(), lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Count != 2 {
		t.Fatalf("page count: %d", session.Count)
	}
	response := httptest.NewRecorder()
	session.ServeHTTP(response, httptest.NewRequest("GET", "book://"+session.Token+"/page/1.png", nil))
	if response.Code != 200 || response.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("PDF image: %d %s", response.Code, response.Header())
	}
	if _, err := io.Copy(io.Discard, response.Result().Body); err != nil {
		t.Fatal(err)
	}
}

func TestCBRSession(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "cbr", testutil.CBR())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.Count != 2 || session.Position() != 0 {
		t.Fatalf("session: %+v", session)
	}
	response := httptest.NewRecorder()
	session.ServeHTTP(response, httptest.NewRequest("GET", session.URL(0), nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "第 1 页") {
		t.Fatalf("wrapper: %d %s", response.Code, response.Body.String())
	}
	image := httptest.NewRecorder()
	session.ServeHTTP(image, httptest.NewRequest("GET", session.URL(0)+"/img", nil))
	if image.Code != 200 || image.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("image: %d %s", image.Code, image.Header())
	}
	if !bytes.HasPrefix(image.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatal("image bytes not png")
	}
	if err := session.Move(ctx, 1); err != nil {
		t.Fatal(err)
	}
}

func TestSessionBanksReadingTime(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "txt", testutil.TXT())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	session.timedAt = time.Now().Add(-90 * time.Second)
	if err := session.Move(ctx, 1); err != nil {
		t.Fatal(err)
	}
	session.timedAt = time.Now().Add(-30 * time.Second)
	session.Close()
	total, err := storage.ReadingTotal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if total < 115 {
		t.Fatalf("reading time: %d", total)
	}
	stats, err := storage.ReadingStats(ctx)
	if err != nil || len(stats) != 1 || stats[0].BookID != id {
		t.Fatalf("stats: %+v %v", stats, err)
	}
}

func TestPDFSessionOutlines(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "pdf", testutil.PDFOutline())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if len(session.TOC) != 1 || session.TOC[0].Label != "Chapter Two" || session.TOC[0].Index != 1 {
		t.Fatalf("toc: %+v", session.TOC)
	}
}
