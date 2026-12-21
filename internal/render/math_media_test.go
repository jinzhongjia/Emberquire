package render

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

	"emberquire/internal/formats/epub"
	"emberquire/internal/testutil"
)

func openMultimediaSession(t *testing.T) (*Session, *epub.Publication) {
	t.Helper()
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", testutil.MultimediaEPUB(t))
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, session.epub
}

func findBlock(blocks []NativeBlock, substr string) (int, NativeBlock) {
	for i, b := range blocks {
		if strings.Contains(b.Text, substr) {
			return i, b
		}
		if b.Media != nil && strings.Contains(b.Media.Title, substr) {
			return i, b
		}
		if b.Alt != "" && strings.Contains(b.Alt, substr) {
			return i, b
		}
	}
	return -1, NativeBlock{}
}

func TestNativePageMathML(t *testing.T) {
	session, _ := openMultimediaSession(t)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	// Inline math in a paragraph keeps its linearized text as span text and
	// carries the presentation AST for 2D drawing.
	var sawInline bool
	for _, b := range page.Blocks {
		if b.Kind != "paragraph" {
			continue
		}
		for _, sp := range b.Spans {
			if sp.Math != nil && strings.Contains(sp.Text, "a≠0") {
				sawInline = true
			}
			if sp.Math != nil && sp.Text == "E = mc²" {
				sawInline = true
			}
		}
	}
	if !sawInline {
		t.Fatalf("inline MathML not extracted: %+v", page.Blocks)
	}
	idx, block := findBlock(page.Blocks, "(−b±√(b^2−4ac))/(2a)")
	if idx < 0 || block.Kind != "math" || !block.MathDisplay || block.Align != "center" || block.Math == nil {
		t.Fatalf("display math block missing or wrong: idx=%d block=%+v", idx, block)
	}
	// The display block has a centered, non-linear Math AST.
	if block.Math.Kind != "row" {
		t.Fatalf("math AST root = %+v", block.Math)
	}
	// Alttext block still parses presentation tree for 2D rendering.
	_, alt := findBlock(page.Blocks, "E = mc²")
	if alt.Kind != "paragraph" && alt.Kind != "math" {
		t.Fatalf("alttext block = %+v", alt)
	}
	// Image alt is preserved.
	_, img := findBlock(page.Blocks, "正弦波形示意图")
	if img.Kind != "image" || img.Image == nil || img.Alt != "正弦波形示意图" {
		t.Fatalf("image block = %+v", img)
	}
}

func TestNativePageAudioVideoManifestAndFallback(t *testing.T) {
	session, _ := openMultimediaSession(t)
	page, err := session.NativePage(1)
	if err != nil {
		t.Fatal(err)
	}
	var audios, videos []NativeBlock
	for _, b := range page.Blocks {
		switch b.Kind {
		case "audio":
			audios = append(audios, b)
		case "video":
			videos = append(videos, b)
		}
	}
	if len(audios) != 2 || len(videos) != 1 {
		t.Fatalf("media blocks: audios=%d videos=%d blocks=%+v", len(audios), len(videos), page.Blocks)
	}
	// First audio: only manifest resource; external remote source dropped.
	a0 := audios[0]
	if a0.Media == nil || a0.Media.Title != "示例音频" || len(a0.Media.Sources) != 1 ||
		a0.Media.Sources[0].Path != "OPS/Media/tone.wav" || a0.Media.Sources[0].MediaType != "audio/wav" ||
		a0.Media.FallbackReason != "" {
		t.Fatalf("playable audio = %+v media=%+v", a0, a0.Media)
	}
	// Video: poster decoded, manifest mp4 source selected, no autoplay flag
	// stored on the block.
	v := videos[0]
	if v.Media == nil || v.Media.Title != "示例视频" || v.Media.Poster == nil || v.Media.PosterAlt != "示例视频封面" ||
		len(v.Media.Sources) != 1 || v.Media.Sources[0].Path != "OPS/Media/clip.mp4" || v.Media.Sources[0].MediaType != "video/mp4" {
		t.Fatalf("video = %+v media=%+v", v, v.Media)
	}
	// Second audio: manifest audio/opus is not supported by MyGo's decoders;
	// fallback card keeps the path for system-player export.
	a1 := audios[1]
	if a1.Media == nil || a1.Media.Title != "不支持的音频格式" || len(a1.Media.Sources) != 0 ||
		a1.Media.FallbackReason != "unsupported-format" || a1.Media.FallbackPath != "OPS/Media/track.opus" ||
		a1.Media.FallbackMediaType != "audio/opus" {
		t.Fatalf("fallback audio = %+v media=%+v", a1, a1.Media)
	}
}

