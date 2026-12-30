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

// TestDesktopFixedLayout opens the comic (quick bitmap, RTL spread), picture
// book (absolute positioned text + background image) and standalone SVG
// fixed-layout EPUBs in the real desktop window and saves screenshots for
// visual inspection.
func TestDesktopFixedLayout(t *testing.T) {
	if os.Getenv("EMBERQUIRE_E2E") != "1" {
		t.Skip("set EMBERQUIRE_E2E=1 in a desktop session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	root, err := os.MkdirTemp("", "eq-fxl-")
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
	for _, build := range []struct{ target, source string }{
		{binary, "../cmd/reader"},
		{automation, "github.com/egoist/mygo/plugins/automation/cmd/mygo-automation"},
	} {
		if output, err := exec.CommandContext(ctx, "go", "build", "-tags", "e2e", "-o", build.target, build.source).CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, output)
		}
	}
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, storage)
	fixtures := []struct {
		name string
		data []byte
	}{
		{"comic", testutil.ComicFXLEPUB(t)},
		{"picturebook", testutil.PictureBookFXLEPUB(t)},
		{"svg", testutil.SVGFXLEPUB(t)},
	}
	for _, f := range fixtures {
		source := filepath.Join(root, f.name+".epub")
		if err := os.WriteFile(source, f.data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := lib.Import(ctx, source); err != nil {
			t.Fatalf("import %s: %v", f.name, err)
		}
	}
	books, err := storage.Books(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byTitle := map[string]string{}
	for _, b := range books {
		byTitle[b.Title] = b.ID
	}
	if err := storage.SetSetting(ctx, "ui.language", "zh-Hans"); err != nil {
		t.Fatal(err)
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "app.sock")
	session := fmt.Sprintf("emberquire-fxl-%d", os.Getpid())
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
	items := []struct {
		key, title, shot, waitText string
	}{
		{"comic", "漫画固定版式", "fxl-comic-spread-rtl.png", ""},
		{"picturebook", "绘本固定版式", "fxl-picturebook-single.png", "月光下的绘本"},
		{"svg", "SVG 固定页", "fxl-svg-page.png", ""},
	}
	for _, item := range items {
		id := byTitle[item.title]
		if id == "" {
			t.Fatalf("missing imported book %q in %v", item.title, byTitle)
		}
		run("wait", "key=open-"+id)
		run("press", "key=open-"+id, "--settle")
		run("wait", "--text", "阅读视图已加载")
		if item.waitText != "" {
			run("wait", "--text", item.waitText)
		}
		if item.key == "comic" {
			snapshot := run("snapshot", "--full")
			if !strings.Contains(snapshot, "漫画固定版式") {
				t.Fatalf("comic window snapshot missing title: %s", snapshot)
			}
		}
		run("screenshot", filepath.Join(artifacts, item.shot))
		run("press", "key=back", "--settle")
		run("wait", "--text", "已返回书架")
	}
	run("close")
	stop()
}
