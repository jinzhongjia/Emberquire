package pdf

import (
	"bytes"
	"context"
	"testing"

	"emberquire/internal/testutil"
)

func TestDocumentMetadataAndRendering(t *testing.T) {
	data := testutil.PDF()
	doc, err := Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if doc.Pages != 2 || doc.Title != "Offline Reading" || doc.Author != "Test Author" {
		t.Fatalf("metadata: %+v", doc)
	}
	for index := range doc.Pages {
		image, err := doc.Render(index)
		if err != nil {
			t.Fatal(err)
		}
		if image.Bounds().Dx() > 1400 || image.Bounds().Dy() > 1800 || image.Bounds().Empty() {
			t.Fatalf("unexpected bounds: %v", image.Bounds())
		}
	}
	if _, err := doc.Render(2); err == nil {
		t.Fatal("rendered outside document")
	}
	if err := doc.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Render(0); err == nil {
		t.Fatal("rendered closed document")
	}
}

func TestOpenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	data := testutil.PDF()
	if doc, err := Open(ctx, bytes.NewReader(data), int64(len(data))); err == nil {
		doc.Close()
		t.Fatal("opened cancelled document")
	}
}
