package ui

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"emberquire/internal/render"
	"emberquire/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	mygovideo "github.com/egoist/mygo/ui/video"
)

// videoHandle abstracts MyGo's system video player so tests can supply a
// deterministic fake; the real implementation wraps *ui.VideoPlayer.
type videoHandle interface {
	Element(w, h float32) ui.Element
	Play()
	Pause()
	Seek(time.Duration)
	Position() time.Duration
	Duration() time.Duration
	Playing() bool
	Ended() bool
	Ready() bool
	Err() error
	Close()
}

type realVideoHandle struct {
	player *ui.VideoPlayer
}

func openRealVideo(path string) (videoHandle, error) {
	player, err := mygovideo.Open(path)
	if err != nil {
		return nil, err
	}
	return &realVideoHandle{player: player}, nil
}

func (v *realVideoHandle) Element(w, h float32) ui.Element {
	return ui.Video(v.player).Fit(ui.Contain).Style(style.Width(w), style.Height(h))
}
func (v *realVideoHandle) Play()                   { v.player.Play() }
func (v *realVideoHandle) Pause()                  { v.player.Pause() }
func (v *realVideoHandle) Seek(d time.Duration)    { v.player.Seek(d) }
func (v *realVideoHandle) Position() time.Duration { return v.player.Position() }
func (v *realVideoHandle) Duration() time.Duration { return v.player.Duration() }
func (v *realVideoHandle) Playing() bool           { return v.player.Playing() }
func (v *realVideoHandle) Ended() bool             { return v.player.Ended() }
func (v *realVideoHandle) Ready() bool             { return v.player.Ready() }
func (v *realVideoHandle) Err() error              { return v.player.Err() }
func (v *realVideoHandle) Close()                  { v.player.Close() }

// mediaBlockState keeps one rendered audio/video element's playback state
// across frames. It survives page turns within a session and is closed when
// the book closes.
type mediaBlockState struct {
	key           string
	kind          string
	title         string
	sources       []render.NativeMediaSource
	srcIdx        int
	path          string
	mediaType     string
	fallbackPath  string
	fallbackType  string
	fallbackCause string
	openErr       error
	posterSrc     ui.ImageSource
	audio         audioPlayer
	video         videoHandle
	audioFailed   bool
	videoFailed   bool
	playing       bool
	duration      time.Duration
	current       time.Duration
	slider        float64
	hookOnce      bool
	closed        bool
}

func (st *mediaBlockState) close() {
	if st == nil || st.closed {
		return
	}
	st.closed = true
	if st.audio != nil {
		_ = st.audio.Close()
		st.audio = nil
	}
	if st.video != nil {
		st.video.Close()
		st.video = nil
	}
	st.playing = false
}

func (a *App) audioBackendImpl() audioBackend {
	if a.audioEngine != nil {
		return a.audioEngine
	}
	return realAudioBackend{}
}

func (a *App) videoOpenerImpl() func(string) (videoHandle, error) {
	if a.openVideo != nil {
		return a.openVideo
	}
	return openRealVideo
}

func (a *App) mediaStateFor(session *render.Session, key string, block render.NativeBlock, media *render.NativeMedia) *mediaBlockState {
	if a.mediaStates == nil {
		a.mediaStates = make(map[string]*mediaBlockState)
	}
	if st, ok := a.mediaStates[key]; ok && !st.closed {
		return st
	}
	st := &mediaBlockState{
		key:           key,
		kind:          block.Kind,
		title:         media.Title,
		sources:       append([]render.NativeMediaSource(nil), media.Sources...),
		fallbackPath:  media.FallbackPath,
		fallbackType:  media.FallbackMediaType,
		fallbackCause: media.FallbackReason,
	}
	if media.Poster != nil {
		st.posterSrc = ui.NewBitmap(media.Poster)
	}
	a.mediaStates[key] = st
	if session != nil && !st.hookOnce {
		st.hookOnce = true
		session.OnClose(st.close)
	}
	return st
}

func (a *App) stopAllMedia() {
	for key, st := range a.mediaStates {
		st.close()
		delete(a.mediaStates, key)
	}
}

