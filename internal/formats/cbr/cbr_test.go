package cbr

import (
	"bytes"
	"image/png"
	"testing"

	"emberquire/internal/testutil"
)

func TestOpen(t *testing.T) {
	data := testutil.CBR()
	doc, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Pages() != 2 {
		t.Fatalf("pages: %d", doc.Pages())
	}
	r := bytes.NewReader(data)
	page, media, err := doc.Page(r, 0)
	if err != nil || media != "image/png" {
		t.Fatalf("page: %q %v", media, err)
	}
	if _, err := png.Decode(bytes.NewReader(page[:len(page)-1])); err != nil {
		t.Fatalf("page not a png: %v", err)
	}
	cover, media, err := doc.Cover(r)
	if err != nil || media != "image/png" || !bytes.Equal(cover, page) {
		t.Fatal("cover")
	}
	if got := doc.Title("fallback"); got != "fallback" {
		t.Fatalf("title: %q", got)
	}
}

func TestRejectsNonCBR(t *testing.T) {
	if _, err := Open(bytes.NewReader([]byte("not a rar")), 9); err == nil {
		t.Fatal("accepted garbage")
	}
}
