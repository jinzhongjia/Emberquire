package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"emberquire/internal/library"
	"emberquire/internal/render"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
	"github.com/egoist/mygo/ui"
)

func openFixtureBookApp(t *testing.T, data []byte, columns int) (*App, *render.Session) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(root, storage)
	source := filepath.Join(root, "fixture.epub")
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
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		storage:  storage,
		library:  lib,
		ctx:      ctx,
		reader:   session,
		theme:    "light",
		font:     "serif",
		scale:    1,
		fontSize: 18,
		columns:  columns,
		leading:  1.85,
	}
	app.setNativePage(page)
	app.status = "阅读视图已加载"
	t.Cleanup(func() {
		_ = session.Close()
		_ = storage.Close()
	})
	return app, session
}

func TestReaderRTLKeyboardLeftRightAndClickZones(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.LinearSkipEPUB(t), 1)
	page, err := session.NativePage(0)
	if err != nil {
		t.Fatal(err)
	}
	if page.PageDirection != "rtl" || !app.pageRTL() {
		t.Fatalf("fixture page direction = %q appRTL=%v", page.PageDirection, app.pageRTL())
	}
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	tt.Frame()
	if session.Position() != 0 || !tt.HasText("第一章 起点") {
		t.Fatalf("initial page pos=%d texts=%v", session.Position(), tt.Texts())
	}
	// The progress slider is mirrored: at the start position its displayed
	// value sits at the end (right) of the track.
	if app.sliderPos != float64(session.Count-1) {
		t.Fatalf("RTL slider display value = %v, want %v", app.sliderPos, float64(session.Count-1))
	}
	// RTL progression: Left advances to the next linear chapter (skipping
	// index 1 which is linear="no").
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if session.Position() != 2 {
		t.Fatalf("Left key in RTL book went to %d, want 2 (skip linear=no index 1)", session.Position())
	}
	if !tt.HasText("第二章 继续") {
		t.Fatalf("next chapter not shown: %v", tt.Texts())
	}
	if app.sliderPos != float64(session.Count-1-2) {
		t.Fatalf("RTL slider display value after next = %v, want %v", app.sliderPos, float64(session.Count-1-2))
	}
	// Right goes back to the previous linear chapter.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if session.Position() != 0 {
		t.Fatalf("Right key in RTL book went to %d, want 0", session.Position())
	}
	// Left click zone also advances.
	tt.ClickAt(ui.Point{X: 12, Y: 300})
	tt.Frame()
	tt.Frame()
	if session.Position() != 2 {
		t.Fatalf("left click zone went to %d, want 2", session.Position())
	}
	// Right click zone goes back.
	tt.ClickAt(ui.Point{X: 988, Y: 300})
	tt.Frame()
	tt.Frame()
	if session.Position() != 0 {
		t.Fatalf("right click zone went to %d, want 0", session.Position())
	}
}

func TestReaderLinearNoSkippedButLinkReachable(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.LinearSkipEPUB(t), 1)
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 720)
	tt.Frame()
	if err := tt.Click("跳转非线章节"); err != nil {
		t.Fatalf("click link to linear=no chapter: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if session.Position() != 1 {
		t.Fatalf("link to linear=no chapter pos = %d, want 1", session.Position())
	}
	if !tt.HasText("这一章 linear=no") {
		t.Fatalf("non-linear chapter content missing: %v", tt.Texts())
	}
	// From a non-linear chapter, next linear goes to index 2.
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if session.Position() != 2 {
		t.Fatalf("from non-linear chapter Left went to %d, want 2", session.Position())
	}
}

func TestReaderRTLSpreadRightToLeftOrder(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.LinearSkipEPUB(t), 2)
	blocks := []render.NativeBlock{
		{Kind: "paragraph", Text: "右栏第一段：本段应当显示在右侧页面栏中，充满几行文字以撑开第一栏的高度，让下一段进入第二栏中显示出来，方便验证从右到左的栏顺序。补充文字用来确保第一栏刚好被填满。"},
		{Kind: "paragraph", Text: "左栏第二段：本段应当显示在左侧页面栏中。"},
	}
	app.page = render.NativePage{Blocks: blocks, PageDirection: "rtl", WritingMode: "horizontal-tb"}
	_ = session
	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 300)
	tt.Frame()
	if len(app.pageCache.cols) < 2 {
		t.Fatalf("expected at least two columns for RTL spread test, cols=%d", len(app.pageCache.cols))
	}
	right, ok := tt.Find(blocks[0].Text)
	if !ok {
		t.Fatalf("right-column block not found: %v", tt.Texts())
	}
	left, ok := tt.Find(blocks[1].Text)
	if !ok {
		t.Fatalf("left-column block not found: %v", tt.Texts())
	}
	if right.X <= left.X {
		t.Fatalf("RTL spread order wrong: right-column block x=%.1f, left-column block x=%.1f", right.X, left.X)
	}
}