func (a *App) openAudioState(session *render.Session, st *mediaBlockState) {
	if st.audio != nil || st.audioFailed || st.closed {
		return
	}
	backend := a.audioBackendImpl()
	for st.srcIdx < len(st.sources) {
		src := st.sources[st.srcIdx]
		tempPath, mediaType, err := session.MediaFile(src.Path)
		if err != nil {
			st.openErr = err
			st.srcIdx++
			continue
		}
		player, err := backend.Open(tempPath, mediaType)
		if err != nil {
			st.openErr = err
			st.srcIdx++
			continue
		}
		st.audio = player
		st.path, st.mediaType = src.Path, mediaType
		st.duration = player.Duration()
		st.openErr = nil
		return
	}
	st.audioFailed = true
	st.fallbackCause = "open-failed"
	if st.fallbackPath == "" && len(st.sources) > 0 {
		st.fallbackPath = st.sources[0].Path
		st.fallbackType = st.sources[0].MediaType
	}
}

func (a *App) openVideoState(session *render.Session, st *mediaBlockState) {
	if st.video != nil || st.videoFailed || st.closed {
		return
	}
	opener := a.videoOpenerImpl()
	for st.srcIdx < len(st.sources) {
		src := st.sources[st.srcIdx]
		tempPath, mediaType, err := session.MediaFile(src.Path)
		if err != nil {
			st.openErr = err
			st.srcIdx++
			continue
		}
		handle, err := opener(tempPath)
		if err != nil {
			st.openErr = err
			st.srcIdx++
			continue
		}
		// Never autoplay: a freshly opened player starts paused until the
		// user presses play.
		handle.Pause()
		st.video = handle
		st.path, st.mediaType = src.Path, mediaType
		st.duration = handle.Duration()
		st.openErr = nil
		return
	}
	st.videoFailed = true
	st.fallbackCause = "open-failed"
	if st.fallbackPath == "" && len(st.sources) > 0 {
		st.fallbackPath = st.sources[0].Path
		st.fallbackType = st.sources[0].MediaType
	}
}

func formatMediaTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Second)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func mediaFileURL(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String()
}

// renderMediaBlock draws a native audio/video card or a graceful fallback
// placeholder with system-player export.
func (a *App) renderMediaBlock(session *render.Session, block render.NativeBlock, key string, base float32, family string, fg, muted, accent style.Color) ui.Element {
	m := a.m()
	media := block.Media
	if media == nil {
		return ui.Box()
	}
	st := a.mediaStateFor(session, key, block, media)
	kindLabel := m.MediaAudioLabel()
	if block.Kind == "video" {
		kindLabel = m.MediaVideoLabel()
	}
	title := strings.TrimSpace(media.Title)
	if title == "" {
		title = kindLabel
	}
	if block.Kind == "audio" && st.fallbackCause == "" {
		a.openAudioState(session, st)
	}
	if st.fallbackCause == "" && block.Kind == "video" && st.video == nil && st.videoFailed {
		st.fallbackCause = "open-failed"
	}
	if st.video != nil {
		if err := st.video.Err(); err != nil {
			st.openErr = err
			st.fallbackCause = "open-failed"
			st.video.Close()
			st.video = nil
		}
	}
	if st.fallbackCause != "" {
		return a.renderMediaFallback(session, st, block, kindLabel, title, base, family, fg, muted, accent, m)
	}
	if block.Kind == "video" {
		return a.renderVideoCard(session, st, block, title, base, family, fg, muted, accent, m)
	}
	return a.renderAudioCard(session, st, block, title, base, family, fg, muted, accent, m)
}

