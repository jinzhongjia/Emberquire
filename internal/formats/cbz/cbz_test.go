package cbz

import (
	"archive/zip"
	"bytes"
	"testing"
)

func fixture(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestOpen(t *testing.T) {
	png := "\x89PNG\r\n\x1a\n" + "fake-png-bytes"
	data := fixture(t, map[string]string{
		"02.png":     png + "2",
		"01.png":     png + "1",
		"info.txt":   "not an image",
		"sub/03.jpg": "jpeg",
	})
	doc, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Pages() != 3 {
		t.Fatalf("pages: %d", doc.Pages())
	}
	// sorted order
	if doc.PageName(0) != "01.png" || doc.PageName(2) != "sub/03.jpg" {
		t.Fatalf("order: %v", []string{doc.PageName(0), doc.PageName(1), doc.PageName(2)})
	}
	page, media, err := doc.Page(0)
	if err != nil || media != "image/png" || !bytes.HasSuffix(page, []byte("1")) {
		t.Fatalf("page: %v %q", media, err)
	}
	cover, media, err := doc.Cover()
	if err != nil || media != "image/png" || !bytes.Equal(cover, page) {
		t.Fatal("cover")
	}
	if got := doc.Title("fallback"); got != "fallback" {
		t.Fatalf("title: %q", got)
	}
}

func TestRejectsNonCBZ(t *testing.T) {
	if _, err := Open(bytes.NewReader([]byte("not a zip")), 9); err == nil {
		t.Fatal("accepted garbage")
	}
	empty := fixture(t, map[string]string{"readme.txt": "hi"})
	if _, err := Open(bytes.NewReader(empty), int64(len(empty))); err == nil {
		t.Fatal("accepted image-less archive")
	}
}
