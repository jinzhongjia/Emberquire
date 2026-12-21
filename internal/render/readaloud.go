package render

import (
	"time"
)

// ReadAloudSegment is one SMIL par resolved to a native block and its audio
// clip. Block is -1 when no block carries the target fragment.
type ReadAloudSegment struct {
	Chapter        int
	Block          int
	Fragment       string
	TextPath       string
	AudioPath      string
	AudioMediaType string
	ClipBegin      time.Duration
	ClipEnd        time.Duration
	HasClipEnd     bool
}

// ReadAloudChapter groups the parsed media-overlay segments of one spine item.
type ReadAloudChapter struct {
	Spine       int
	SMILPath    string
	ActiveClass string
	Segments    []ReadAloudSegment
}

// ReadAloudTimeline compiles every media overlay in spine order into a flat
// block-addressed timeline. ActiveClass carries the manifest's
// media:active-class hint (highlighting uses the reader accent color).
func (s *Session) ReadAloudTimeline() ([]ReadAloudChapter, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return nil, errSessionClosed
	}
	if s.epub == nil {
		return nil, nil
	}
	spineIndex := make(map[string]int, len(s.epub.Spine))
	for i, name := range s.epub.Spine {
		if _, ok := spineIndex[name]; !ok {
			spineIndex[name] = i
		}
	}
	blockAnchors := make(map[int][]NativeBlock)
	blocksFor := func(spine int) []NativeBlock {
		if blocks, ok := blockAnchors[spine]; ok {
			return blocks
		}
		var blocks []NativeBlock
		if spine >= 0 && spine < len(s.epub.Spine) {
			if data, media, err := s.epub.Resource(s.epub.Spine[spine]); err == nil &&
				(media == "application/xhtml+xml" || media == "text/html") {
				blocks, _ = extractNativeWithOptions(data, s.epub.Spine[spine], s, extractOptions{})
			}
		}
		blockAnchors[spine] = blocks
		return blocks
	}
	var timeline []ReadAloudChapter
	for spine := range s.epub.Spine {
		overlay, err := s.epub.MediaOverlayForSpine(spine)
		if err != nil {
			return timeline, err
		}
		if overlay == nil || len(overlay.Pars) == 0 {
			continue
		}
		chapter := ReadAloudChapter{
			Spine:       spine,
			SMILPath:    overlay.SMILPath,
			ActiveClass: overlay.ActiveClass,
		}
		for _, par := range overlay.Pars {
			targetSpine := spine
			if mapped, ok := spineIndex[par.TextPath]; ok {
				targetSpine = mapped
			}
			block := -1
			if par.Fragment != "" {
				for i := range blocksFor(targetSpine) {
					for _, anchor := range blockAnchors[targetSpine][i].Anchors {
						if anchor == par.Fragment {
							block = i
							break
						}
					}
					if block >= 0 {
						break
					}
				}
			} else if len(blocksFor(targetSpine)) > 0 {
				block = 0
			}
			chapter.Segments = append(chapter.Segments, ReadAloudSegment{
				Chapter:        targetSpine,
				Block:          block,
				Fragment:       par.Fragment,
				TextPath:       par.TextPath,
				AudioPath:      par.AudioPath,
				AudioMediaType: par.AudioMediaType,
				ClipBegin:      par.ClipBegin,
				ClipEnd:        par.ClipEnd,
				HasClipEnd:     par.HasClipEnd,
			})
		}
		if len(chapter.Segments) > 0 {
			timeline = append(timeline, chapter)
		}
	}
	return timeline, nil
}
