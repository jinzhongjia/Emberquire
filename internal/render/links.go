package render

import (
	"bytes"
	"errors"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// resolveLinkTarget parses an EPUB href into an internal spine link or an
// external http/https URL. Relative paths, ../ traversal within the
// publication and fragment-only links are resolved against chapter. Any
// other scheme (javascript:, data:, mailto:, file:, ...) is dropped.
func resolveLinkTarget(chapter, raw string, spine map[string]int) (NativeLink, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return NativeLink{}, false
	}
	ref, err := url.Parse(raw)
	if err != nil || strings.ContainsAny(raw, "\\\x00") {
		return NativeLink{}, false
	}
	scheme := strings.ToLower(ref.Scheme)
	if scheme == "http" || scheme == "https" {
		if ref.Host == "" {
			return NativeLink{}, false
		}
		return NativeLink{External: true, URL: raw}, true
	}
	if scheme != "" || ref.Host != "" {
		return NativeLink{}, false
	}
	name := chapter
	if ref.Path != "" {
		p := ref.Path
		if unescaped, uerr := url.PathUnescape(p); uerr == nil {
			p = unescaped
		}
		if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
			return NativeLink{}, false
		}
		baseDir := path.Dir(chapter)
		if baseDir == "." {
			baseDir = ""
		}
		joined := path.Clean(path.Join(baseDir, p))
		if !fs.ValidPath(joined) || joined == "." || strings.HasPrefix(joined, "..") {
			return NativeLink{}, false
		}
		name = joined
	}
	if spine == nil {
		return NativeLink{}, false
	}
	index, ok := spine[name]
	if !ok {
		return NativeLink{}, false
	}
	return NativeLink{Spine: index, Fragment: ref.Fragment}, true
}

