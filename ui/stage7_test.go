package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	"emberquire/internal/render"
	"emberquire/internal/testutil"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMathLayoutAndNativeMathAccessibility(t *testing.T) {
	app, _, _, _ := openStage7AppAt(t, testutil.MultimediaEPUB(t), 0)
	var display, inlineText render.NativeBlock
	for _, b := range app.page.Blocks {
		if b.Kind == "math" && strings.Contains(b.Text, "(−b±√(b^2−4ac))/(2a)") {
			display = b
		}
		if b.Kind == "paragraph" && strings.Contains(b.Text, "行内公式") {
			inlineText = b
		}
	}
	if display.Kind != "math" || display.Math == nil || !display.MathDisplay || display.Align != "center" {
		t.Fatalf("display math block = %+v", display)
	}
	family := nativeFontFamily("serif")
	fraction := layoutMathDisplay(display, family, 18*1.04)
	if fraction == nil || fraction.w <= 0 || fraction.height() <= 0 {
		t.Fatalf("fraction layout = %+v", fraction)
	}
	if fraction.height() <= 18*1.2 {
		t.Fatalf("fraction height %.1f does not stack numerator/denominator", fraction.height())
	}
	// Inline math produces an inline object with a math draw callback.
	spans, objects := buildUISpansWithFamily(inlineText, family, 18, s.Hex("#1d1d1f"), s.Hex("#0a84ff"), false, true)
	foundObject, foundMath := false, false
	for _, sp := range spans {
		if sp.ObjectWidth > 0 && sp.ObjectHeight > 0 {
			foundObject = true
		}
	}
	for _, spec := range objects {
		if spec.math != nil && spec.math.layout != nil && spec.math.layout.w > 0 {
			foundMath = true
		}
	}
	if !foundObject || !foundMath {
		t.Fatalf("inline math object missing: spans=%+v objects=%+v", spans, objects)
	}

	tt := ui.NewTester(func() { reactive(app.view) }, 1000, 760)
	tt.Frame()
	if tt.Image() == nil {
		t.Fatal("math page produced no frame")
	}
	if _, ok := tt.AccessByRole(ui.RoleImage, display.Text); !ok {
		t.Fatalf("display formula label missing; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleImage, "正弦波形示意图"); !ok {
		t.Fatalf("image alt label missing; access=%+v", tt.AccessAll())
	}
	if !tt.HasText("第一章 公式与图文") || !tt.HasText("行内公式") {
		t.Fatalf("math page text missing: %v", tt.Texts())
	}
}

func TestMediaAudioControlsPlayPauseAndFallback(t *testing.T) {
	app, session, _, _ := openStage7AppAt(t, testutil.MultimediaEPUB(t), 1)
	backend := &fakeAudioBackend{duration: 2 * time.Second}
	opener := &fakeVideoOpener{}
	app.audioEngine = backend
	app.openVideo = opener.open
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 1600)
	tt.Frame()
	if len(backend.opens) != 1 {
		t.Fatalf("playable audio open count = %d (must skip external/unsupported), opens=%v", len(backend.opens), backend.opens)
	}
	player := backend.last()
	if player.Playing() {
		t.Fatal("audio autoplayed")
	}
	if player.openedMedia != "audio/wav" || !strings.HasSuffix(player.openedPath, ".wav") {
		t.Fatalf("opened media = %q %q", player.openedPath, player.openedMedia)
	}
	st := findMediaStateTitle(app, "示例音频")
	if st == nil || st.audio == nil {
		t.Fatalf("audio state not open: %+v", app.mediaStates)
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "音频: 示例音频"); !ok {
		t.Fatalf("audio card role/label missing: %+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleSlider, "播放进度"); !ok {
		t.Fatalf("audio slider label missing: %+v", tt.AccessAll())
	}
	if !tt.HasText("0:02") {
		t.Fatalf("duration not shown: %v", tt.Texts())
	}
	playInfo, ok := tt.AccessByRole(ui.RoleButton, "播放")
	if !ok {
		t.Fatalf("play button missing: %+v", tt.AccessAll())
	}
	clickAccessInfo(tt, playInfo)
	tt.Frame()
	if !player.Playing() {
		t.Fatal("play button did not start audio")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "暂停"); !ok {
		t.Fatalf("pause label missing after playing: %+v", tt.AccessAll())
	}
	// Simulate progress and verify the slider/time readout update.
	player.pos = time.Second
	tt.Frame()
	if !tt.HasText("0:01") {
		t.Fatalf("progress time not updated: %v", tt.Texts())
	}
	pauseInfo, ok := tt.AccessByRole(ui.RoleButton, "暂停")
	if !ok {
		t.Fatal("pause button missing")
	}
	clickAccessInfo(tt, pauseInfo)
	tt.Frame()
	if player.Playing() {
		t.Fatal("pause button did not pause audio")
	}

	// Unsupported manifest media becomes a fallback card exporting to the
	// system player.
	if _, ok := tt.AccessByRole(ui.RoleGroup, "音频: 不支持的音频格式"); !ok {
		t.Fatalf("fallback card missing: %+v", tt.AccessAll())
	}
	if !tt.HasText("此媒体格式暂不支持内置播放。") {
		t.Fatalf("fallback reason missing: %v", tt.Texts())
	}
	if err := tt.Click("在系统播放器中打开"); err != nil {
		t.Fatalf("click open in system player: %v", err)
	}
	urls := tt.OpenedURLs()
	if len(urls) != 1 || !strings.HasPrefix(urls[0], "file://") || !strings.HasSuffix(urls[0], ".opus") {
		t.Fatalf("opened URLs = %v", urls)
	}

	// Video poster is shown and no video player is created until Play.
	if _, ok := tt.AccessByRole(ui.RoleImage, "示例视频封面"); !ok {
		t.Fatalf("video poster label missing: %+v", tt.AccessAll())
	}
	if opener.calls != 0 {
		t.Fatalf("video opened before user pressed play: %d", opener.calls)
	}
	var playButtons []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "播放" {
			playButtons = append(playButtons, a)
		}
	}
	if len(playButtons) < 2 {
		t.Fatalf("expected audio and video play buttons, got %+v", playButtons)
	}
	// The video card follows the audio cards, so its play button is the
	// last visible play button.
	videoPlay := playButtons[len(playButtons)-1]
	clickAccessInfo(tt, videoPlay)
	tt.Frame()
	if opener.calls != 1 || opener.last == nil {
		t.Fatalf("video open calls = %d", opener.calls)
	}
	handle := opener.last
	if handle.pauseCalls < 1 || handle.playCalls != 1 || !handle.playing {
		t.Fatalf("video handle state after play click: %+v", handle)
	}
	if handle.elementCalls == 0 {
		t.Fatal("fake video element was not shown when ready")
	}
	pauseInfo, ok = tt.AccessByRole(ui.RoleButton, "暂停")
	if !ok {
		t.Fatalf("video pause button missing: %+v", tt.AccessAll())
	}
	clickAccessInfo(tt, pauseInfo)
	tt.Frame()
	if handle.playing {
		t.Fatal("video pause did not pause fake player")
	}

	// Closing the book stops and releases all media and removes temp files.
	tempPath := player.openedPath
	app.closeBook()
	if player.closeCalls == 0 || handle.closeCalls == 0 {
		t.Fatalf("media not closed on book close: audio=%d video=%d", player.closeCalls, handle.closeCalls)
	}
	if len(app.mediaStates) != 0 {
		t.Fatalf("media states after close = %+v", app.mediaStates)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("media temp file still present after close: %v", err)
	}
	_ = session
}

