package render

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/net/html"
)

// MyGo v0.11.1 media support (audio built in + optional decoders, video via
// ui/video system engines). Only these manifest media types are offered to
// the player; others become placeholder cards.
var supportedAudioTypes = map[string]bool{
	"audio/wav":      true,
	"audio/x-wav":    true,
	"audio/wave":     true,
	"audio/vnd.wave": true,
	"audio/mpeg":     true,
	"audio/mp3":      true,
	"audio/mp4":      true,
	"audio/m4a":      true,
	"audio/x-m4a":    true,
	"audio/aac":      true,
	"audio/ogg":      true,
	"audio/vorbis":   true,
	"audio/flac":     true,
	"audio/x-flac":   true,
}

var supportedVideoTypes = map[string]bool{
	"video/mp4":       true,
	"video/quicktime": true,
	"video/x-m4v":     true,
	"video/mov":       true,
}

// SupportedMediaType reports whether MyGo v0.11.1 can open a resource of
// mediaType for an audio or video element.
func SupportedMediaType(kind, mediaType string) bool {
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if strings.HasPrefix(mediaType, "video/") {
		return kind == "video" && supportedVideoTypes[mediaType]
	}
	return kind == "audio" && supportedAudioTypes[mediaType]
}

func isManifestMediaType(mediaType string) bool {
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	return strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/")
}

func mediaKindMatches(kind, mediaType string) bool {
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if kind == "audio" {
		return strings.HasPrefix(mediaType, "audio/")
	}
	return strings.HasPrefix(mediaType, "video/")
}

func parseNativeMedia(n *html.Node, kind, chapter string, session *Session) *NativeMedia {
	media := &NativeMedia{Kind: kind, Loop: hasNodeAttr(n, "loop")}
	media.Title = strings.TrimSpace(nodeAttr(n, "title"))
	if media.Title == "" {
		media.Title = strings.TrimSpace(nodeAttr(n, "aria-label"))
	}
	if kind == "video" {
		media.PosterAlt = strings.TrimSpace(nodeAttr(n, "alt"))
		if poster := strings.TrimSpace(nodeAttr(n, "poster")); poster != "" && session != nil && session.epub != nil {
			if img, _, _, ok := session.loadNativeImage(chapter, poster); ok && img != nil {
				media.Poster = img
			}
		}
	}
	var sawManifest, sawUnsupported bool
	addSource := func(raw string) {
		if session == nil || session.epub == nil || raw == "" {
			return
		}
		name, ok := resolveEPUBPath(chapter, raw)
		if !ok {
			return
		}
		manifestType := session.epub.MediaType(name)
		if manifestType == "" {
			// Only manifest resources are considered; external/remote and
			// unmanifested files are ignored.
			return
		}
		if !isManifestMediaType(manifestType) || !mediaKindMatches(kind, manifestType) {
			return
		}
		sawManifest = true
		if !SupportedMediaType(kind, manifestType) {
			sawUnsupported = true
			if media.FallbackPath == "" {
				media.FallbackPath = name
				media.FallbackMediaType = strings.ToLower(strings.TrimSpace(manifestType))
			}
			return
		}
		for _, existing := range media.Sources {
			if existing.Path == name {
				return
			}
		}
		media.Sources = append(media.Sources, NativeMediaSource{
			Path:      name,
			MediaType: strings.ToLower(strings.TrimSpace(manifestType)),
			Src:       raw,
		})
	}
	if src := strings.TrimSpace(nodeAttr(n, "src")); src != "" {
		addSource(src)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, "source") {
			addSource(strings.TrimSpace(nodeAttr(c, "src")))
		}
	}
	switch {
	case len(media.Sources) > 0:
		media.FallbackReason = ""
	case sawUnsupported:
		media.FallbackReason = "unsupported-format"
	case !sawManifest:
		media.FallbackReason = "no-resource"
	default:
		media.FallbackReason = "no-resource"
	}
	return media
}

// MediaFile exports a manifest audio/video resource to a session-owned
// temporary file (directory 0700, file 0600) so players that need a path or
// seekable stream can read it. The file is removed when the session closes.
func (s *Session) MediaFile(name string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", "", errSessionClosed
	}
	if s.epub == nil {
		return "", "", errors.New("media is only supported for EPUB")
	}
	mediaType := s.epub.MediaType(name)
	if !isManifestMediaType(mediaType) {
		return "", "", errors.New("not an EPUB media resource")
	}
	if s.mediaFiles == nil {
		s.mediaFiles = make(map[string]string)
	}
	if existing, ok := s.mediaFiles[name]; ok {
		return existing, mediaType, nil
	}
	if s.mediaDir == "" {
		dir, err := os.MkdirTemp("", "emberquire-media-*")
		if err != nil {
			return "", "", err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			_ = os.RemoveAll(dir)
			return "", "", err
		}
		s.mediaDir = dir
	}
	sum := sha256.Sum256([]byte(name))
	ext := strings.ToLower(path.Ext(name))
	if len(ext) > 10 || strings.ContainsAny(ext, "/\\\x00") {
		ext = ""
	}
	outPath := filepath.Join(s.mediaDir, hex.EncodeToString(sum[:8])+ext)
	file, err := os.OpenFile(outPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", "", err
	}
	_, copyErr := s.epub.CopyMedia(name, file)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(outPath)
		if copyErr != nil {
			return "", "", copyErr
		}
		return "", "", closeErr
	}
	s.mediaFiles[name] = outPath
	return outPath, mediaType, nil
}

// OnClose registers a callback to stop/release host resources before the
// session closes its files (for example media players playing temp files).
func (s *Session) OnClose(fn func()) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		go fn()
		return
	}
	s.closeHooks = append(s.closeHooks, fn)
}

func (s *Session) runCloseHooksLocked() {
	for i := len(s.closeHooks) - 1; i >= 0; i-- {
		if fn := s.closeHooks[i]; fn != nil {
			fn()
		}
	}
	s.closeHooks = nil
}
