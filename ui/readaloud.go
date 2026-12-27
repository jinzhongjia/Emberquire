package ui

import (
	"errors"
	"time"

	"emberquire/internal/render"
	"github.com/egoist/mygo/ui"
)

// readAloudEntry is one flattened SMIL par with its target chapter/block.
type readAloudEntry struct {
	Chapter        int
	Segment        render.ReadAloudSegment
	ActiveClass    string
	IndexInChapter int
}

// readAloudController is the deterministic read-aloud state machine. It
// drives a real or fake audio backend, seeks each SMIL par's clip range,
// advances on clipEnd/end-of-file, and calls onSegment so the UI can move
// to the target block/chapter and highlight it.
type readAloudController struct {
	flat         []readAloudEntry
	index        int
	backend      audioBackend
	session      *render.Session
	player       audioPlayer
	playerPath   string
	prepared     bool
	playing      bool
	done         bool
	err          error
	onSegment    func(readAloudEntry)
	hookAttached bool
	closed       bool
}

var errNoReadAloudAudio = errors.New("read-aloud segment has no audio")

func newReadAloudController(timeline []render.ReadAloudChapter, session *render.Session, backend audioBackend, startChapter int) *readAloudController {
	ctrl := &readAloudController{backend: backend, session: session, index: -1}
	for _, chapter := range timeline {
		for i, seg := range chapter.Segments {
			ctrl.flat = append(ctrl.flat, readAloudEntry{
				Chapter:        seg.Chapter,
				Segment:        seg,
				ActiveClass:    chapter.ActiveClass,
				IndexInChapter: i,
			})
		}
	}
	if len(ctrl.flat) > 0 {
		ctrl.index = 0
		for i, entry := range ctrl.flat {
			if entry.Chapter == startChapter {
				ctrl.index = i
				break
			}
		}
	}
	return ctrl
}

func (r *readAloudController) Len() int { return len(r.flat) }

func (r *readAloudController) Index() int {
	if r == nil {
		return -1
	}
	return r.index
}

func (r *readAloudController) Current() (readAloudEntry, bool) {
	if r == nil || r.index < 0 || r.index >= len(r.flat) {
		return readAloudEntry{}, false
	}
	return r.flat[r.index], true
}

func (r *readAloudController) IsPlaying() bool { return r != nil && r.playing }
func (r *readAloudController) Done() bool      { return r != nil && r.done }
func (r *readAloudController) Err() error      { return r.err }

func (r *readAloudController) notify() {
	if r != nil && r.onSegment != nil && r.index >= 0 && r.index < len(r.flat) {
		r.onSegment(r.flat[r.index])
	}
}

func (r *readAloudController) prepareCurrent() error {
	if r == nil || r.closed {
		return errors.New("read-aloud is closed")
	}
	if r.index < 0 || r.index >= len(r.flat) {
		return errors.New("read-aloud at end")
	}
	seg := r.flat[r.index].Segment
	if seg.AudioPath == "" {
		return errNoReadAloudAudio
	}
	if r.session == nil {
		return errors.New("read-aloud has no session")
	}
	if r.player != nil && r.playerPath == seg.AudioPath {
		r.player.Seek(seg.ClipBegin)
		r.prepared = true
		return nil
	}
	if r.player != nil {
		r.player.Pause()
		_ = r.player.Close()
		r.player = nil
	}
	path, mediaType, err := r.session.MediaFile(seg.AudioPath)
	if err != nil {
		return err
	}
	player, err := r.backend.Open(path, mediaType)
	if err != nil {
		return err
	}
	r.player = player
	r.playerPath = seg.AudioPath
	r.player.Seek(seg.ClipBegin)
	r.prepared = true
	if !r.hookAttached {
		r.hookAttached = true
		r.session.OnClose(r.Close)
	}
	return nil
}

// skipToAudio advances from the current entry to the next one carrying audio.
func (r *readAloudController) skipToAudio() bool {
	for i := r.index; i < len(r.flat); i++ {
		if r.flat[i].Segment.AudioPath != "" {
			if i != r.index {
				r.index = i
				r.prepared = false
				r.notify()
			}
			return true
		}
	}
	return false
}

func (r *readAloudController) Play() error {
	if r == nil || r.closed {
		return errors.New("read-aloud is closed")
	}
	if len(r.flat) == 0 {
		return errors.New("read-aloud timeline is empty")
	}
	if r.playing && r.player != nil && r.player.Playing() {
		return nil
	}
	if !r.skipToAudio() {
		r.playing = false
		r.done = true
		return errNoReadAloudAudio
	}
	seg := r.flat[r.index].Segment
	if r.player != nil && r.prepared {
		pos := r.player.Position()
		if seg.HasClipEnd && seg.ClipEnd > seg.ClipBegin && pos >= seg.ClipEnd {
			r.prepared = false
		}
	}
	if !r.prepared {
		if err := r.prepareCurrent(); err != nil {
			r.err = err
			return err
		}
	}
	r.player.Play()
	r.playing = true
	r.done = false
	return nil
}

