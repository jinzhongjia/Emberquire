package render

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font/sfnt"
)

// MyGo's font registration is process-global with no unregister API; see
// https://github.com/egoist/mygo/issues/4224 (request for UnregisterFont or
// releasable registration handles). Once upstream supports it (after a
// separately validated MyGo upgrade), embedded fonts should be released when
// a book closes instead of relying only on this byte budget.
const (
	maxEmbeddedFontBytes      = 16 << 20
	maxEmbeddedFontTotalBytes = 128 << 20
)

// FontBackend is the host's font facility. The desktop UI backs it with
// MyGo's process-global ui.RegisterFont and ui.FontFamilies.
type FontBackend interface {
	RegisterFont(data []byte, family string) error
	HasFontFamily(name string) bool
}

var (
	errFontTooLarge     = errors.New("font exceeds size limit")
	errWOFF2Unsupported = errors.New("WOFF2 is not supported")
)

// embeddedFontRegistry tracks the process-wide bytes of embedded fonts
// handed to the host. MyGo fonts cannot be unregistered, so the budget
// never decreases.
type embeddedFontRegistry struct {
	mu    sync.Mutex
	used  int64
	limit int64
	done  map[string]bool
}

func newEmbeddedFontRegistry(limit int64) *embeddedFontRegistry {
	return &embeddedFontRegistry{limit: limit, done: map[string]bool{}}
}

var appFontRegistry = newEmbeddedFontRegistry(maxEmbeddedFontTotalBytes)

// register hands one validated sfnt font to the host under family. The
// same family and data registered before is a no-op and costs no budget.
func (r *embeddedFontRegistry) register(backend FontBackend, family string, data []byte) bool {
	if backend == nil || family == "" || len(data) == 0 || len(data) > maxEmbeddedFontBytes {
		return false
	}
	sum := sha256.Sum256(data)
	key := family + "\x00" + hex.EncodeToString(sum[:])
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done[key] {
		return true
	}
	if r.limit <= 0 || r.used+int64(len(data)) > r.limit {
		return false
	}
	if err := backend.RegisterFont(data, family); err != nil {
		return false
	}
	r.used += int64(len(data))
	r.done[key] = true
	return true
}

func (r *embeddedFontRegistry) usedBytes() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.used
}

func isHexString(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func bookFontPrefix(bookID string) string {
	clean := strings.ToLower(strings.TrimSpace(bookID))
	if len(clean) == 64 && isHexString(clean) {
		return clean[:12]
	}
	sum := sha256.Sum256([]byte(bookID))
	return hex.EncodeToString(sum[:])[:12]
}

// normalizeFontFamilyName turns a CSS family name into the suffix of a
// MyGo-registered family name: case-folded, whitespace collapsed to '-',
// punctuation reduced to '-' and bounded in length.
func normalizeFontFamilyName(name string) string {
	name = strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(name), `"'`)))
	var b strings.Builder
	dash := false
	count := 0
	for _, r := range name {
		if count >= 64 {
			break
		}
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			b.WriteRune(r)
			dash = false
			count++
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
				count++
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "font"
	}
	return out
}

// RegisteredFontFamily is the isolated MyGo family name for one book's
// @font-face family.
func RegisteredFontFamily(bookID, family string) string {
	return "eq-" + bookFontPrefix(bookID) + "-" + normalizeFontFamilyName(family)
}

func genericFontFamily(name string) string {
	switch strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(name), `"'`))) {
	case "serif", "ui-serif":
		return "serif"
	case "sans-serif", "ui-sans-serif":
		return "sans-serif"
	case "monospace", "ui-monospace":
		return "monospace"
	case "system-ui", "-apple-system", "blinkmacsystemfont":
		return "system-ui"
	case "cursive", "fantasy":
		// MyGo has no cursive/fantasy generic; serif is the closest
		// installed fallback.
		return "serif"
	}
	return ""
}

func allowedFontMedia(media string) bool {
	switch strings.ToLower(strings.TrimSpace(media)) {
	case "font/ttf", "font/otf", "font/woff", "font/woff2", "font/collection", "font/sfnt",
		"application/font-sfnt", "application/font-woff", "application/font-woff2",
		"application/font-ttf", "application/font-otf", "application/vnd.ms-opentype",
		"application/x-font-ttf", "application/x-font-truetype", "application/x-font-opentype",
		"application/x-font-woff", "application/x-font-woff2":
		return true
	}
	return false
}

func supportedFontFormatHint(hint string) bool {
	switch strings.ToLower(strings.TrimSpace(hint)) {
	case "", "truetype", "opentype", "ttf", "otf", "woff", "woff1", "sfnt", "collection", "ttc":
		return true
	}
	return false
}