func TestMediaFileTempPermissionsCleanupAndHooks(t *testing.T) {
	session, pub := openMultimediaSession(t)
	if pub == nil {
		t.Fatal("missing publication")
	}
	path, media, err := session.MediaFile("OPS/Media/tone.wav")
	if err != nil || media != "audio/wav" {
		t.Fatalf("MediaFile = %q %q %v", path, media, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("media file mode = %o, want 0600", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("media dir mode = %o, want 0700", dirInfo.Mode().Perm())
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 4)
	_, _ = io.ReadFull(f, head)
	_ = f.Close()
	if string(head) != "RIFF" {
		t.Fatalf("media file head = %q", head)
	}
	again, _, err := session.MediaFile("OPS/Media/tone.wav")
	if err != nil || again != path {
		t.Fatalf("MediaFile second call = %q, %v", again, err)
	}
	// Unsupported manifest media can still be exported for the system player.
	opusPath, opusType, err := session.MediaFile("OPS/Media/track.opus")
	if err != nil || opusType != "audio/opus" || opusPath == "" {
		t.Fatalf("unsupported media export = %q %q %v", opusPath, opusType, err)
	}
	if _, _, err := session.MediaFile("OPS/Text/ch1.xhtml"); err == nil {
		t.Fatal("MediaFile served a chapter")
	}
	called := 0
	session.OnClose(func() { called++ })
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("close hook calls = %d", called)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("media temp file still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("media temp dir still exists: %v", err)
	}
}

func TestReadAloudTimelineMapsFragmentsAcrossChapters(t *testing.T) {
	session, _ := openMultimediaSession(t)
	timeline, err := session.ReadAloudTimeline()
	if err != nil {
		t.Fatal(err)
	}
	if len(timeline) != 2 {
		t.Fatalf("read-aloud chapters = %+v", timeline)
	}
	if timeline[0].Spine != 1 || timeline[0].ActiveClass != "-epub-media-overlay-active" || len(timeline[0].Segments) != 2 {
		t.Fatalf("chapter 0 timeline = %+v", timeline[0])
	}
	page1, err := session.NativePage(1)
	if err != nil {
		t.Fatal(err)
	}
	for i, seg := range timeline[0].Segments {
		want := -1
		for bi, b := range page1.Blocks {
			for _, a := range b.Anchors {
				if a == seg.Fragment {
					want = bi
				}
			}
		}
		if want < 0 || seg.Block != want || seg.Chapter != 1 || seg.AudioPath != "OPS/Media/tone.wav" ||
			seg.AudioMediaType != "audio/wav" {
			t.Fatalf("segment %d = %+v want block %d", i, seg, want)
		}
		if got := session.AnchorBlock(1, seg.Fragment); got != seg.Block {
			t.Fatalf("segment %d block=%d AnchorBlock=%d", i, seg.Block, got)
		}
	}
	if got := timeline[0].Segments[0]; got.ClipBegin != 0 || !got.HasClipEnd || got.ClipEnd != time.Second {
		t.Fatalf("segment clip 0 = %+v", got)
	}
	if got := timeline[0].Segments[1]; got.ClipBegin != time.Second || got.ClipEnd != 2*time.Second {
		t.Fatalf("segment clip 1 = %+v", got)
	}
	if len(timeline[1].Segments) != 1 || timeline[1].Segments[0].Chapter != 2 {
		t.Fatalf("cross-chapter segment = %+v", timeline[1])
	}
	if timeline[1].Segments[0].ClipBegin != 2*time.Second || timeline[1].Segments[0].ClipEnd != 3*time.Second {
		t.Fatalf("cross-chapter clip = %+v", timeline[1].Segments[0])
	}
	page2, _ := session.NativePage(2)
	seg := timeline[1].Segments[0]
	if seg.Block < 0 || seg.Block >= len(page2.Blocks) || !strings.Contains(page2.Blocks[seg.Block].Text, "朗读第三段") {
		t.Fatalf("cross-chapter block = %d page2=%+v", seg.Block, page2.Blocks)
	}
}

func makeSourceOrderEPUB(t *testing.T, body, manifestExtra string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	write("mimetype", "application/epub+zip")
	write("META-INF/container.xml", `<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	write("OPS/content.opf", `<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">urn:uuid:source-order</dc:identifier><dc:title>Source Order</dc:title><dc:language>zh</dc:language></metadata>
<manifest><item id="ch" href="ch.xhtml" media-type="application/xhtml+xml"/>`+manifestExtra+`</manifest>
<spine><itemref idref="ch"/></spine></package>`)
	write("OPS/ch.xhtml", `<html><body>`+body+`</body></html>`)
	for name, content := range files {
		write("OPS/"+name, content)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMediaSourceSelectionOrderAndManifestRules(t *testing.T) {
	body := `<audio title="多源音频" controls>
		<source src="https://remote.example/a.wav"/>
		<source src="opus.opus"/>
		<source src="first.wav"/>
		<source src="second.wav"/>
		<source src="not-manifest.wav"/>
	</audio>
	<video title="不支持视频"><source src="clip.webm"/></video>
	<audio title="仅外部音频"><source src="https://remote.example/b.mp3"/></audio>`
	manifest := `<item id="opus" href="opus.opus" media-type="audio/opus"/>` +
		`<item id="first" href="first.wav" media-type="audio/wav"/>` +
		`<item id="second" href="second.wav" media-type="audio/wav"/>` +
		`<item id="webm" href="clip.webm" media-type="video/webm"/>`
	files := map[string]string{
		"opus.opus": "opus", "first.wav": "riff1", "second.wav": "riff2", "clip.webm": "webm",
		"not-manifest.wav": "unlisted",
	}
	data := makeSourceOrderEPUB(t, body, manifest, files)
	ctx := context.Background()
	lib, storage, id := imported(t, "epub", data)
	session, err := Open(ctx, lib, storage, id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	var audios, videos []NativeBlock
	for _, b := range page.Blocks {
		if b.Kind == "audio" {
			audios = append(audios, b)
		}
		if b.Kind == "video" {
			videos = append(videos, b)
		}
	}
	if len(audios) != 2 || len(videos) != 1 {
		t.Fatalf("blocks = %+v", page.Blocks)
	}
	multi := audios[0].Media
	if multi == nil || len(multi.Sources) != 2 || multi.Sources[0].Path != "OPS/first.wav" || multi.Sources[1].Path != "OPS/second.wav" {
		t.Fatalf("selected sources = %+v", multi)
	}
	if multi.FallbackReason != "" {
		t.Fatalf("playable audio fallback = %q", multi.FallbackReason)
	}
	video := videos[0].Media
	if video == nil || len(video.Sources) != 0 || video.FallbackReason != "unsupported-format" ||
		video.FallbackPath != "OPS/clip.webm" || video.FallbackMediaType != "video/webm" {
		t.Fatalf("unsupported video = %+v", video)
	}
	external := audios[1].Media
	if external == nil || len(external.Sources) != 0 || external.FallbackReason != "no-resource" {
		t.Fatalf("external-only audio = %+v", external)
	}
}