func TestMediaNoResourceFallbackAndUnsupportedExport(t *testing.T) {
	files := map[string][]byte{
		"track.opus": []byte("OggS-opus"),
	}
	data := makeSimpleEPUB(t,
		`<audio controls="controls" title="接入音频"><source src="https://example.com/a.mp3"/></audio>`+
			`<audio controls="controls" title="占位音频"><source src="track.opus"/></audio>`,
		`<item id="opus" href="track.opus" media-type="audio/opus"/>`, files)
	app, _, _, _ := openStage7AppAt(t, data, 0)
	tt := ui.NewTester(func() { reactive(app.view) }, 900, 720)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleGroup, "音频: 接入音频"); !ok {
		t.Fatalf("no-resource card missing: %+v", tt.AccessAll())
	}
	if !tt.HasText("未找到书内可播放的媒体资源。") || !tt.HasText("此媒体格式暂不支持内置播放。") {
		t.Fatalf("fallback reasons missing: %v", tt.Texts())
	}
	// The button on the no-resource card is disabled; the unsupported card
	// exports via the system player.
	buttons := 0
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "在系统播放器中打开" {
			buttons++
			if buttons == 1 && !a.Disabled {
				t.Fatalf("no-resource open button should be disabled: %+v", a)
			}
		}
	}
	if buttons != 2 {
		t.Fatalf("open buttons = %d", buttons)
	}
	var enabledOpen *ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == "在系统播放器中打开" && !info.Disabled {
			copy := info
			enabledOpen = &copy
		}
	}
	if enabledOpen == nil {
		t.Fatalf("no enabled system-player button: %+v", tt.AccessAll())
	}
	clickAccessInfo(tt, *enabledOpen)
	tt.Frame()
	urls := tt.OpenedURLs()
	if len(urls) != 1 || !strings.HasSuffix(urls[0], ".opus") {
		t.Fatalf("opened URLs = %v", urls)
	}
}

