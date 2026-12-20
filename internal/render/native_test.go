package render

import (
	"context"
	"strings"
	"testing"

	"emberquire/internal/testutil"
)

func TestNativePageTextAndEPUB(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "txt", testutil.TXT())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(1)
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "第一章 启程" || len(page.Blocks) == 0 {
		t.Fatalf("txt native page: %+v", page)
	}
	if page.Blocks[0].Kind != "heading" || page.Blocks[0].Text != "第一章 启程" {
		t.Fatalf("txt blocks: %+v", page.Blocks)
	}
	if !strings.Contains(page.Blocks[1].Text, "正文第一章") {
		t.Fatalf("txt body: %+v", page.Blocks)
	}

	lib2, storage2, id2 := imported(t, "epub", testutil.EPUB(t))
	epubSession, err := Open(ctx, lib2, storage2, id2)
	if err != nil {
		t.Fatal(err)
	}
	defer epubSession.Close()
	epubPage, err := epubSession.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	var joined strings.Builder
	for _, block := range epubPage.Blocks {
		joined.WriteString(block.Text)
		joined.WriteString("\n")
	}
	text := joined.String()
	if !strings.Contains(text, "本地优先") || strings.Contains(text, "window.pwned") || strings.Contains(text, "tracker") {
		t.Fatalf("epub native text: %s", text)
	}
	if epubPage.Blocks[0].Kind != "heading" || epubPage.Blocks[0].Level != 1 {
		t.Fatalf("epub blocks: %+v", epubPage.Blocks)
	}
}

func TestNativePageImages(t *testing.T) {
	ctx := context.Background()
	lib, storage, id := imported(t, "pdf", testutil.PDF())
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(0)
	if err != nil || page.Image == nil || page.Image.Bounds().Empty() {
		t.Fatalf("pdf native image: %+v %v", page, err)
	}

	lib2, storage2, id2 := imported(t, "cbr", testutil.CBR())
	cbrSession, err := Open(ctx, lib2, storage2, id2)
	if err != nil {
		t.Fatal(err)
	}
	defer cbrSession.Close()
	cbrPage, err := cbrSession.NativePage(1)
	if err != nil || cbrPage.Image == nil {
		t.Fatalf("cbr native image: %+v %v", cbrPage, err)
	}
}