func attrFold(n *html.Node, key string) string {
	if n == nil || n.Type != html.ElementNode {
		return ""
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func attrFoldParts(n *html.Node, key string) string {
	if n == nil || n.Type != html.ElementNode {
		return ""
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) || strings.EqualFold(a.Namespace, "epub") && strings.EqualFold(a.Key, strings.TrimPrefix(key, "epub:")) {
			return a.Val
		}
	}
	return ""
}

func epubTypeTokens(n *html.Node) map[string]bool {
	tokens := make(map[string]bool)
	for _, token := range strings.Fields(strings.ToLower(attrFoldParts(n, "epub:type"))) {
		tokens[token] = true
	}
	return tokens
}

func roleTokens(n *html.Node) map[string]bool {
	tokens := make(map[string]bool)
	for _, token := range strings.Fields(strings.ToLower(attrFold(n, "role"))) {
		tokens[token] = true
	}
	return tokens
}

func hasAnyToken(tokens map[string]bool, names ...string) bool {
	for _, name := range names {
		if tokens[name] {
			return true
		}
	}
	return false
}

func isNoteReferenceSource(n *html.Node) bool {
	if hasAnyToken(epubTypeTokens(n), "noteref") {
		return true
	}
	return hasAnyToken(roleTokens(n), "doc-noteref")
}

func isNoteTarget(n *html.Node) bool {
	return hasAnyToken(epubTypeTokens(n), "footnote", "endnote", "rearnote") ||
		hasAnyToken(roleTokens(n), "doc-footnote", "doc-endnote")
}

func isFootnoteAside(n *html.Node) bool {
	if n == nil || n.Type != html.ElementNode || strings.ToLower(n.Data) != "aside" {
		return false
	}
	return isNoteTarget(n)
}

func containsTag(n *html.Node, tag string) bool {
	if n == nil {
		return false
	}
	if n.Type == html.ElementNode && strings.EqualFold(n.Data, tag) {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if containsTag(c, tag) {
			return true
		}
	}
	return false
}

func hasAncestorTag(ancestors []*html.Node, tag string) bool {
	for _, a := range ancestors {
		if a != nil && a.Type == html.ElementNode && strings.EqualFold(a.Data, tag) {
			return true
		}
	}
	return false
}

func isFootnoteMarker(text string) bool {
	text = strings.TrimSpace(text)
	text = strings.Trim(text, "[]()（）")
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	runes := []rune(text)
	if len(runes) > 16 {
		return false
	}
	allDigits := true
	allRoman := true
	allSymbols := true
	for _, r := range runes {
		if !unicode.IsDigit(r) {
			allDigits = false
		}
		if !strings.ContainsRune("ivxlcdm", unicode.ToLower(r)) {
			allRoman = false
		}
		if !strings.ContainsRune("*†‡§¶¹²³⁴⁵⁶⁷⁸⁹⁰", r) {
			allSymbols = false
		}
	}
	return allDigits || allRoman || allSymbols
}

func findElementByID(root *html.Node, id string) *html.Node {
	if root == nil || id == "" {
		return nil
	}
	if root.Type == html.ElementNode {
		if attrFold(root, "id") == id || attrFold(root, "xml:id") == id {
			return root
		}
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if found := findElementByID(c, id); found != nil {
			return found
		}
	}
	return nil
}

func collectNodeIDs(n *html.Node) []string {
	if n == nil {
		return nil
	}
	var ids []string
	seen := make(map[string]bool)
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			for _, key := range []string{"id", "xml:id"} {
				if id := strings.TrimSpace(attrFold(node, key)); id != "" && !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return ids
}

func selfIDs(n *html.Node) []string {
	if n == nil || n.Type != html.ElementNode {
		return nil
	}
	for _, key := range []string{"id", "xml:id"} {
		if id := strings.TrimSpace(attrFold(n, key)); id != "" {
			return []string{id}
		}
	}
	return nil
}

func mergeAnchors(groups ...[]string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, group := range groups {
		for _, id := range group {
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

func noteTargetShort(target *html.Node) bool {
	if target == nil {
		return false
	}
	text := strings.TrimSpace(collapseSpace(rawText(target)))
	if text == "" {
		return false
	}
	return len([]rune(text)) <= 300
}

// extractOptions controls optional parts of native block extraction.
type extractOptions struct {
	// includeNoteAsides extracts footnote/endnote asides instead of
	// skipping them from the body flow (used for footnote popups).
	includeNoteAsides bool
	// fixedWidth/fixedHeight, when fixedWidth > 0, switch extraction to
	// fixed-layout mode: absolute/fixed positioned elements are resolved
	// into viewport coordinates and blocks are sorted by z-index.
	fixedWidth  float32
	fixedHeight float32
	fixed       bool
	cfi         *cfiCollector
}

func newSpineIndex(session *Session) map[string]int {
	if session == nil || session.epub == nil {
		return nil
	}
	index := make(map[string]int, len(session.epub.Spine))
	for i, name := range session.epub.Spine {
		if _, exists := index[name]; !exists {
			index[name] = i
		}
	}
	return index
}

func (s *Session) parseSpineDoc(index int) *html.Node {
	if s == nil || s.epub == nil || index < 0 || index >= len(s.epub.Spine) {
		return nil
	}
	data, media, err := s.epub.Resource(s.epub.Spine[index])
	if err != nil || (media != "application/xhtml+xml" && media != "text/html") {
		return nil
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return doc
}

func (s *Session) textSourceLocked(index int) ([]byte, string, error) {
	if s.closed {
		return nil, "", errSessionClosed
	}
	if index < 0 || index >= s.Count {
		return nil, "", errPageOutside
	}
	switch {
	case s.text != nil:
		data, err := s.text.HTML(index)
		return data, "", err
	case s.mobi != nil:
		if index >= len(s.mobi.Sections) {
			return nil, "", errPageOutside
		}
		return []byte(s.mobi.Sections[index].HTML), "", nil
	case s.epub != nil:
		if index >= len(s.epub.Spine) {
			return nil, "", errPageOutside
		}
		name := s.epub.Spine[index]
		data, media, err := s.epub.Resource(name)
		if err != nil {
			return nil, "", err
		}
		if media != "application/xhtml+xml" && media != "text/html" {
			return nil, "", errors.New("unsupported EPUB page type")
		}
		return data, name, nil
	default:
		return nil, "", errors.New("unsupported native format")
	}
}

var (
	errSessionClosed = errors.New("reading session is closed")
	errPageOutside   = errors.New("page outside document")
)

// AnchorBlock returns the index of the block on section index whose
// Anchors list contains fragment, or -1 when no block has that anchor.
func (s *Session) AnchorBlock(index int, fragment string) int {
	fragment = strings.TrimSpace(fragment)
	if fragment == "" {
		return -1
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, chapter, err := s.textSourceLocked(index)
	if err != nil {
		return -1
	}
	blocks := extractBlocksWith(data, chapter, s)
	for i, block := range blocks {
		for _, anchor := range block.Anchors {
			if anchor == fragment {
				return i
			}
		}
	}
	return -1
}

// Footnote returns the blocks of the note element with id == fragment on
// section index. The target may live in another chapter; heading styles are
// not required for footnote popups.
func (s *Session) Footnote(index int, fragment string) ([]NativeBlock, bool) {
	fragment = strings.TrimSpace(fragment)
	if fragment == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, chapter, err := s.textSourceLocked(index)
	if err != nil {
		return nil, false
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	target := findElementByID(doc, fragment)
	if target == nil {
		return nil, false
	}
	var buf bytes.Buffer
	if err := html.Render(&buf, target); err != nil {
		return nil, false
	}
	blocks := extractBlocksWithOptions(buf.Bytes(), chapter, s, extractOptions{includeNoteAsides: true})
	if len(blocks) == 0 {
		if text := strings.TrimSpace(collapseSpace(rawText(target))); text != "" {
			blocks = []NativeBlock{{Kind: "paragraph", Text: text}}
		}
	}
	if len(blocks) == 0 {
		return nil, false
	}
	return blocks, true
}
