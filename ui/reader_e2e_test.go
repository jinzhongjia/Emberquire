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
		run("wait", "key="+book.ID)
		run("press", "key="+book.ID, "--settle")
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
	stop = start()
	for _, book := range books {
		run("wait", "key="+book.ID)
		run("press", "key="+book.ID, "--settle")
		run("wait", "--text", "阅读视图已加载")
		if snapshot := run("snapshot"); !strings.Contains(snapshot, "2 / 2") {
			t.Fatalf("position not restored after restart: %s", snapshot)
		}
		run("press", "key=back", "--settle")
		run("wait", "--text", "已返回书架")
	}
	run("close")
	stop()
}