func (r *readAloudController) Pause() {
	if r == nil {
		return
	}
	if r.player != nil {
		r.player.Pause()
	}
	r.playing = false
}

func (r *readAloudController) Toggle() error {
	if r == nil {
		return errors.New("read-aloud is closed")
	}
	if r.playing {
		r.Pause()
		return nil
	}
	return r.Play()
}

func (r *readAloudController) moveTo(index int) {
	if r == nil || index < 0 || index >= len(r.flat) {
		return
	}
	wasPlaying := r.playing
	r.index = index
	r.prepared = false
	r.done = false
	r.err = nil
	if r.player != nil {
		r.player.Pause()
	}
	if r.onSegment != nil {
		r.onSegment(r.flat[index])
	}
	if wasPlaying {
		r.playing = false
		if err := r.Play(); err != nil {
			// A text-only par (or a failed audio open) while stepping
			// forward: keep the new highlight and stop playback.
			if !errors.Is(err, errNoReadAloudAudio) {
				r.err = err
			}
		}
	}
}

func (r *readAloudController) Next() {
	if r == nil {
		return
	}
	r.moveTo(r.index + 1)
}

func (r *readAloudController) Prev() {
	if r == nil {
		return
	}
	r.moveTo(r.index - 1)
}

func (r *readAloudController) advance() {
	if r.index+1 >= len(r.flat) {
		r.playing = false
		r.done = true
		if r.player != nil {
			r.player.Pause()
		}
		return
	}
	r.moveTo(r.index + 1)
}

// Tick advances clip ranges/ends; the UI calls it each frame while playing.
func (r *readAloudController) Tick() {
	if r == nil || r.closed || !r.playing || r.player == nil {
		return
	}
	entry := r.flat[r.index]
	seg := entry.Segment
	pos := r.player.Position()
	if seg.HasClipEnd && seg.ClipEnd > seg.ClipBegin && pos >= seg.ClipEnd {
		r.advance()
		return
	}
	if !r.player.Playing() {
		r.advance()
	}
}

func (r *readAloudController) Close() {
	if r == nil || r.closed {
		return
	}
	r.closed = true
	r.playing = false
	if r.player != nil {
		r.player.Pause()
		_ = r.player.Close()
		r.player = nil
	}
}

// tickReadAloud runs the state machine once per frame and asks for another
// frame while playback advances.
func (a *App) tickReadAloud() {
	c := ui.Current()
	if a.readAloud == nil {
		return
	}
	a.readAloud.Tick()
	if a.readAloud.IsPlaying() {
		// Ask for a frame later: a rebuild runs this again. Only one request is
		// pending, so other redraws do not pile them up.
		if readAloudTickCancel != nil {
			readAloudTickCancel()
		}
		readAloudTickCancel = c.After(60*time.Millisecond, touch)
	}
}

func (a *App) isReadAloudHighlighted(chapter, block int) bool {
	return a.readAloud != nil && a.readAloudChapter == chapter && a.readAloudBlock == block
}

func (a *App) revealReadAloud(entry readAloudEntry) {
	if a.reader == nil {
		return
	}
	a.readAloudBlock = entry.Segment.Block
	a.readAloudChapter = entry.Chapter
	if a.reader.Position() != entry.Chapter {
		a.navigateReaderTo(entry.Chapter, entry.Segment.Fragment, nil)
		return
	}
	if entry.Segment.Block >= 0 {
		a.pendingLandBlock = entry.Segment.Block
		a.hasLandBlock = true
		a.hasPendingScroll = false
		resetReaderScroll()
	}
}

func (a *App) startReadAloud() {
	if a.reader == nil {
		return
	}
	m := a.bgm()
	timeline, err := a.reader.ReadAloudTimeline()
	if err != nil {
		a.status = m.ReaderReadAloudFailed(err.Error())
		return
	}
	if len(timeline) == 0 {
		a.status = m.ReaderReadAloudEmpty()
		return
	}
	a.stopReadAloud()
	ctrl := newReadAloudController(timeline, a.reader, a.audioBackendImpl(), a.reader.Position())
	a.readAloud = ctrl
	ctrl.onSegment = a.revealReadAloud
	if cur, ok := ctrl.Current(); ok {
		a.revealReadAloud(cur)
	}
	if err := ctrl.Play(); err != nil {
		a.status = m.ReaderReadAloudFailed(err.Error())
		a.stopReadAloud()
		return
	}
	a.status = m.ReaderReadAloudPlaying()
}

func (a *App) stopReadAloud() {
	if readAloudTickCancel != nil {
		readAloudTickCancel()
		readAloudTickCancel = nil
	}
	if a.readAloud != nil {
		a.readAloud.Close()
		a.readAloud = nil
	}
	a.readAloudBlock = -1
	a.readAloudChapter = -1
}

func (a *App) toggleReadAloud() {
	if a.readAloud != nil {
		a.stopReadAloud()
		a.status = a.bgm().ReaderReadAloudStopped()
		return
	}
	a.startReadAloud()
}