func TestVideoPosterAndNoAutoplay(t *testing.T) {
	data := makeSimpleEPUB(t,
		`<video controls="controls" title="示例视频" poster="poster.png" alt="封面说明"><source src="clip.mp4"/></video>`,
		`<item id="clip" href="clip.mp4" media-type="video/mp4"/><item id="poster" href="poster.png" media-type="image/png"/>`,
		map[string][]byte{"clip.mp4": []byte("fake"), "poster.png": testutil.CoverPNG})
	app, _, _, _ := openStage7AppAt(t, data, 0)
	opener := &fakeVideoOpener{}
	app.openVideo = opener.open
	tt := ui.NewTester(func() { reactive(app.view) }, 980, 760)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, "封面说明"); !ok {
		t.Fatalf("poster role/label missing: %+v", tt.AccessAll())
	}
	if opener.calls != 0 {
		t.Fatalf("video autoplayed/opened before click: %d", opener.calls)
	}
	play, ok := tt.AccessByRole(ui.RoleButton, "播放")
	if !ok {
		t.Fatalf("video play button missing: %+v", tt.AccessAll())
	}
	clickAccessInfo(tt, play)
	tt.Frame()
	if opener.calls != 1 || opener.last == nil || !opener.last.playing {
		t.Fatalf("video did not start on click: calls=%d handle=%+v", opener.calls, opener.last)
	}
	if opener.last.pauseCalls != 1 {
		t.Fatalf("video pause-before-play count = %d", opener.last.pauseCalls)
	}
	// Close via session close hook when reader is closed.
	app.closeBook()
	if opener.last.closeCalls == 0 {
		t.Fatal("video player not closed on book close")
	}
}