func (a *App) renderMediaFallback(session *render.Session, st *mediaBlockState, block render.NativeBlock, kindLabel, title string, base float32, family string, fg, muted, accent style.Color, m locales.Messages) ui.Element {
	c := ui.Current()
	reason := m.MediaFallbackUnsupported()
	switch st.fallbackCause {
	case "no-resource":
		reason = m.MediaFallbackNoResource()
	case "open-failed":
		if st.openErr != nil {
			reason = m.MediaFallbackOpenFailed(st.openErr.Error())
		} else {
			reason = m.MediaFallbackOpenFailed("")
		}
	}
	fallbackPath := st.fallbackPath
	fallbackType := st.fallbackType
	// TODO(mygo 1.0): .Padding(max(float32(8), block.MarginTop)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(fg.Alpha(0.05)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(fg.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().
		Style(style.Width(style.Fill), style.Padding(max(float32(8), block.MarginTop), 14, max(float32(8), block.MarginBottom), 14), style.Gap(8), style.Background(fg.Alpha(0.05)), style.BorderWidth(1), style.BorderColor(fg.Alpha(0.14)), style.Radius(10)).
		Role(ui.RoleGroup).
		Label(kindLabel + ": " + title).
		Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
				ui.Text(kindLabel).Style(style.FontSize(base*0.82), style.FontWeight(600), style.TextColor(accent))
				ui.Text(title).Style(style.FontSize(base*0.86), style.FontWeight(500), style.TextColor(fg), style.Grow(1), style.SingleLine(true))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if st.duration > 0 {
					ui.Text(formatMediaTime(st.duration)).Style(style.FontSize(base*0.75), style.TextColor(muted))
				}
			})
			ui.Text(reason).Style(style.FontSize(base*0.78), style.TextColor(muted), style.LineHeight(1.45), style.Width(style.Fill))
			openBtn := ui.ButtonBase().
				Key("media-open-"+st.key).
				Label(m.MediaOpenSystem()).
				Disabled(session == nil || fallbackPath == "").
				Style(style.FontSize(base*0.8), style.Padding(5, 10), style.Radius(7))
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			openBtn.Background(accent.Alpha(0.14))
			openBtn.Children(func() {
				ui.Text(m.MediaOpenSystem()).Style(style.FontSize(base*0.8), style.FontWeight(500), style.TextColor(accent))
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if openBtn.Clicked() && session != nil && fallbackPath != "" {
				if path, _, err := session.MediaFile(fallbackPath); err == nil {
					_ = fallbackType
					c.OpenURL(mediaFileURL(path))
				} else {
					a.status = m.MediaFallbackOpenFailed(err.Error())
				}
			}
		})
}

func (a *App) mediaCardChrome(block render.NativeBlock, kindLabel, title string, base float32, fg, accent style.Color, build func()) ui.Element {
	// TODO(mygo 1.0): .Padding(max(float32(8), block.MarginTop)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(fg.Alpha(0.04)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(fg.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().
		Style(style.Width(style.Fill), style.Padding(max(float32(8), block.MarginTop), 12, max(float32(8), block.MarginBottom), 12), style.Gap(8), style.Background(fg.Alpha(0.04)), style.BorderWidth(1), style.BorderColor(fg.Alpha(0.12)), style.Radius(10)).
		Role(ui.RoleGroup).
		Label(kindLabel + ": " + title).
		Children(build)
}

func (a *App) mediaControlRow(session *render.Session, st *mediaBlockState, block render.NativeBlock, base float32, fg, muted, accent style.Color, m locales.Messages, toggle func()) {
	c := ui.Current()
	playLabel := m.MediaPlay()
	if st.playing {
		playLabel = m.MediaPause()
	}
	playBtn := ui.ButtonBase().Key("media-play-"+st.key).Label(playLabel).Tooltip(playLabel).Role(ui.RoleButton).Style(style.Width(32), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(7))
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	playBtn.Background(accent.Alpha(0.14))
	playBtn.Children(func() {
		glyph := "▶"
		if st.playing {
			glyph = "⏸"
		}
		ui.Text(glyph).Style(style.FontSize(base*0.82), style.FontWeight(600), style.TextColor(accent))
	})
	playBtn.OnClick(func() {
		defer touch()
		toggle()
	})
	durSec := st.duration.Seconds()
	if durSec <= 0 {
		durSec = 1
	}
	if st.slider > durSec {
		st.slider = durSec
	}
	if st.slider < 0 {
		st.slider = 0
	}
	// TODO(mygo 1.0): ui.Slider takes a signal in 1.0, not a pointer: keep st.slider in a *ui.Signal and pass it
	slider := ui.Slider(&st.slider, 0, durSec).Label(m.MediaPosition()).Style(style.Grow(1))
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	if slider.Changed() && st.duration > 0 {
		target := time.Duration(st.slider * float64(time.Second))
		if st.audio != nil {
			st.audio.Seek(target)
		}
		if st.video != nil {
			st.video.Seek(target)
		}
	}
	ui.Text(formatMediaTime(st.current)+" / "+formatMediaTime(st.duration)).Style(style.FontSize(base*0.74), style.TextColor(muted))
	if st.playing {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(80 * time.Millisecond)
	}
}

