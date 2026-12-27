package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"emberquire/internal/library"
	"emberquire/internal/render"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// makeSimpleEPUB builds a minimal single-chapter EPUB with extra manifest
// items/files for focused media tests. extras maps manifest paths under OPS/.
func makeSimpleEPUB(t *testing.T, body, manifestExtra string, files map[string][]byte) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="id">urn:uuid:simple-media-test</dc:identifier>
    <dc:title>简单媒体书</dc:title>
    <dc:language>zh-CN</dc:language>
  </metadata>
  <manifest>
    <item id="ch" href="ch.xhtml" media-type="application/xhtml+xml"/>
    ` + manifestExtra + `
  </manifest>
  <spine><itemref idref="ch"/></spine>
</package>`
	chapter := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><body>` + body + `</body></html>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	write("mimetype", []byte("application/epub+zip"))
	write("META-INF/container.xml", []byte(`<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	write("OPS/content.opf", []byte(opf))
	write("OPS/ch.xhtml", []byte(chapter))
	for name, data := range files {
		write("OPS/"+name, data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func openStage7AppAt(t *testing.T, data []byte, pageIdx int) (*App, *render.Session, *library.Library, *store.Store) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, storage)
	source := filepath.Join(t.TempDir(), "book.epub")
	if err := os.WriteFile(source, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, source); err != nil {
		t.Fatal(err)
	}
	books, err := storage.Books(ctx)
	if err != nil || len(books) == 0 {
		t.Fatalf("books: %v %v", books, err)
	}
	session, err := render.Open(ctx, lib, storage, books[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if pageIdx > 0 {
		if err := session.Move(ctx, pageIdx); err != nil {
			t.Fatal(err)
		}
	}
	session.SetReaderAppearance("light", "", false)
	page, err := session.NativePage(pageIdx)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		storage: storage, library: lib, books: books, ctx: ctx,
		reader: session, theme: "light", font: "serif", scale: 1, fontSize: 18,
		columns: 1, leading: 1.85, status: "阅读视图已加载",
	}
	app.setNativePage(page)
	t.Cleanup(func() {
		app.stopReadAloud()
		app.stopAllMedia()
		_ = session.Close()
		_ = storage.Close()
	})
	return app, session, lib, storage
}

type fakeAudioPlayer struct {
	duration    time.Duration
	pos         time.Duration
	playing     bool
	playCalls   int
	pauseCalls  int
	closeCalls  int
	seeks       []time.Duration
	openedPath  string
	openedMedia string
}

func (p *fakeAudioPlayer) Play() {
	p.playing = true
	p.playCalls++
}
func (p *fakeAudioPlayer) Pause() {
	p.playing = false
	p.pauseCalls++
}
func (p *fakeAudioPlayer) Seek(d time.Duration) {
	if d < 0 {
		d = 0
	}
	p.pos = d
	p.seeks = append(p.seeks, d)
}
func (p *fakeAudioPlayer) Position() time.Duration { return p.pos }
func (p *fakeAudioPlayer) Duration() time.Duration { return p.duration }
func (p *fakeAudioPlayer) Playing() bool           { return p.playing }
func (p *fakeAudioPlayer) Close() error {
	p.closeCalls++
	p.playing = false
	return nil
}

type fakeAudioBackend struct {
	opens    []string
	medias   []string
	players  []*fakeAudioPlayer
	duration time.Duration
	openErr  error
}

func (b *fakeAudioBackend) Open(path, mediaType string) (audioPlayer, error) {
	if b.openErr != nil {
		return nil, b.openErr
	}
	d := b.duration
	if d <= 0 {
		d = 2 * time.Second
	}
	p := &fakeAudioPlayer{duration: d, openedPath: path, openedMedia: mediaType}
	b.opens = append(b.opens, path)
	b.medias = append(b.medias, mediaType)
	b.players = append(b.players, p)
	return p, nil
}

func (b *fakeAudioBackend) last() *fakeAudioPlayer {
	if len(b.players) == 0 {
		return nil
	}
	return b.players[len(b.players)-1]
}

type fakeVideoHandle struct {
	ready        bool
	playing      bool
	paused       bool
	closed       bool
	duration     time.Duration
	pos          time.Duration
	playCalls    int
	pauseCalls   int
	closeCalls   int
	elementCalls int
	err          error
}

func (v *fakeVideoHandle) Element(w, h float32) ui.Element {
	v.elementCalls++
	return ui.Box().Style(s.Width(w), s.Height(h)).Label("视频画面")
}
func (v *fakeVideoHandle) Play() {
	v.playing = true
	v.playCalls++
}
func (v *fakeVideoHandle) Pause() {
	v.playing = false
	v.paused = true
	v.pauseCalls++
}
func (v *fakeVideoHandle) Seek(d time.Duration) {
	v.pos = d
}
func (v *fakeVideoHandle) Position() time.Duration { return v.pos }
func (v *fakeVideoHandle) Duration() time.Duration { return v.duration }
func (v *fakeVideoHandle) Playing() bool           { return v.playing }
func (v *fakeVideoHandle) Ended() bool             { return false }
func (v *fakeVideoHandle) Ready() bool             { return v.ready }
func (v *fakeVideoHandle) Err() error              { return v.err }
func (v *fakeVideoHandle) Close() {
	v.closed = true
	v.playing = false
	v.closeCalls++
}

type fakeVideoOpener struct {
	calls int
	last  *fakeVideoHandle
	paths []string
	err   error
}

func (f *fakeVideoOpener) open(path string) (videoHandle, error) {
	f.calls++
	f.paths = append(f.paths, path)
	if f.err != nil {
		return nil, f.err
	}
	h := &fakeVideoHandle{ready: true, duration: 2 * time.Second}
	f.last = h
	return h, nil
}

func findMediaStateTitle(app *App, title string) *mediaBlockState {
	for _, st := range app.mediaStates {
		if st.title == title {
			return st
		}
	}
	return nil
}

func clickAccessInfo(tt *ui.Tester, info ui.AccessInfo) {
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
}

func decodeZipEntry(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	t.Fatalf("missing zip entry %s", name)
	return nil
}

var _ = strings.Contains
var _ = testutil.CoverPNG