func TestReadAloudStateMachineWithFakeAudio(t *testing.T) {
	app, session, _, _ := openStage7AppAt(t, testutil.MultimediaEPUB(t), 1)
	timeline, err := session.ReadAloudTimeline()
	if err != nil {
		t.Fatal(err)
	}
	backend := &fakeAudioBackend{duration: 2 * time.Second}
	ctrl := newReadAloudController(timeline, session, backend, 1)
	var visited []readAloudEntry
	ctrl.onSegment = func(e readAloudEntry) { visited = append(visited, e) }
	if err := ctrl.Play(); err != nil {
		t.Fatal(err)
	}
	player := backend.last()
	if player == nil || !player.playing || len(player.seeks) == 0 || player.seeks[0] != 0 {
		t.Fatalf("play did not start at clipBegin: player=%+v backend=%+v", player, backend)
	}
	if cur, ok := ctrl.Current(); !ok || cur.Segment.Fragment != "ra1" || cur.Chapter != 1 {
		t.Fatalf("initial segment = %+v ok=%v", cur, ok)
	}
	player.pos = 500 * time.Millisecond
	ctrl.Tick()
	if cur, _ := ctrl.Current(); cur.Segment.Fragment != "ra1" {
		t.Fatalf("advanced before clipEnd: %+v", cur)
	}
	player.pos = time.Second
	ctrl.Tick()
	if cur, _ := ctrl.Current(); cur.Segment.Fragment != "ra2" || cur.Chapter != 1 {
		t.Fatalf("did not advance to second par: %+v", cur)
	}
	if got := player.seeks[len(player.seeks)-1]; got != time.Second {
		t.Fatalf("second par seek = %v", got)
	}
	if !player.playing {
		t.Fatal("playback stopped after par advance")
	}
	player.pos = 2 * time.Second
	ctrl.Tick()
	if cur, _ := ctrl.Current(); cur.Segment.Fragment != "ra3" || cur.Chapter != 2 {
		t.Fatalf("did not advance across chapter: %+v", cur)
	}
	if got := player.seeks[len(player.seeks)-1]; got != 2*time.Second {
		t.Fatalf("cross chapter seek = %v", got)
	}
	if len(visited) < 2 || visited[0].Segment.Fragment != "ra2" || visited[1].Segment.Fragment != "ra3" {
		t.Fatalf("visited segments = %+v", visited)
	}
	player.pos = 3 * time.Second
	ctrl.Tick()
	if !ctrl.Done() || ctrl.IsPlaying() {
		t.Fatalf("timeline end state: done=%v playing=%v", ctrl.Done(), ctrl.IsPlaying())
	}

	// Manual par stepping, pause and close.
	ctrl2 := newReadAloudController(timeline, session, &fakeAudioBackend{duration: 2 * time.Second}, 1)
	if err := ctrl2.Play(); err != nil {
		t.Fatal(err)
	}
	ctrl2.Next()
	if cur, _ := ctrl2.Current(); cur.Segment.Fragment != "ra2" {
		t.Fatalf("Next = %+v", cur)
	}
	ctrl2.Prev()
	if cur, _ := ctrl2.Current(); cur.Segment.Fragment != "ra1" {
		t.Fatalf("Prev = %+v", cur)
	}
	ctrl2.Pause()
	if ctrl2.IsPlaying() {
		t.Fatal("pause did not stop playback flag")
	}
	ctrl2.Close()
	if ctrl2.backend.(*fakeAudioBackend).last().closeCalls == 0 {
		t.Fatal("Close did not close audio player")
	}

	// Text-only par is skipped when starting playback.
	manual := []render.ReadAloudChapter{{Spine: 1, ActiveClass: "cls", Segments: []render.ReadAloudSegment{
		{Chapter: 1, Block: -1, AudioPath: ""},
		{Chapter: 1, Block: 0, AudioPath: "OPS/Media/tone.wav", AudioMediaType: "audio/wav"},
	}}}
	backend3 := &fakeAudioBackend{duration: time.Second}
	ctrl3 := newReadAloudController(manual, session, backend3, 1)
	if err := ctrl3.Play(); err != nil {
		t.Fatal(err)
	}
	if cur, _ := ctrl3.Current(); cur.Segment.AudioPath != "OPS/Media/tone.wav" || ctrl3.Index() != 1 {
		t.Fatalf("text-only skip = %+v index=%d", cur, ctrl3.Index())
	}
	if cur, _ := ctrl3.Current(); cur.ActiveClass != "cls" {
		t.Fatalf("active class hint lost: %+v", cur)
	}
	ctrl3.Close()
	// No-audio timeline reports an error.
	ctrl4 := newReadAloudController([]render.ReadAloudChapter{{Segments: []render.ReadAloudSegment{{Chapter: 0, AudioPath: ""}}}}, session, backend3, 0)
	if err := ctrl4.Play(); err == nil {
		t.Fatal("expected no-audio error")
	}
	_ = app
}

