package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/store"
	"emberquire/internal/sync"
	"emberquire/internal/testutil"
)

func TestDownloadCloudBook(t *testing.T) {
	ctx := context.Background()
	content := testutil.TXT()
	digest := sha256.Sum256(content)
	hash := hex.EncodeToString(digest[:])

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/books/"+hash {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/octet-stream")
		w.Write(content)
	}))
	defer server.Close()

	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)

	// Simulate the remote book entity arriving via pull.
	payload, _ := json.Marshal(core.Book{
		ID: "01REMOTEBOOK000000000000", Hash: hash, Format: "txt",
		Size: int64(len(content)), Title: "云端书", Author: "远端",
		AddedAt: time.Now().UTC(),
	})
	err = s.ApplyRemote(ctx, []store.RemoteOp{{
		Seq: 1, OpID: "01OP0000000000000000000A", DeviceID: "01DEVICE0000000000000000",
		Entity: "book", EntityID: "01REMOTEBOOK000000000000",
		HLC:  "00000000000000ff-00000001@01DEVICE0000000000000000",
		Kind: "upsert", Payload: payload,
	}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	book, err := s.Book(ctx, "01REMOTEBOOK000000000000")
	if err != nil || book.Path != "" {
		t.Fatalf("remote book: %+v %v", book, err)
	}

	client := &sync.Client{BaseURL: server.URL, Token: "t"}
	if err := lib.Download(ctx, client, book.ID); err != nil {
		t.Fatal(err)
	}
	book, err = s.Book(ctx, book.ID)
	if err != nil || book.Path == "" {
		t.Fatalf("after download: %+v %v", book, err)
	}
	_, f, err := lib.OpenBook(ctx, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestDownloadRejectsHashMismatch(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not the promised bytes"))
	}))
	defer server.Close()

	root := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := New(root, s)

	hash := strings.Repeat("ab", 32)
	payload, _ := json.Marshal(core.Book{
		ID: "01REMOTEBOOK000000000001", Hash: hash, Format: "txt",
		Size: 22, Title: "坏书", AddedAt: time.Now().UTC(),
	})
	if err := s.ApplyRemote(ctx, []store.RemoteOp{{
		Seq: 1, OpID: "01OP0000000000000000000B", DeviceID: "01DEVICE0000000000000000",
		Entity: "book", EntityID: "01REMOTEBOOK000000000001",
		HLC:  "00000000000000ff-00000001@01DEVICE0000000000000000",
		Kind: "upsert", Payload: payload,
	}}, 1); err != nil {
		t.Fatal(err)
	}
	client := &sync.Client{BaseURL: server.URL, Token: "t"}
	if err := lib.Download(ctx, client, "01REMOTEBOOK000000000001"); err == nil {
		t.Fatal("accepted corrupt download")
	}
}
