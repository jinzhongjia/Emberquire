package ui

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"emberquire/internal/library"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
)

func findMenuItemRef(snapshot, label string) string {
	for _, line := range strings.Split(snapshot, "\n") {
		if !strings.Contains(line, "[menuItem]") {
			continue
		}
		if !strings.Contains(line, `"`+label+`"`) {
			continue
		}
		for _, field := range strings.Fields(line) {
			if strings.HasPrefix(field, "@e") {
				return field
			}
		}
	}
	return ""
}

// TestDesktopMultimediaAccessibility opens the stage 7 fixture in the real
// desktop window, screenshots MathML, audio/video controls, read-aloud
// highlighting and the book-info accessibility sections.
func TestDesktopMultimediaAccessibility(t *testing.T) {
	if os.Getenv("EMBERQUIRE_E2E") != "1" {
		t.Skip("set EMBERQUIRE_E2E=1 in a desktop session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	root, err := os.MkdirTemp("", "eq-multimedia-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	artifacts := os.Getenv("EMBERQUIRE_E2E_ARTIFACTS")
	if artifacts == "" {
		artifacts = root
	}
	if err := os.MkdirAll(artifacts, 0700); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(root, "reader")
	automation := filepath.Join(root, "automation")
	buildEnv := append(os.Environ(), "CGO_ENABLED=0")
	for _, build := range []struct{ target, source string }{
		{binary, "../cmd/reader"},
		{automation, "github.com/egoist/mygo/plugins/automation/cmd/mygo-automation"},
	} {
		cmd := exec.CommandContext(ctx, "go", "build", "-tags", "e2e", "-o", build.target, build.source)
		cmd.Env = buildEnv
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, output)
		}
	}
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, storage)
	source := filepath.Join(root, "multimedia.epub")
	if err := os.WriteFile(source, testutil.MultimediaEPUB(t), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, source); err != nil {
		t.Fatal(err)
	}
	books, err := storage.Books(ctx)
	if err != nil || len(books) == 0 {
		t.Fatalf("books: %v %v", books, err)
	}
	bookID := books[0].ID
	if err := storage.SetSetting(ctx, "ui.language", "zh-Hans"); err != nil {
		t.Fatal(err)
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "app.sock")
	session := fmt.Sprintf("emberquire-stage7-%d", os.Getpid())
	run := func(args ...string) string {
		t.Helper()
		if args[0] == "wait" || args[0] == "press" {
			args = append(args, "--timeout", "30s")
		}
		args = append(args, "--session", session)
		output, err := exec.CommandContext(ctx, automation, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("automation %v: %v\n%s", args, err, output)
		}
		return string(output)
	}
	pressKey := func(key string) string {
		return run("press", "key="+key, "--settle")
	}
	command := exec.CommandContext(ctx, binary, "-data-dir", root)
	command.Env = append(os.Environ(), "MYGO_AUTOMATION="+socket, "EMBERQUIRE_E2E_ARTIFACTS="+artifacts)
	log, err := os.Create(filepath.Join(root, "app.log"))
	if err != nil {
		t.Fatal(err)
	}
	command.Stdout, command.Stderr = log, log
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			command.Process.Kill()
			command.Wait()
			log.Close()
		}
	}
	t.Cleanup(stop)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		conn, err := net.DialTimeout("unix", socket, 50*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("app did not expose automation socket")
		case <-ticker.C:
		}
	}
	run("open", "--socket", socket)
	run("wait", "--text", "Emberquire")
	run("wait", "key=open-"+bookID)
	pressKey("open-" + bookID)
	run("wait", "--text", "阅读视图已加载")
	run("wait", "--text", "第一章 公式与图文")
	mathSnap := run("snapshot", "--full")
	if !strings.Contains(mathSnap, "行内公式") || !strings.Contains(mathSnap, "正弦波形示意图") {
		t.Fatalf("math page snapshot missing content: %s", mathSnap)
	}
	run("screenshot", filepath.Join(artifacts, "stage7-math.png"))

	pressKey("next")
	run("wait", "--text", "第二章 音频与视频")
	mediaSnap := run("snapshot", "--full")
	for _, want := range []string{"示例音频", "示例视频", "不支持的音频格式", "此媒体格式暂不支持内置播放。"} {
		if !strings.Contains(mediaSnap, want) {
			t.Fatalf("media page snapshot missing %q: %s", want, mediaSnap)
		}
	}
	run("screenshot", filepath.Join(artifacts, "stage7-media.png"))

	// Start read-aloud from the reader More menu.
	pressKey("reader-more")
	menuSnap := run("snapshot", "--full")
	readRef := findMenuItemRef(menuSnap, "朗读")
	if readRef == "" {
		t.Fatalf("read-aloud menu item not found in snapshot: %s", menuSnap)
	}
	run("press", readRef, "--settle")
	run("wait", "--text", "退出朗读")
	time.Sleep(150 * time.Millisecond)
	readSnap := run("snapshot", "--full")
	if !strings.Contains(readSnap, "朗读 ") {
		t.Fatalf("read-aloud bar missing: %s", readSnap)
	}
	run("screenshot", filepath.Join(artifacts, "stage7-readaloud.png"))
	pressKey("readaloud-close")

	// Book info dialog with accessibility groups.
	pressKey("reader-more")
	menuSnap = run("snapshot", "--full")
	infoRef := findMenuItemRef(menuSnap, "书籍信息…")
	if infoRef == "" {
		t.Fatalf("book info menu item not found in snapshot: %s", menuSnap)
	}
	run("press", infoRef, "--settle")
	run("wait", "--text", "无障碍信息")
	infoSnap := run("snapshot", "--full")
	for _, want := range []string{"书籍信息", "无障碍信息", "替代文本", "危险提示", "EPUB 无障碍 1.1"} {
		if !strings.Contains(infoSnap, want) {
			t.Fatalf("book info snapshot missing %q: %s", want, infoSnap)
		}
	}
	run("screenshot", filepath.Join(artifacts, "stage7-bookinfo.png"))
	pressKey("bookinfo-close")
	pressKey("back")
	run("wait", "--text", "已返回书架")
	run("close")
	stop()
}