func TestWritingModeTriStateSettingSyncs(t *testing.T) {
	app, _ := openFixtureBookApp(t, testutil.VerticalEPUB(t), 1)
	app.settingsOpen = true
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.Frame()
	if !app.effectiveVertical() {
		t.Fatal("vertical book should be vertical in Follow Book mode")
	}
	if !tt.HasText("书写方向") || !tt.HasText("跟随书籍") || !tt.HasText("横排") || !tt.HasText("竖排") {
		t.Fatalf("writing mode labels missing: %v", tt.Texts())
	}
	if err := tt.Click("横排"); err != nil {
		t.Fatalf("click horizontal: %v", err)
	}
	tt.Frame()
	if app.effectiveVertical() {
		t.Fatal("forced horizontal should disable vertical layout")
	}
	if got, err := app.storage.Setting(context.Background(), "reader.writing_mode"); err != nil || got != "horizontal" {
		t.Fatalf("persisted writing_mode = %q err=%v", got, err)
	}
	if got, err := app.storage.Setting(context.Background(), "reader.vertical"); err == nil && got != "" {
		t.Fatalf("writing mode must not write legacy synced reader.vertical, got %q", got)
	}
	ops, err := app.storage.Outbox(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	synced := false
	for _, op := range ops {
		if op.Entity == "setting" && op.EntityID == "reader.writing_mode" {
			synced = true
			if !strings.Contains(string(op.Payload), `"horizontal"`) {
				t.Fatalf("outbox writing_mode payload = %s", op.Payload)
			}
		}
	}
	if !synced {
		t.Fatalf("reader.writing_mode was not enqueued for sync: %+v", ops)
	}
	// Forced vertical on a horizontal RTL book keeps rtl page progression.
	app.writingMode = "vertical"
	app.page.WritingMode = "horizontal-tb"
	if !app.effectiveVertical() {
		t.Fatal("forced vertical should override horizontal book")
	}
}

func TestReaderRTLTOCJumpAndLinearProgress(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.LinearSkipEPUB(t), 1)
	app.panel = "toc"
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 720)
	tt.Frame()
	if err := tt.Click("非线章节"); err != nil {
		t.Fatalf("click TOC linear=no entry: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if session.Position() != 1 {
		t.Fatalf("TOC jump to linear=no chapter got %d, want 1", session.Position())
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if session.Position() != 2 {
		t.Fatalf("after TOC jump, RTL Left went to %d, want 2", session.Position())
	}
}

func TestVerticalInternalLinkClickable(t *testing.T) {
	app, session := openFixtureBookApp(t, testutil.LinearSkipEPUB(t), 1)
	app.page = render.NativePage{
		WritingMode:   "vertical-rl",
		PageDirection: "rtl",
		Blocks: []render.NativeBlock{
			{Kind: "paragraph", Text: "链", Spans: []render.NativeSpan{
				{Text: "链", Link: true, Href: &render.NativeLink{Spine: 1}},
			}},
		},
	}
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 600)
	tt.Frame()
	if err := tt.Click("链"); err != nil {
		t.Fatalf("click vertical link box: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if session.Position() != 1 {
		t.Fatalf("vertical internal link position = %d, want 1", session.Position())
	}
}

func applyRemoteSetting(t *testing.T, app *App, key, value string, seq int64) {
	t.Helper()
	payload, err := json.Marshal(struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}{Key: key, Value: value})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.storage.ApplyRemote(context.Background(), []store.RemoteOp{{
		Seq: seq, OpID: "remote-op-" + key + "-" + value,
		DeviceID: "remote-device", Entity: "setting", EntityID: key,
		HLC:  fmt.Sprintf("%016x-00000000@0123456789ABCDEFGHJKMNPQRS", seq),
		Kind: "upsert", Payload: payload,
	}}, seq); err != nil {
		t.Fatal(err)
	}
}

func TestApplySyncedWritingModeRestylesOpenBook(t *testing.T) {
	app, _ := openFixtureBookApp(t, testutil.RubyEPUB(t), 1)
	app.writingMode = "auto"
	app.busy = false
	if app.effectiveVertical() {
		t.Fatal("horizontal book should start horizontal in auto mode")
	}
	applyRemoteSetting(t, app, "reader.writing_mode", "vertical", 1)
	app.applySyncedStyle()
	if !app.effectiveVertical() || app.writingMode != "vertical" {
		t.Fatalf("remote writing_mode=vertical not applied: pref=%q vertical=%v", app.writingMode, app.effectiveVertical())
	}
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 600)
	tt.Frame()
	if !app.verticalCache.valid || app.verticalCache.layout.LinesPerPage < 1 {
		t.Fatalf("open book did not switch to vertical layout: cache=%+v", app.verticalCache)
	}
	applyRemoteSetting(t, app, "reader.writing_mode", "horizontal", 2)
	app.applySyncedStyle()
	if app.effectiveVertical() || app.writingMode != "horizontal" {
		t.Fatalf("remote writing_mode=horizontal not applied: pref=%q vertical=%v", app.writingMode, app.effectiveVertical())
	}
	tt.Frame()
	if !tt.HasText("Ruby 注音") {
		t.Fatalf("horizontal page not restored after remote style switch: %v", tt.Texts())
	}
	// Auto follows the book again.
	applyRemoteSetting(t, app, "reader.writing_mode", "auto", 3)
	app.applySyncedStyle()
	if app.writingMode != "auto" || app.effectiveVertical() {
		t.Fatalf("remote writing_mode=auto not applied: pref=%q vertical=%v", app.writingMode, app.effectiveVertical())
	}
}

func TestWritingModeLegacyVerticalMigration(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	if err := storage.SetSetting(ctx, "reader.vertical", "1"); err != nil {
		t.Fatal(err)
	}
	got, ok := loadWritingModePref(ctx, storage)
	if !ok || got != "vertical" {
		t.Fatalf("legacy vertical migration = %q,%v want vertical,true", got, ok)
	}
	// An explicit new value wins over the legacy key, which is not deleted.
	if err := storage.SetSetting(ctx, "reader.writing_mode", "auto"); err != nil {
		t.Fatal(err)
	}
	got, ok = loadWritingModePref(ctx, storage)
	if !ok || got != "auto" {
		t.Fatalf("explicit auto = %q,%v want auto,true", got, ok)
	}
	if legacy, err := storage.Setting(ctx, "reader.vertical"); err != nil || legacy != "1" {
		t.Fatalf("legacy reader.vertical was modified: %q,%v", legacy, err)
	}
}