func fontFacesSignature(faces []cssFontFace) string {
	var b strings.Builder
	for _, face := range faces {
		b.WriteString(face.BasePath)
		b.WriteByte('|')
		b.WriteString(normalizeFontFamilyName(face.Family))
		b.WriteByte('|')
		b.WriteString(face.Weight)
		b.WriteByte('|')
		b.WriteString(face.Style)
		b.WriteByte('|')
		b.WriteString(face.UnicodeRange)
		for _, src := range face.SrcList {
			b.WriteByte('|')
			b.WriteString(src.Kind)
			b.WriteByte('=')
			b.WriteString(src.Value)
			b.WriteByte(':')
			b.WriteString(src.Format)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// loadFontResource reads a relative url() font resource from the EPUB
// manifest. The bytes are deobfuscated by Publication.Resource.
func (s *Session) loadFontResource(basePath, raw string) ([]byte, bool) {
	if s == nil || s.epub == nil || len(raw) == 0 || len(raw) > 4096 {
		return nil, false
	}
	name, ok := resolveEPUBPath(basePath, raw)
	if !ok {
		return nil, false
	}
	media := s.epub.MediaType(name)
	if media == "" || !allowedFontMedia(media) {
		return nil, false
	}
	data, media, err := s.epub.Resource(name)
	if err != nil || !allowedFontMedia(media) || len(data) == 0 || len(data) > maxEmbeddedFontBytes {
		return nil, false
	}
	return data, true
}

// decodeEmbeddedFont converts TTF/OTF/TTC or WOFF 1.0 to sfnt bytes and
// validates the result with golang.org/x/image/font/sfnt. WOFF2 is
// rejected cleanly so callers can try the next src.
func decodeEmbeddedFont(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty font")
	}
	if len(data) > maxEmbeddedFontBytes {
		return nil, errFontTooLarge
	}
	out := data
	switch {
	case bytes.HasPrefix(data, []byte("wOFF")):
		decoded, err := decodeWOFF(data)
		if err != nil {
			return nil, err
		}
		out = decoded
	case bytes.HasPrefix(data, []byte("wOF2")):
		return nil, errWOFF2Unsupported
	case bytes.HasPrefix(data, []byte("ttcf")),
		bytes.HasPrefix(data, []byte{0x00, 0x01, 0x00, 0x00}),
		bytes.HasPrefix(data, []byte("OTTO")),
		bytes.HasPrefix(data, []byte("true")):
		// Supported sfnt directly.
	default:
		return nil, errors.New("unrecognized font format")
	}
	if len(out) > maxEmbeddedFontBytes {
		return nil, errFontTooLarge
	}
	if !validateSFNT(out) {
		return nil, errors.New("invalid sfnt font")
	}
	return out, nil
}

func validateSFNT(data []byte) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	if len(data) < 12 || len(data) > maxEmbeddedFontBytes {
		return false
	}
	switch string(data[:4]) {
	case "ttcf":
		collection, err := sfnt.ParseCollection(data)
		if err != nil || collection.NumFonts() == 0 {
			return false
		}
		for i := 0; i < collection.NumFonts(); i++ {
			font, err := collection.Font(i)
			if err != nil || font.NumGlyphs() <= 0 {
				return false
			}
		}
		return true
	case "\x00\x01\x00\x00", "OTTO", "true":
		font, err := sfnt.Parse(data)
		if err != nil || font.NumGlyphs() <= 0 {
			return false
		}
		return true
	}
	return false
}

// resolveFontStack resolves a CSS font-family declaration to a family MyGo
// can use: the first available @font-face family in this book (registered
// under its isolated name), then a generic family, then "" for the user's
// reader font.
func (s *Session) resolveFontStack(sheet *cssSheet, raw string) string {
	if s == nil {
		return raw
	}
	if !s.publisherFonts {
		return ""
	}
	for _, part := range splitTopLevel(raw, ',') {
		candidate := strings.TrimSpace(part)
		candidate = strings.Trim(candidate, `"'`)
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		key := normalizeFontFamilyName(candidate)
		faces := sheet.fontFacesFor(key)
		if len(faces) > 0 {
			if family := s.resolveBookFontFamily(key, faces); family != "" {
				return family
			}
			continue
		}
		if generic := genericFontFamily(candidate); generic != "" {
			return generic
		}
	}
	return ""
}

func (sheet *cssSheet) fontFacesFor(key string) []cssFontFace {
	var faces []cssFontFace
	for _, face := range sheet.fontFaces {
		if normalizeFontFamilyName(face.Family) == key {
			faces = append(faces, face)
		}
	}
	return faces
}

func (s *Session) resolveBookFontFamily(key string, faces []cssFontFace) string {
	sig := fontFacesSignature(faces)
	cacheKey := key + "\x00" + sig
	s.fontMu.Lock()
	defer s.fontMu.Unlock()
	if s.fontFamilies == nil {
		s.fontFamilies = map[string]string{}
	}
	if s.fontRegistered == nil {
		s.fontRegistered = map[string]string{}
	}
	if result, ok := s.fontFamilies[cacheKey]; ok {
		return result
	}
	backend := s.fontBackend
	registeredName := RegisteredFontFamily(s.Book.ID, key)
	localName := ""
	for _, face := range faces {
		faceDone := false
		for _, src := range face.SrcList {
			if faceDone {
				break
			}
			switch src.Kind {
			case "local":
				if backend != nil && backend.HasFontFamily(src.Value) {
					if localName == "" {
						localName = src.Value
					}
					faceDone = true
				}
			case "url":
				if !supportedFontFormatHint(src.Format) {
					continue
				}
				data, ok := s.loadFontResource(face.BasePath, src.Value)
				if !ok {
					continue
				}
				sfntData, err := decodeEmbeddedFont(data)
				if err != nil {
					continue
				}
				if backend != nil && appFontRegistry.register(backend, registeredName, sfntData) {
					s.fontRegistered[key] = registeredName
					faceDone = true
				}
			}
		}
	}
	result := ""
	if name := s.fontRegistered[key]; name != "" {
		result = name
	} else if localName != "" {
		result = localName
	}
	s.fontFamilies[cacheKey] = result
	return result
}

// SetFontBackend installs the host font facility used for lazy embedded
// font registration. It invalidates per-session family resolution cache
// (fonts already registered stay registered in the host).
func (s *Session) SetFontBackend(backend FontBackend) {
	s.fontMu.Lock()
	defer s.fontMu.Unlock()
	s.fontBackend = backend
	s.fontFamilies = nil
}

// SetPublisherFonts toggles the local reader.publisher_fonts setting for
// native pages.
func (s *Session) SetPublisherFonts(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publisherFonts = on
}

// PublisherFonts reports whether book-declared fonts are used.
func (s *Session) PublisherFonts() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.publisherFonts
}
