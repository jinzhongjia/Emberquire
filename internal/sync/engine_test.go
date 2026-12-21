package sync

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/store"
)

// fakeServer mimics the worker's push/pull semantics in memory so the engine
// can be tested end to end without a D1 instance.
type fakeServer struct {
	seq      int64
	seen     map[string]bool
	ops      []SeqWireOp
	entities map[string]WireOp
	server   *httptest.Server
}

func newFakeServer(t *testing.T) *fakeServer {
	f := &fakeServer{seen: map[string]bool{}, entities: map[string]WireOp{}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/sync/push":
			var body struct {
				DeviceID string   `json:"device_id"`
				Ops      []WireOp `json:"ops"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			cursor := f.seq
			var conflicts []WireOp
			accepted := 0
			for _, op := range body.Ops {
				if f.seen[op.OpID] {
					continue
				}
				f.seen[op.OpID] = true
				f.seq++
				f.ops = append(f.ops, SeqWireOp{WireOp: op, Seq: f.seq})
				key := op.Entity + "/" + op.EntityID
				if cur, ok := f.entities[key]; !ok || op.HLC > cur.HLC {
					f.entities[key] = op
				} else {
					conflicts = append(conflicts, f.entities[key])
				}
				accepted++
			}
			json.NewEncoder(w).Encode(map[string]any{
				"cursor": cursor, "next_seq": f.seq, "accepted": accepted, "conflicts": conflicts,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/sync/pull":
			since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
			var out []SeqWireOp
			for _, op := range f.ops {
				if op.Seq > since {
					out = append(out, op)
				}
			}
			next := since
			if len(out) > 0 {
				next = out[len(out)-1].Seq
			}
			json.NewEncoder(w).Encode(map[string]any{"ops": out, "next_seq": next, "has_more": false})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func openStore(t *testing.T, dir string) *store.Store {
	s, err := store.Open(context.Background(), filepath.Join(dir, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func engine(t *testing.T, s *store.Store, base string, key *Key) *Engine {
	device, err := s.DeviceID(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return NewEngine(s, &Client{BaseURL: base}, key, device)
}

func TestTwoDevicesConverge(t *testing.T) {
	ctx := context.Background()
	server := newFakeServer(t)

	storeA := openStore(t, t.TempDir())
	storeB := openStore(t, t.TempDir())
	engA := engine(t, storeA, server.server.URL, nil)
	engB := engine(t, storeB, server.server.URL, nil)

	book := core.Book{
		ID: "01BOOKA0000000000000000A", Hash: "hash-a", Format: "epub",
		Path: "books/ha/hash-a.epub", Size: 100, Title: "书A", Author: "作者",
		AddedAt: time.Now().UTC(),
	}
	if added, err := storeA.AddBook(ctx, book); err != nil || !added {
		t.Fatalf("add: %v %v", added, err)
	}
	if err := storeA.SaveProgress(ctx, book.ID, core.Locator{Kind: "epub", Href: "c2.xhtml", SpineIndex: 1, CFI: "epubcfi(/6/2!/4/2/1:3)", Percent: 0.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.AddBookmark(ctx, book.ID, core.Locator{Kind: "epub", SpineIndex: 1, CFI: "epubcfi(/6/2!/4/2/1:3)", Percent: 0.5}, "标记"); err != nil {
		t.Fatal(err)
	}
	if err := storeA.SetSyncedSetting(ctx, "reader.theme", "dark"); err != nil {
		t.Fatal(err)
	}
	if err := engA.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := engB.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	got, err := storeB.Book(ctx, book.ID)
	if err != nil || got.Title != "书A" || got.Author != "作者" || got.Format != "epub" {
		t.Fatalf("book on B: %+v %v", got, err)
	}
	if got.Path != "" {
		t.Fatalf("remote book should be cloud-only, got path %q", got.Path)
	}
	loc, err := storeB.Progress(ctx, book.ID)
	if err != nil || loc.SpineIndex != 1 || loc.Percent != 0.5 || loc.CFI != "epubcfi(/6/2!/4/2/1:3)" {
		t.Fatalf("progress on B: %+v %v", loc, err)
	}
	marks, err := storeB.Bookmarks(ctx, book.ID)
	if err != nil || len(marks) != 1 || marks[0].Label != "标记" || marks[0].Locator.CFI != "epubcfi(/6/2!/4/2/1:3)" {
		t.Fatalf("bookmarks on B: %+v %v", marks, err)
	}
	theme, err := storeB.Setting(ctx, "reader.theme")
	if err != nil || theme != "dark" {
		t.Fatalf("setting on B: %q %v", theme, err)
	}

	// A writes earlier progress (smaller HLC), B writes later (bigger HLC).
	// Both push; LWW makes every device converge to B's value.
	if err := storeA.SaveProgress(ctx, book.ID, core.Locator{Kind: "epub", SpineIndex: 2, CFI: "epubcfi(/6/6!/4/2/1:1)", Percent: 0.2}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond) // keep HLC physical clocks ordered
	if err := storeB.SaveProgress(ctx, book.ID, core.Locator{Kind: "epub", Href: "c9.xhtml", SpineIndex: 9, CFI: "epubcfi(/6/20!/4/2/1:7)", Percent: 0.9}); err != nil {
		t.Fatal(err)
	}
	if err := engB.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := engA.Sync(ctx); err != nil { // push conflicts; pull applies the winner
		t.Fatal(err)
	}
	if err := engB.Sync(ctx); err != nil { // pull A's losing op, keep local
		t.Fatal(err)
	}
	loc, err = storeA.Progress(ctx, book.ID)
	if err != nil || loc.SpineIndex != 9 || loc.CFI != "epubcfi(/6/20!/4/2/1:7)" {
		t.Fatalf("converged progress on A: %+v %v", loc, err)
	}
	loc, err = storeB.Progress(ctx, book.ID)
	if err != nil || loc.SpineIndex != 9 || loc.CFI != "epubcfi(/6/20!/4/2/1:7)" {
		t.Fatalf("progress stays on B: %+v %v", loc, err)
	}
	marksA, err := storeA.Bookmarks(ctx, book.ID)
	if err != nil || len(marksA) != 1 || marksA[0].Locator.CFI != "epubcfi(/6/2!/4/2/1:3)" {
		t.Fatalf("bookmark CFI preserved on A: %+v %v", marksA, err)
	}
}

func TestEncryptedSyncRoundTrip(t *testing.T) {
	ctx := context.Background()
	server := newFakeServer(t)
	master := []byte("0123456789abcdef0123456789abcdef")
	key, err := NewKey(master)
	if err != nil {
		t.Fatal(err)
	}
	storeA := openStore(t, t.TempDir())
	storeB := openStore(t, t.TempDir())
	engA := engine(t, storeA, server.server.URL, key)
	engB := engine(t, storeB, server.server.URL, key)

	book := core.Book{
		ID: "01BOOKC0000000000000000C", Hash: "hash-c", Format: "txt",
		Path: "x", Size: 1, Title: "密文书", AddedAt: time.Now().UTC(),
	}
	if _, err := storeA.AddBook(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := storeA.SaveProgress(ctx, book.ID, core.Locator{Kind: "txt", SpineIndex: 0, CFI: "epubcfi(/6/2!/4/2/1:4)", Percent: 0.1}); err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.AddBookmark(ctx, book.ID, core.Locator{Kind: "txt", SpineIndex: 0, CFI: "epubcfi(/6/2!/4/2/1:4)", Percent: 0.1}, "加密书签"); err != nil {
		t.Fatal(err)
	}
	if err := engA.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	// Server only ever saw ciphertext; CFI payloads are encrypted too.
	sawProgressCFI := false
	for _, op := range server.ops {
		if len(op.Payload.C) == 0 || op.Payload.N == "" {
			t.Fatal("plaintext payload leaked to server")
		}
		sealed, derr := base64.StdEncoding.DecodeString(op.Payload.C)
		if derr != nil {
			t.Fatalf("invalid base64 ciphertext: %v", derr)
		}
		if strings.Contains(op.Payload.C, "epubcfi") || strings.Contains(string(sealed), "epubcfi") {
			t.Fatal("CFI leaked to server in plaintext")
		}
		if op.Entity == "progress" || op.Entity == "bookmark" {
			sawProgressCFI = true
		}
	}
	if !sawProgressCFI {
		t.Fatal("expected encrypted progress/bookmark ops")
	}
	if err := engB.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := storeB.Book(ctx, book.ID)
	if err != nil || got.Title != "密文书" {
		t.Fatalf("encrypted book on B: %+v %v", got, err)
	}
	loc, err := storeB.Progress(ctx, book.ID)
	if err != nil || loc.CFI != "epubcfi(/6/2!/4/2/1:4)" {
		t.Fatalf("decrypted progress with CFI on B: %+v %v", loc, err)
	}
	marks, err := storeB.Bookmarks(ctx, book.ID)
	if err != nil || len(marks) != 1 || marks[0].Locator.CFI != "epubcfi(/6/2!/4/2/1:4)" {
		t.Fatalf("decrypted bookmark with CFI on B: %+v %v", marks, err)
	}
}

func TestKeyWrapUnwrap(t *testing.T) {
	kek := DeriveKEK([]byte("passphrase"), []byte("salt-salt-salt"))
	master := []byte("0123456789abcdef0123456789abcdef")
	env, err := WrapKey(kek, master)
	if err != nil {
		t.Fatal(err)
	}
	got, err := UnwrapKey(kek, env)
	if err != nil || string(got) != string(master) {
		t.Fatalf("unwrap: %v", err)
	}
	wrong := DeriveKEK([]byte("wrong"), []byte("salt-salt-salt"))
	if _, err := UnwrapKey(wrong, env); err == nil {
		t.Fatal("unwrapped with wrong passphrase")
	}
}

func TestHLCClock(t *testing.T) {
	c := NewClock("dev")
	a := c.Now()
	b := c.Now()
	if !(a.Physical < b.Physical || (a.Physical == b.Physical && a.Logical < b.Logical)) {
		t.Fatalf("not monotonic: %+v %+v", a, b)
	}
	c.Observe(HLC{Physical: a.Physical + 100000, Logical: 5})
	next := c.Now()
	if !(next.Physical > a.Physical+100000 || (next.Physical == a.Physical+100000 && next.Logical > 5)) {
		t.Fatalf("observe not absorbed: %+v", next)
	}
}

func TestKeyEnvelopeEncoding(t *testing.T) {
	master, err := GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	salt := []byte("0123456789abcdef")
	env, err := WrapKey(DeriveKEK([]byte("口令"), salt), master)
	if err != nil {
		t.Fatal(err)
	}
	back, err := UnmarshalEnvelope(MarshalEnvelope(env))
	if err != nil {
		t.Fatal(err)
	}
	got, err := UnwrapKey(DeriveKEK([]byte("口令"), salt), back)
	if err != nil || string(got) != string(master) {
		t.Fatalf("unwrap: %v", err)
	}
	if KeyCheck(master) == "" {
		t.Fatal("empty check")
	}
	if _, err := UnwrapKey(DeriveKEK([]byte("错"), salt), back); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
}

func TestOpenSeqSkipsUndecryptableOps(t *testing.T) {
	ctx := context.Background()
	key, _ := NewKey([]byte("0123456789abcdef0123456789abcdef"))
	storeA := openStore(t, t.TempDir())
	eng := engine(t, storeA, "https://sync.example.com/v1", key)
	valid, err := key.Seal([]byte("op-good"), []byte(`{"id":"b1"}`))
	if err != nil {
		t.Fatal(err)
	}
	ops := []SeqWireOp{
		{Seq: 1, WireOp: WireOp{OpID: "op-bad", Entity: "book", EntityID: "b1", Kind: "upsert", Payload: Envelope{V: 1, N: "!!!", C: "!!!"}}},
		{Seq: 2, WireOp: WireOp{OpID: "op-good", Entity: "book", EntityID: "b1", Kind: "upsert", Payload: valid}},
	}
	out := eng.openSeq(ctx, ops)
	if len(out) != 1 || out[0].OpID != "op-good" || out[0].Seq != 2 {
		t.Fatalf("openSeq: %+v", out)
	}
}