func TestReadAloudUIHighlightNavigationAndClose(t *testing.T) {
	app, session, _, _ := openStage7AppAt(t, testutil.MultimediaEPUB(t), 1)
	backend := &fakeAudioBackend{duration: 2 * time.Second}
	app.audioEngine = backend
	app.startReadAloud()
	if app.readAloud == nil || !app.readAloud.IsPlaying() {
		t.Fatalf("read-aloud did not start: %v status=%q", app.readAloud, app.status)
	}
	block1 := session.AnchorBlock(1, "ra1")
	block2 := session.AnchorBlock(1, "ra2")
	if block1 < 0 || block2 < 0 {
		t.Fatalf("anchors = %d %d", block1, block2)
	}
	if !app.isReadAloudHighlighted(1, block1) || app.readAloudChapter != 1 {
		t.Fatalf("initial highlight = chapter %d block %d", app.readAloudChapter, app.readAloudBlock)
	}
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.Frame()
	if !tt.HasText("朗读 1 / 3") {
		t.Fatalf("read-aloud bar missing: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "暂停"); !ok {
		t.Fatalf("read-aloud pause button missing: %+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "上一个朗读段落"); !ok {
		t.Fatalf("prev button missing: %+v", tt.AccessAll())
	}
	if len(backend.players) == 0 {
		t.Fatal("read-aloud opened no audio player")
	}
	// The first Open belongs to the read-aloud controller; rendering the
	// page's audio card opens another player through the same backend.
	player := backend.players[0]
	player.pos = time.Second
	tt.Frame()
	if !tt.HasText("朗读 2 / 3") || !app.isReadAloudHighlighted(1, block2) {
		t.Fatalf("highlight/bar did not advance: texts=%v chapter=%d block=%d", tt.Texts(), app.readAloudChapter, app.readAloudBlock)
	}
	nextInfo, ok := tt.AccessByRole(ui.RoleButton, "下一个朗读段落")
	if !ok {
		t.Fatalf("next button missing: %+v", tt.AccessAll())
	}
	clickAccessInfo(tt, nextInfo)
	for i := 0; i < 4 && session.Position() != 2; i++ {
		tt.Frame()
	}
	if session.Position() != 2 {
		t.Fatalf("cross-chapter read-aloud did not navigate: position=%d", session.Position())
	}
	if !tt.HasText("朗读 3 / 3") || !tt.HasText("第三章 朗读续章") {
		t.Fatalf("cross-chapter page/bar missing: %v", tt.Texts())
	}
	if app.readAloudChapter != 2 {
		t.Fatalf("read-aloud chapter = %d", app.readAloudChapter)
	}
	// Pause toggle via bar.
	playInfo, ok := tt.AccessByRole(ui.RoleButton, "暂停")
	if !ok {
		t.Fatalf("pause button missing: %+v", tt.AccessAll())
	}
	clickAccessInfo(tt, playInfo)
	tt.Frame()
	if player.playing || app.readAloud.IsPlaying() {
		t.Fatal("pause button did not pause read-aloud")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "播放"); !ok {
		t.Fatalf("play button missing after pause: %+v", tt.AccessAll())
	}
	// Exit.
	exitInfo, ok := tt.AccessByRole(ui.RoleButton, "退出朗读")
	if !ok {
		t.Fatalf("exit button missing: %+v", tt.AccessAll())
	}
	clickAccessInfo(tt, exitInfo)
	tt.Frame()
	if app.readAloud != nil {
		t.Fatal("read-aloud not stopped after exit")
	}
	if player.closeCalls == 0 {
		t.Fatal("read-aloud audio player not closed on exit")
	}
	if tt.HasText("退出朗读") {
		t.Fatalf("read-aloud bar still visible: %v", tt.Texts())
	}
}

func TestBookInfoDialogAccessibilityGrouping(t *testing.T) {
	app, session, _, _ := openStage7AppAt(t, testutil.MultimediaEPUB(t), 0)
	app.openBookInfo(session.Book.ID)
	if app.infoErr != "" || app.infoData == nil {
		t.Fatalf("book info load failed: err=%q data=%+v", app.infoErr, app.infoData)
	}
	if app.infoData.Chapters != 3 || app.infoData.Accessibility.AccessibilitySummary == "" ||
		len(app.infoData.Accessibility.AccessibilityFeatures) < 4 || len(app.infoData.Accessibility.ConformsTo) == 0 {
		t.Fatalf("book info payload = %+v", app.infoData)
	}
	tt := ui.NewTester(func() { reactive(app.view) }, 1080, 760)
	tt.Frame()
	for _, want := range []string{
		"书籍信息", "无障碍信息", "阅读方式", "视觉", "朗读与听觉", "导航", "危险提示", "认证与规范", "无障碍摘要",
		"替代文本", "详细描述", "音频描述", "目录", "结构导航", "无已知危险", "EPUB 无障碍 1.1",
		"示例无障碍认证中心", "EPUB 无障碍 1.1", "本示例提供公式文本替代",
	} {
		if !tt.HasText(want) {
			t.Fatalf("book info missing %q in %v", want, tt.Texts())
		}
	}
	closeInfo, ok := tt.AccessByRole(ui.RoleButton, "关闭")
	if !ok {
		t.Fatalf("close button missing: %+v", tt.AccessAll())
	}
	clickAccessInfo(tt, closeInfo)
	tt.Frame()
	if app.infoOpen || app.infoData != nil {
		t.Fatalf("book info dialog still open: open=%v data=%+v", app.infoOpen, app.infoData)
	}
	// English localization of the same data.
	app.lang = "en"
	app.openBookInfo(session.Book.ID)
	tt.Frame()
	for _, want := range []string{
		"Book Info", "Accessibility", "Ways of Reading", "Visual", "Read Aloud & Auditory", "Navigation",
		"Hazards", "Conformance", "Alternative Text", "Audio Description", "No Known Hazards",
		"EPUB Accessibility 1.1",
	} {
		if !tt.HasText(want) {
			t.Fatalf("English book info missing %q in %v", want, tt.Texts())
		}
	}
	app.lang = ""
	// Empty accessibility data yields no groups.
	// (buildAccessibilityGroups returns nil for an empty record.)
}

func TestRealAudioBackendOpensGeneratedWAV(t *testing.T) {
	path := t.TempDir() + "/tone.wav"
	if err := writeFile(path, testutil.ToneWAV(0.25, 440)); err != nil {
		t.Fatal(err)
	}
	player, err := (realAudioBackend{}).Open(path, "audio/wav")
	if err != nil {
		t.Fatal(err)
	}
	defer player.Close()
	if dur := player.Duration(); dur < 200*time.Millisecond || dur > 300*time.Millisecond {
		t.Fatalf("WAV duration = %v, want about 250ms", dur)
	}
	player.Seek(100 * time.Millisecond)
	if pos := player.Position(); pos < 80*time.Millisecond || pos > 130*time.Millisecond {
		t.Fatalf("position after seek = %v", pos)
	}
	player.Pause()
}

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}