func (a *App) renderAudioCard(session *render.Session, st *mediaBlockState, block render.NativeBlock, title string, base float32, family string, fg, muted, accent style.Color, m locales.Messages) ui.Element {
	if st.audio != nil {
		pos := st.audio.Position()
		if dur := st.audio.Duration(); dur > 0 {
			st.duration = dur
		}
		if st.playing && !st.audio.Playing() && (st.duration <= 0 || pos >= st.duration-30*time.Millisecond) {
			st.playing = false
		}
		st.current = pos
		if st.duration > 0 {
			st.slider = pos.Seconds()
		}
	}
	return a.mediaCardChrome(block, m.MediaAudioLabel(), title, base, fg, accent, func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			ui.Text(title).Style(style.FontSize(base*0.9), style.FontWeight(600), style.TextColor(fg), style.Grow(1), style.SingleLine(true))
			ui.Text(m.MediaAudioLabel()).Style(style.FontSize(base*0.72), style.TextColor(muted))
		})
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			a.mediaControlRow(session, st, block, base, fg, muted, accent, m, func() {
				if st.audio == nil {
					a.openAudioState(session, st)
				}
				if st.audio == nil {
					return
				}
				if st.playing {
					st.audio.Pause()
					st.playing = false
					return
				}
				if st.duration > 0 && st.audio.Position() >= st.duration-20*time.Millisecond {
					st.audio.Seek(0)
				}
				st.audio.Play()
				st.playing = true
			})
		})
	})
}

func (a *App) renderVideoCard(session *render.Session, st *mediaBlockState, block render.NativeBlock, title string, base float32, family string, fg, muted, accent style.Color, m locales.Messages) ui.Element {
	if st.video != nil {
		pos := st.video.Position()
		if dur := st.video.Duration(); dur > 0 {
			st.duration = dur
		}
		if st.playing && !st.video.Playing() && (st.video.Ended() || (st.duration > 0 && pos >= st.duration-40*time.Millisecond)) {
			st.playing = false
		}
		st.current = pos
		if st.duration > 0 {
			st.slider = pos.Seconds()
		}
	}
	videoW := min(float32(520), max(float32(220), base*0+340))
	videoH := videoW * 9 / 16
	return a.mediaCardChrome(block, m.MediaVideoLabel(), title, base, fg, accent, func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			ui.Text(title).Style(style.FontSize(base*0.9), style.FontWeight(600), style.TextColor(fg), style.Grow(1), style.SingleLine(true))
			ui.Text(m.MediaVideoLabel()).Style(style.FontSize(base*0.72), style.TextColor(muted))
		})
		// Picture area: system video when opened/ready, otherwise poster or
		// a neutral placeholder. Video never autoplays.
		showPlayer := st.video != nil && (st.video.Ready() || st.playing)
		ui.Row().Style(style.Width(style.Fill)).Children(func() {
			if showPlayer {
				el := st.video.Element(videoW, videoH)
				el.Label(title).Role(ui.RoleImage)
				return
			}
			// TODO(mygo 1.0): .Size(videoW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(fg.Alpha(0.10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			box := ui.Box().Style(style.Width(videoW), style.Height(videoH), style.Radius(8), style.Overflow(style.Clip), style.Background(fg.Alpha(0.10))).Role(ui.RoleImage)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if st.posterSrc != nil {
				posterLabel := strings.TrimSpace(block.Media.PosterAlt)
				if posterLabel == "" {
					posterLabel = title
				}
				box.Label(posterLabel).Tooltip(posterLabel)
				box.Children(func() {
					// TODO(mygo 1.0): .Size(videoW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Image(st.posterSrc).Fit(ui.Cover).Style(style.Width(videoW), style.Height(videoH))
				})
			} else {
				box.Label(m.MediaVideoLabel() + ": " + title)
				box.Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(4)).Children(func() {
						ui.Text("▶").Style(style.FontSize(22), style.TextColor(accent))
						ui.Text(m.MediaVideoLabel()).Style(style.FontSize(base*0.78), style.TextColor(muted))
					})
				})
			}
		})
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			a.mediaControlRow(session, st, block, base, fg, muted, accent, m, func() {
				if st.video == nil {
					a.openVideoState(session, st)
					if st.video == nil {
						return
					}
				}
				if st.playing {
					st.video.Pause()
					st.playing = false
					return
				}
				if st.video.Ended() {
					st.video.Seek(0)
				}
				st.video.Play()
				st.playing = true
			})
		})
	})
}
