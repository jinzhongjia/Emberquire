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

func TestDesktopReader(t *testing.T) {
	if os.Getenv("EMBERQUIRE_E2E") != "1" {
		t.Skip("set EMBERQUIRE_E2E=1 in a desktop session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	root, err := os.MkdirTemp("", "eq-")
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
	for _, build := range []struct{ target, source string }{{binary, "../cmd/reader"}, {automation, "github.com/egoist/mygo/plugins/automation/cmd/mygo-automation"}} {
		if output, err := exec.CommandContext(ctx, "go", "build", "-tags", "e2e", "-o", build.target, build.source).CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, output)
		}
	}
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, storage)
	for ext, data := range map[string][]byte{"epub": testutil.EPUB(t), "pdf": testutil.PDF()} {
		source := filepath.Join(root, "fixture."+ext)
		if err := os.WriteFile(source, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := lib.Import(ctx, source); err != nil {
			t.Fatal(err)
		}
	}
	books, err := storage.Books(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.SetSetting(ctx, "ui.language", "zh-Hans"); err != nil {
		t.Fatal(err)
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "app.sock")
	session := fmt.Sprintf("emberquire-%d", os.Getpid())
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
	start := func() func() {
		t.Helper()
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
		return stop
	}
	stop := start()
	for _, book := range books {
		run("wait", "key=open-"+book.ID)
		run("press", "key=open-"+book.ID, "--settle")
		run("wait", "--text", "阅读视图已加载")
		snapshot := run("snapshot", "--full")
		if strings.Contains(snapshot, "webview") || !strings.Contains(snapshot, "1 / 2") {
			t.Fatalf("unexpected reader: %s", snapshot)
		}
		if book.Format == "epub" && !strings.Contains(snapshot, "本地优先") {
			t.Fatalf("EPUB page text missing: %s", snapshot)
		}
		run("press", "key=next", "--settle")
		run("wait", "--text", "阅读视图已加载")
		next := run("snapshot", "--full")
		if !strings.Contains(next, "2 / 2") {
			t.Fatalf("navigation failed: %s", next)
		}
		if book.Format == "epub" && !strings.Contains(next, "恢复阅读进度") {
			t.Fatalf("wrong EPUB content: %s", next)
		}
		run("screenshot", filepath.Join(artifacts, book.Format+"-reader.png"))
		run("press", "key=back", "--settle")
		run("wait", "--text", "已返回书架")
	}
	run("close")
	stop()
	// Verify the desktop app persisted an EPUB CFI for the last chapter and
	// that restart restores through it without losing the location.
	checkStore, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	var epubID, beforeCFI string
	for _, book := range books {
		if book.Format == "epub" {
			epubID = book.ID
			loc, perr := checkStore.Progress(ctx, book.ID)
			if perr != nil || !strings.HasPrefix(loc.CFI, "epubcfi(") {
				t.Fatalf("EPUB progress CFI not persisted: %+v err=%v", loc, perr)
			}
			beforeCFI = loc.CFI
		}
	}
	if err := checkStore.Close(); err != nil {
		t.Fatal(err)
	}
	stop = start()
	for _, book := range books {
		run("wait", "key=open-"+book.ID)
		run("press", "key=open-"+book.ID, "--settle")
		run("wait", "--text", "阅读视图已加载")
		if snapshot := run("snapshot"); !strings.Contains(snapshot, "2 / 2") {
			t.Fatalf("position not restored after restart: %s", snapshot)
		}
		run("press", "key=back", "--settle")
		run("wait", "--text", "已返回书架")
	}
	run("close")
	stop()
	if epubID != "" {
		checkStore, err = store.Open(ctx, filepath.Join(root, "library.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		loc, perr := checkStore.Progress(ctx, epubID)
		_ = checkStore.Close()
		if perr != nil || loc.CFI != beforeCFI {
			t.Fatalf("EPUB CFI changed across restart: before=%q after=%+v err=%v", beforeCFI, loc, perr)
		}
	}
}

// TestDesktopEmbeddedFont verifies that a book's @font-face font is
// registered with MyGo and used by the native reader in a real window.
func TestDesktopEmbeddedFont(t *testing.T) {
	if os.Getenv("EMBERQUIRE_E2E") != "1" {
		t.Skip("set EMBERQUIRE_E2E=1 in a desktop session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	root, err := os.MkdirTemp("", "eq-font-")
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
	for _, build := range []struct{ target, source string }{{binary, "../cmd/reader"}, {automation, "github.com/egoist/mygo/plugins/automation/cmd/mygo-automation"}} {
		if output, err := exec.CommandContext(ctx, "go", "build", "-tags", "e2e", "-o", build.target, build.source).CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, output)
		}
	}
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, storage)
	source := filepath.Join(root, "embedded-font.epub")
	if err := os.WriteFile(source, testutil.EmbeddedFontEPUB(t), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(ctx, source); err != nil {
		t.Fatal(err)
	}
	books, err := storage.Books(ctx)
	if err != nil || len(books) == 0 {
		t.Fatalf("books: %v %v", books, err)
	}
	if err := storage.SetSetting(ctx, "ui.language", "zh-Hans"); err != nil {
		t.Fatal(err)
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "app.sock")
	session := fmt.Sprintf("emberquire-font-%d", os.Getpid())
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
	command := exec.CommandContext(ctx, binary, "-data-dir", root)
	command.Env = append(os.Environ(), "MYGO_AUTOMATION="+socket)
	logFile, err := os.Create(filepath.Join(root, "app.log"))
	if err != nil {
		t.Fatal(err)
	}
	command.Stdout, command.Stderr = logFile, logFile
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()
		_ = logFile.Close()
	})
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
	run("wait", "key=open-"+books[0].ID)
	run("press", "key=open-"+books[0].ID, "--settle")
	run("wait", "--text", "阅读视图已加载")
	snapshot := run("snapshot", "--full")
	for _, want := range []string{"Embedded font sample: iiiiiiii mmmmmmmm", "嵌入字体测试正文"} {
		if !strings.Contains(snapshot, want) {
			t.Fatalf("embedded font page text missing %q: %s", want, snapshot)
		}
	}
	shot := filepath.Join(artifacts, "embedded-font-reader.png")
	run("screenshot", shot)
	if info, err := os.Stat(shot); err != nil || info.Size() == 0 {
		t.Fatalf("embedded font screenshot missing: %v", err)
	}
	run("press", "key=back", "--settle")
	run("wait", "--text", "已返回书架")
	run("close")
}
