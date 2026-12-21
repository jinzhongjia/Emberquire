package render

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"emberquire/internal/core"
	"emberquire/internal/epubcfi"
	"emberquire/internal/mathml"
	"golang.org/x/net/html"
)

// spanSource maps a consecutive run of emitted runes in a NativeSpan to a
// DOM node and UTF-16 offsets within it. Every rune has an origin offset and
// an end offset (used for exclusive CFI end positions).
type spanSource struct {
	node    *html.Node
	offsets []int
	ends    []int
}

func (s spanSource) runes() int { return len(s.offsets) }

type runeOrigin struct {
	node   *html.Node
	offset int
	end    int
}

type blockPiece struct {
	start int
	src   spanSource
}

type blockSource struct {
	pieces  []blockPiece
	runeLen int
	element *html.Node
}

type pageCFIMap struct {
	spine  int
	doc    *html.Node
	fixed  bool
	blocks []*blockSource
	runes  []int
}

type cfiCollector struct {
	doc    *html.Node
	blocks []*blockSource
}

func newCFICollector(doc *html.Node) *cfiCollector {
	return &cfiCollector{doc: doc}
}

func (c *cfiCollector) addBlock(index int, src *blockSource) {
	if c == nil {
		return
	}
	for len(c.blocks) < index {
		c.blocks = append(c.blocks, &blockSource{element: c.doc})
	}
	if index < len(c.blocks) {
		c.blocks[index] = src
		return
	}
	c.blocks = append(c.blocks, src)
}

func blockSourceFromSpans(spans []NativeSpan) *blockSource {
	var sources []spanSource
	totalRunes := 0
	for _, sp := range spans {
		n := utf8.RuneCountInString(sp.Text)
		totalRunes += n
		if len(sp.srcs) > 0 {
			sources = append(sources, sp.srcs...)
		}
	}
	sourceRunes := 0
	for _, s := range sources {
		sourceRunes += s.runes()
	}
	if sourceRunes != totalRunes {
		// Fill missing generated runes from the first available source so the
		// mapping remains total; this should only happen for synthetic text.
		if len(sources) == 0 {
			return &blockSource{runeLen: totalRunes}
		}
		node := sources[0].node
		missing := totalRunes - sourceRunes
		if missing > 0 {
			sources = append(sources, spanSource{
				node:    node,
				offsets: make([]int, missing),
				ends:    make([]int, missing),
			})
		} else if missing < 0 {
			// trim excess from the end
			excess := -missing
			for excess > 0 && len(sources) > 0 {
				last := &sources[len(sources)-1]
				if last.runes() <= excess {
					excess -= last.runes()
					sources = sources[:len(sources)-1]
				} else {
					last.offsets = last.offsets[:last.runes()-excess]
					last.ends = last.ends[:len(last.ends)-excess]
					excess = 0
				}
			}
		}
	}
	return blockSourceFromSources(sources, totalRunes, nil)
}

func blockSourceFromSources(sources []spanSource, runeLen int, element *html.Node) *blockSource {
	bs := &blockSource{runeLen: runeLen, element: element}
	pos := 0
	for _, src := range sources {
		if src.runes() == 0 {
			continue
		}
		bs.pieces = append(bs.pieces, blockPiece{start: pos, src: src})
		pos += src.runes()
	}
	if runeLen == 0 {
		bs.runeLen = pos
	}
	return bs
}

func elementBlockSource(node *html.Node, runeLen int) *blockSource {
	bs := &blockSource{runeLen: runeLen, element: node}
	if node != nil && runeLen > 0 {
		bs.pieces = append(bs.pieces, blockPiece{start: 0, src: spanSource{
			node:    node,
			offsets: make([]int, runeLen),
			ends:    make([]int, runeLen),
		}})
	}
	return bs
}

func (b *blockSource) pointAtRune(runeIdx int) (*html.Node, int) {
	if b == nil {
		return nil, 0
	}
	if len(b.pieces) == 0 {
		return b.element, 0
	}
	if b.runeLen > 0 {
		if runeIdx < 0 {
			runeIdx = 0
		}
		if runeIdx >= b.runeLen {
			runeIdx = b.runeLen - 1
		}
	}
	for i := len(b.pieces) - 1; i >= 0; i-- {
		p := b.pieces[i]
		if runeIdx >= p.start {
			idx := runeIdx - p.start
			if idx >= p.src.runes() {
				idx = p.src.runes() - 1
			}
			if idx < 0 {
				idx = 0
			}
			return p.src.node, p.src.offsets[idx]
		}
	}
	first := b.pieces[0]
	return first.src.node, first.src.offsets[0]
}

func (b *blockSource) endPointAtRune(runeIdx int) (*html.Node, int) {
	if b == nil || len(b.pieces) == 0 {
		return b.element, 0
	}
	if runeIdx < 0 {
		runeIdx = 0
	}
	if runeIdx >= b.runeLen && b.runeLen > 0 {
		runeIdx = b.runeLen - 1
	}
	for i := len(b.pieces) - 1; i >= 0; i-- {
		p := b.pieces[i]
		if runeIdx >= p.start {
			idx := runeIdx - p.start
			if idx >= p.src.runes() {
				idx = p.src.runes() - 1
			}
			if idx < 0 {
				idx = 0
			}
			return p.src.node, p.src.ends[idx]
		}
	}
	return b.element, 0
}

func (b *blockSource) offsetForPoint(node *html.Node, u16 int) (int, bool) {
	if b == nil || node == nil {
		return 0, false
	}
	best := -1
	bestDelta := int(^uint(0) >> 1)
	for _, p := range b.pieces {
		if p.src.node != node || p.src.runes() == 0 {
			continue
		}
		for j, off := range p.src.offsets {
			end := off
			if j < len(p.src.ends) {
				end = p.src.ends[j]
			}
			if u16 >= off && (u16 < end || (end == off && u16 == off)) {
				return p.start + j, true
			}
			delta := off - u16
			if delta < 0 {
				delta = -delta
			}
			if delta < bestDelta {
				bestDelta = delta
				best = p.start + j
			}
		}
		if last := p.src.runes() - 1; last >= 0 {
			end := p.src.offsets[last]
			if last < len(p.src.ends) {
				end = p.src.ends[last]
			}
			if u16 == end {
				return p.start + last, true
			}
		}
	}
	if best >= 0 {
		return best, true
	}
	return 0, false
}

func (b *blockSource) containsNode(node *html.Node) bool {
	if b == nil || node == nil {
		return false
	}
	if b.element == node {
		return true
	}
	for _, p := range b.pieces {
		if p.src.node == node || isDOMAncestor(node, p.src.node) {
			return true
		}
	}
	return false
}

func isDOMAncestor(parent, child *html.Node) bool {
	if parent == nil || child == nil {
		return false
	}
	for n := child; n != nil; n = n.Parent {
		if n == parent {
			return true
		}
	}
	return false
}

func sourceFromOrigins(origins []runeOrigin) []spanSource {
	var out []spanSource
	for _, o := range origins {
		if o.node == nil {
			continue
		}
		if len(out) > 0 && out[len(out)-1].node == o.node {
			last := &out[len(out)-1]
			last.offsets = append(last.offsets, o.offset)
			last.ends = append(last.ends, o.end)
			continue
		}
		out = append(out, spanSource{node: o.node, offsets: []int{o.offset}, ends: []int{o.end}})
	}
	return out
}

func elementSource(node *html.Node, runes int) []spanSource {
	if node == nil || runes <= 0 {
		return nil
	}
	return []spanSource{{
		node:    node,
		offsets: make([]int, runes),
		ends:    make([]int, runes),
	}}
}

// normalizeInlineTextForStyleMapped mirrors normalizeInlineTextForStyle while
// tracking each emitted rune's UTF-16 origin inside rawNode.
func normalizeInlineTextForStyleMapped(raw, whiteSpace string, rawNode *html.Node) (string, []spanSource) {
	var out []rune
	var origins []runeOrigin
	emit := func(r rune, off, end int) {
		out = append(out, r)
		origins = append(origins, runeOrigin{node: rawNode, offset: off, end: end})
	}
	runes := []rune(raw)
	switch whiteSpace {
	case "pre", "pre-wrap", "break-spaces":
		u16 := 0
		for i := 0; i < len(runes); i++ {
			r := runes[i]
			w := utf8.RuneLen(r)
			if w < 1 {
				w = 1
			}
			if r > 0xFFFF {
				w = 1 // rune width in UTF-16 below
			}
			width := 1
			if r > 0xFFFF {
				width = 2
			}
			_ = w
			if r == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
				emit('\n', u16, u16+2)
				u16 += 2
				i++
				continue
			}
			emit(r, u16, u16+width)
			u16 += width
		}
	case "pre-line":
		// Normalize CRLF to newline, split lines, collapse each line, join.
		u16 := 0
		lineStart := 0
		_ = lineStart
		var lineRunes []rune
		var lineOffsets []int
		flushLine := func() {
			lastSpace := false
			for i, r := range lineRunes {
				if r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '\f' {
					if !lastSpace {
						emit(' ', lineOffsets[i], lineOffsets[i]+1)
						lastSpace = true
					}
					continue
				}
				width := 1
				if r > 0xFFFF {
					width = 2
				}
				emit(r, lineOffsets[i], lineOffsets[i]+width)
				lastSpace = false
			}
			lineRunes = nil
			lineOffsets = nil
		}
		for i := 0; i < len(runes); i++ {
			r := runes[i]
			if r == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
				flushLine()
				emit('\n', u16, u16+2)
				u16 += 2
				i++
				continue
			}
			if r == '\n' {
				flushLine()
				emit('\n', u16, u16+1)
				u16++
				continue
			}
			width := 1
			if r > 0xFFFF {
				width = 2
			}
			lineRunes = append(lineRunes, r)
			lineOffsets = append(lineOffsets, u16)
			u16 += width
		}
		flushLine()
	default:
		lastSpace := false
		u16 := 0
		for i := 0; i < len(runes); i++ {
			r := runes[i]
			width := 1
			if r > 0xFFFF {
				width = 2
			}
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '\f' {
				if !lastSpace {
					emit(' ', u16, u16+width)
					lastSpace = true
				}
				u16 += width
				continue
			}
			emit(r, u16, u16+width)
			lastSpace = false
			u16 += width
		}
	}
	return string(out), sourceFromOrigins(origins)
}

func normalizeInlineTextWithNode(raw, whiteSpace string, node *html.Node) (string, []spanSource) {
	out := normalizeInlineText(raw)
	offsets := make([]int, 0, utf8.RuneCountInString(out))
	ends := make([]int, 0, cap(offsets))
	u16 := 0
	lastSpace := false
	for _, r := range raw {
		width := 1
		if r > 0xFFFF {
			width = 2
		}
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '\f' {
			// normalizeInlineText treats \r as whitespace; a CRLF pair emits one space.
			if !lastSpace {
				offsets = append(offsets, u16)
				ends = append(ends, u16+width)
				lastSpace = true
			}
			u16 += width
			continue
		}
		offsets = append(offsets, u16)
		ends = append(ends, u16+width)
		lastSpace = false
		u16 += width
	}
	_ = whiteSpace
	if len(offsets) == 0 {
		return out, nil
	}
	return out, []spanSource{{node: node, offsets: offsets, ends: ends}}
}

// collectOrigins walks n collecting text runes with origins. skip controls
// which elements are skipped entirely.
func collectOrigins(n *html.Node, skip func(*html.Node) bool, mathLinear func(*html.Node) []runeOrigin) (string, []runeOrigin) {
	var b strings.Builder
	var origins []runeOrigin
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node == nil {
			return
		}
		if node.Type == html.ElementNode {
			if skip != nil && skip(node) {
				return
			}
			if strings.EqualFold(node.Data, "br") {
				b.WriteByte('\n')
				origins = append(origins, runeOrigin{node: node})
				return
			}
			if strings.EqualFold(node.Data, "math") && mathLinear != nil {
				if linear := mathLinearText(node); linear != "" {
					b.WriteString(linear)
					origins = append(origins, mathLinear(node)...)
				}
				return
			}
		}
		if node.Type == html.TextNode {
			u16 := 0
			for _, r := range node.Data {
				width := 1
				if r > 0xFFFF {
					width = 2
				}
				b.WriteRune(r)
				origins = append(origins, runeOrigin{node: node, offset: u16, end: u16 + width})
				u16 += width
			}
			// continue into children for document nodes
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String(), origins
}

func mathLinearText(n *html.Node) string {
	return mathml.Linearize(n)
}

var mathmlLinearize = mathml.Linearize

func linearMathOrigins(n *html.Node) []runeOrigin {
	return mathOriginsFromLinear(n, mathml.Linearize(n))
}

func mathOriginsFromLinear(n *html.Node, linear string) []runeOrigin {
	linearRunes := []rune(linear)
	if len(linearRunes) == 0 {
		return nil
	}
	var rawRunes []rune
	var rawOrigins []runeOrigin
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch strings.ToLower(node.Data) {
			case "script", "style":
				return
			}
		}
		if node.Type == html.TextNode {
			u16 := 0
			for _, r := range node.Data {
				width := 1
				if r > 0xFFFF {
					width = 2
				}
				rawRunes = append(rawRunes, r)
				rawOrigins = append(rawOrigins, runeOrigin{node: node, offset: u16, end: u16 + width})
				u16 += width
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	out := make([]runeOrigin, len(linearRunes))
	ri := 0
	for i, r := range linearRunes {
		for ri < len(rawRunes) && rawRunes[ri] != r && unicode.IsSpace(rawRunes[ri]) {
			ri++
		}
		if ri < len(rawRunes) && rawRunes[ri] == r {
			out[i] = rawOrigins[ri]
			ri++
		} else {
			out[i] = runeOrigin{node: n}
		}
	}
	return out
}

func normalizeOriginsCollapse(raw string, origins []runeOrigin) (string, []runeOrigin) {
	runes := []rune(raw)
	fixedOrigins := make([]runeOrigin, len(runes))
	for i := range fixedOrigins {
		if i < len(origins) {
			fixedOrigins[i] = origins[i]
		} else if len(origins) > 0 {
			fixedOrigins[i] = origins[len(origins)-1]
		}
	}
	var out []rune
	var outOrigins []runeOrigin
	pendingSpace := false
	var spaceOrigin runeOrigin
	started := false
	for i, r := range runes {
		if unicode.IsSpace(r) {
			if started && !pendingSpace {
				pendingSpace = true
				spaceOrigin = fixedOrigins[i]
			}
			continue
		}
		if started && pendingSpace {
			out = append(out, ' ')
			outOrigins = append(outOrigins, spaceOrigin)
		}
		pendingSpace = false
		started = true
		out = append(out, r)
		outOrigins = append(outOrigins, fixedOrigins[i])
	}
	return string(out), outOrigins
}

func normalizeOriginsTrim(raw string, origins []runeOrigin) (string, []runeOrigin) {
	runes := []rune(raw)
	start, end := 0, len(runes)
	for start < end && unicode.IsSpace(runes[start]) {
		start++
	}
	for end > start && unicode.IsSpace(runes[end-1]) {
		end--
	}
	out := runes[start:end]
	outOrigins := make([]runeOrigin, len(out))
	for i := range out {
		idx := start + i
		if idx < len(origins) {
			outOrigins[i] = origins[idx]
		} else if len(origins) > 0 {
			outOrigins[i] = origins[len(origins)-1]
		}
	}
	return string(out), outOrigins
}

func mathSourceFromLinear(n *html.Node, linear string) *blockSource {
	origins := mathOriginsFromLinear(n, linear)
	sources := sourceFromOrigins(origins)
	bs := blockSourceFromSources(sources, utf8.RuneCountInString(linear), n)
	// Fill any missing runes with the math element itself.
	covered := 0
	for _, p := range bs.pieces {
		covered += p.src.runes()
	}
	if covered < bs.runeLen {
		missing := bs.runeLen - covered
		bs.pieces = append(bs.pieces, blockPiece{start: covered, src: spanSource{
			node:    n,
			offsets: make([]int, missing),
			ends:    make([]int, missing),
		}})
	}
	return bs
}

func trimSpanSourcesLeft(srcs []spanSource, count int) []spanSource {
	for count > 0 && len(srcs) > 0 {
		if srcs[0].runes() <= count {
			count -= srcs[0].runes()
			srcs = srcs[1:]
			continue
		}
		srcs = append([]spanSource(nil), srcs...)
		srcs[0].offsets = srcs[0].offsets[count:]
		srcs[0].ends = srcs[0].ends[count:]
		count = 0
	}
	return srcs
}

func trimSpanSourcesRight(srcs []spanSource, count int) []spanSource {
	for count > 0 && len(srcs) > 0 {
		last := len(srcs) - 1
		if srcs[last].runes() <= count {
			count -= srcs[last].runes()
			srcs = srcs[:last]
			continue
		}
		srcs = append([]spanSource(nil), srcs...)
		keep := srcs[last].runes() - count
		srcs[last].offsets = srcs[last].offsets[:keep]
		srcs[last].ends = srcs[last].ends[:keep]
		count = 0
	}
	return srcs
}

func expandSources(rawText string, srcs []spanSource) []runeOrigin {
	total := utf8.RuneCountInString(rawText)
	var out []runeOrigin
	for _, src := range srcs {
		for i := 0; i < src.runes(); i++ {
			off := src.offsets[i]
			end := off
			if i < len(src.ends) {
				end = src.ends[i]
			}
			out = append(out, runeOrigin{node: src.node, offset: off, end: end})
		}
	}
	for len(out) < total {
		if len(out) > 0 {
			last := out[len(out)-1]
			out = append(out, last)
		} else {
			break
		}
	}
	if len(out) > total {
		out = out[:total]
	}
	return out
}

func realignSpanSources(oldText string, srcs []spanSource, newText string) []spanSource {
	if len(srcs) == 0 {
		return srcs
	}
	oldRunes := []rune(oldText)
	newRunes := []rune(newText)
	origins := expandSources(oldText, srcs)
	if len(origins) != len(oldRunes) {
		return srcs
	}
	var out []runeOrigin
	oi := 0
	for _, r := range newRunes {
		for oi < len(oldRunes) && oldRunes[oi] != r {
			oi++
		}
		if oi < len(oldRunes) {
			out = append(out, origins[oi])
			oi++
		} else if len(out) > 0 {
			last := out[len(out)-1]
			out = append(out, last)
		} else if len(origins) > 0 {
			out = append(out, origins[0])
		}
	}
	return sourceFromOrigins(out)
}

func addGeneratedSource(out *[]spanSource, node *html.Node, n int) {
	if n <= 0 {
		return
	}
	*out = append(*out, spanSource{node: node, offsets: make([]int, n), ends: make([]int, n)})
}

func rowSepNode(nodes [][]*html.Node, row int) *html.Node {
	if row > 0 && row-1 < len(nodes) && len(nodes[row-1]) > 0 {
		return nodes[row-1][0]
	}
	if row < len(nodes) && len(nodes[row]) > 0 {
		return nodes[row][0]
	}
	return nil
}

func cellSepNode(nodes [][]*html.Node, row, cell int) *html.Node {
	if row < len(nodes) && cell-1 >= 0 && cell-1 < len(nodes[row]) {
		return nodes[row][cell-1]
	}
	if row < len(nodes) && cell < len(nodes[row]) {
		return nodes[row][cell]
	}
	return rowSepNode(nodes, row)
}

func fixBlockSourceRunes(bs *blockSource, want int, fallback *html.Node) {
	if bs == nil {
		return
	}
	covered := 0
	for _, p := range bs.pieces {
		covered += p.src.runes()
	}
	if covered < want {
		// Append a generated piece for missing runes.
		missing := want - covered
		bs.pieces = append(bs.pieces, blockPiece{start: covered, src: spanSource{
			node:    fallback,
			offsets: make([]int, missing),
			ends:    make([]int, missing),
		}})
		covered = want
	}
	if covered > want {
		excess := covered - want
		for excess > 0 && len(bs.pieces) > 0 {
			last := &bs.pieces[len(bs.pieces)-1]
			if last.src.runes() <= excess {
				excess -= last.src.runes()
				bs.pieces = bs.pieces[:len(bs.pieces)-1]
			} else {
				keep := last.src.runes() - excess
				last.src.offsets = last.src.offsets[:keep]
				last.src.ends = last.src.ends[:keep]
				excess = 0
			}
		}
	}
	bs.runeLen = want
	if bs.element == nil {
		bs.element = fallback
	}
}

func splitOriginsByNewlines(raw string, origins []runeOrigin) (string, []runeOrigin) {
	// No-op placeholder kept for potential future line-level cleaning.
	return raw, origins
}

// --- Session CFI mapping methods ---

func (s *Session) spinePrefixPath(index int) (epubcfi.Path, bool) {
	if s == nil || s.epub == nil || index < 0 || index >= len(s.epub.SpineItems) {
		return epubcfi.Path{}, false
	}
	item := s.epub.SpineItems[index]
	spineStep := item.SpineStep
	itemStep := item.ItemRefStep
	if spineStep <= 0 {
		spineStep = 6
	}
	if itemStep <= 0 {
		itemStep = 2 * (index + 1)
	}
	return epubcfi.SpinePrefix(spineStep, itemStep, item.ItemRefID), true
}

func (s *Session) spinePrefixString(index int) string {
	prefix, ok := s.spinePrefixPath(index)
	if !ok {
		return ""
	}
	return (&epubcfi.CFI{Path: prefix}).String()
}

func (s *Session) storePageMap(index int, pm *pageCFIMap) {
	if pm == nil {
		return
	}
	s.pageMapsMu.Lock()
	if s.pageMaps == nil {
		s.pageMaps = make(map[int]*pageCFIMap)
	}
	s.pageMaps[index] = pm
	s.pageMapsMu.Unlock()
}

func (s *Session) cachedPageMap(index int) *pageCFIMap {
	s.pageMapsMu.Lock()
	defer s.pageMapsMu.Unlock()
	if s.pageMaps == nil {
		return nil
	}
	return s.pageMaps[index]
}

func (s *Session) pageMapFor(index int) (*pageCFIMap, error) {
	if pm := s.cachedPageMap(index); pm != nil {
		return pm, nil
	}
	if s == nil || s.epub == nil {
		return nil, errors.New("not an EPUB session")
	}
	if index < 0 || index >= s.Count {
		return nil, errors.New("spine index out of range")
	}
	if _, err := s.NativePage(index); err != nil {
		return nil, err
	}
	if pm := s.cachedPageMap(index); pm != nil {
		return pm, nil
	}
	return nil, errors.New("page mapping unavailable")
}

func (s *Session) buildPageMap(index int, doc *html.Node, blocks []NativeBlock, collector *cfiCollector) *pageCFIMap {
	pm := &pageCFIMap{spine: index, doc: doc}
	if collector != nil {
		pm.blocks = collector.blocks
	}
	for len(pm.blocks) < len(blocks) {
		pm.blocks = append(pm.blocks, &blockSource{})
	}
	if len(pm.blocks) > len(blocks) {
		pm.blocks = pm.blocks[:len(blocks)]
	}
	for _, b := range pm.blocks {
		if b == nil {
			pm.runes = append(pm.runes, 0)
			continue
		}
		if b.runeLen == 0 && len(b.pieces) > 0 {
			b.runeLen = b.pieces[len(b.pieces)-1].start + b.pieces[len(b.pieces)-1].src.runes()
		}
		pm.runes = append(pm.runes, b.runeLen)
	}
	return pm
}

func (pm *pageCFIMap) contentPathFor(blockIndex, runeOffset int) (epubcfi.Path, bool) {
	if pm == nil || pm.doc == nil {
		return epubcfi.Path{}, false
	}
	if blockIndex < 0 {
		blockIndex = 0
	}
	if len(pm.blocks) == 0 {
		return epubcfi.Path{}, false
	}
	if blockIndex >= len(pm.blocks) {
		blockIndex = len(pm.blocks) - 1
	}
	bs := pm.blocks[blockIndex]
	if bs == nil {
		return epubcfi.Path{}, false
	}
	if bs.runeLen > 0 && len(bs.pieces) > 0 {
		node, off := bs.pointAtRune(runeOffset)
		if node != nil {
			if p, err := epubcfi.NodePath(pm.doc, node, off); err == nil {
				return p, true
			}
		}
	}
	if bs.element != nil {
		if p, err := epubcfi.NodePath(pm.doc, bs.element, 0); err == nil {
			return p, true
		}
	}
	// Last resort: first source node.
	for _, p := range bs.pieces {
		if p.src.node != nil {
			if path, err := epubcfi.NodePath(pm.doc, p.src.node, 0); err == nil {
				return path, true
			}
		}
	}
	return epubcfi.Path{}, false
}

func (pm *pageCFIMap) contentPathEndFor(blockIndex, runeOffset int) (epubcfi.Path, bool) {
	if pm == nil || pm.doc == nil || len(pm.blocks) == 0 {
		return epubcfi.Path{}, false
	}
	if blockIndex < 0 {
		blockIndex = 0
	}
	if blockIndex >= len(pm.blocks) {
		blockIndex = len(pm.blocks) - 1
	}
	bs := pm.blocks[blockIndex]
	if bs == nil {
		return epubcfi.Path{}, false
	}
	if bs.runeLen > 0 && len(bs.pieces) > 0 {
		node, off := bs.endPointAtRune(runeOffset)
		if node != nil {
			if p, err := epubcfi.NodePath(pm.doc, node, off); err == nil {
				return p, true
			}
		}
	}
	return pm.contentPathFor(blockIndex, runeOffset)
}

func (s *Session) fullCFI(index int, content *epubcfi.Path) string {
	prefix, ok := s.spinePrefixPath(index)
	if !ok {
		return ""
	}
	return epubcfi.Fragment(prefix, content).String()
}

func (s *Session) cfiForBlockRune(index, blockIndex, runeOffset int, end bool) string {
	pm := s.cachedPageMap(index)
	if pm == nil {
		var err error
		pm, err = s.pageMapFor(index)
		if err != nil {
			return ""
		}
	}
	if pm.fixed {
		return s.fullCFI(index, nil)
	}
	var (
		path epubcfi.Path
		ok   bool
	)
	if end {
		path, ok = pm.contentPathEndFor(blockIndex, runeOffset)
	} else {
		path, ok = pm.contentPathFor(blockIndex, runeOffset)
	}
	if !ok {
		return s.fullCFI(index, nil)
	}
	return s.fullCFI(index, &path)
}

func (s *Session) annotateBlockCFIs(blocks []NativeBlock, pm *pageCFIMap, index int) {
	if s == nil || s.epub == nil {
		return
	}
	fixed := pm != nil && pm.fixed
	prefixStr := ""
	if fixed {
		prefixStr = s.fullCFI(index, nil)
	}
	for i := range blocks {
		if fixed {
			blocks[i].CFI = prefixStr
			blocks[i].CFIEnd = prefixStr
			continue
		}
		if pm == nil {
			continue
		}
		var runeLen int
		if i < len(pm.runes) {
			runeLen = pm.runes[i]
		}
		if runeLen > 0 {
			blocks[i].CFI = s.cfiForBlockRune(index, i, 0, false)
			blocks[i].CFIEnd = s.cfiForBlockRune(index, i, runeLen-1, true)
		} else {
			blocks[i].CFI = s.cfiForBlockRune(index, i, 0, false)
			blocks[i].CFIEnd = blocks[i].CFI
		}
	}
}

// chapterCharCount returns the rune count used for book-wide character
// progress; it uses indexed section text when available.
func (s *Session) chapterCharCount(index int) int {
	if s == nil || s.epub == nil || index < 0 || index >= s.Count {
		return 0
	}
	s.charMu.Lock()
	defer s.charMu.Unlock()
	if s.chapterChars == nil {
		s.chapterChars = make(map[int]int)
	}
	if n, ok := s.chapterChars[index]; ok {
		return n
	}
	var n int
	if s.storage != nil {
		if text, err := s.storage.SectionText(context.Background(), s.Book.ID, strconv.Itoa(index)); err == nil {
			n = utf8.RuneCountInString(text)
		}
	}
	if n == 0 {
		if pm := s.cachedPageMap(index); pm != nil {
			for _, r := range pm.runes {
				n += r
			}
		}
	}
	s.chapterChars[index] = n
	return n
}

func (s *Session) charPercent(index, blockIndex, runeOffset int) float64 {
	if s == nil || s.epub == nil {
		if s != nil && s.Count > 1 {
			return float64(index) / float64(s.Count-1)
		}
		return 0
	}
	total := 0
	before := 0
	for i := 0; i < s.Count; i++ {
		c := s.chapterCharCount(i)
		total += c
		if i < index {
			before += c
		}
	}
	if total <= 0 {
		if s.Count > 1 {
			return float64(index) / float64(s.Count-1)
		}
		return 0
	}
	inChapter := 0
	if pm := s.cachedPageMap(index); pm != nil {
		for i := 0; i < blockIndex && i < len(pm.runes); i++ {
			inChapter += pm.runes[i]
		}
	}
	if runeOffset > 0 {
		inChapter += runeOffset
	}
	chapterLen := s.chapterCharCount(index)
	if chapterLen > 0 && inChapter > chapterLen {
		inChapter = chapterLen
	}
	pos := before + inChapter
	if pos < 0 {
		pos = 0
	}
	if pos > total {
		pos = total
	}
	if index == s.Count-1 && inChapter >= chapterLen && chapterLen > 0 {
		return 1
	}
	p := float64(pos) / float64(total)
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	return p
}

// LocatorAt returns a locator for the current page/section at blockIndex and
// runeOffset within that block's text. EPUB locators carry a CFI plus the
// spine index, href and book-wide character percentage.
func (s *Session) LocatorAt(blockIndex, runeOffset int) core.Locator {
	s.mu.RLock()
	closed := s.closed
	index := s.index
	s.mu.RUnlock()
	if closed {
		return core.Locator{}
	}
	return s.locatorAt(index, blockIndex, runeOffset)
}

func (s *Session) locatorAt(index, blockIndex, runeOffset int) core.Locator {
	loc := core.Locator{Kind: s.Book.Format}
	if s.epub != nil {
		loc.Href, loc.SpineIndex = s.epub.Spine[index], index
		if pm, err := s.pageMapFor(index); err == nil {
			if runeOffset < 0 {
				runeOffset = 0
			}
			if blockIndex < 0 {
				blockIndex = 0
			}
			if blockIndex < len(pm.runes) && pm.runes[blockIndex] > 0 && runeOffset >= pm.runes[blockIndex] {
				runeOffset = pm.runes[blockIndex] - 1
			}
			loc.CFI = s.cfiForBlockRune(index, blockIndex, runeOffset, false)
			loc.Percent = s.charPercent(index, blockIndex, runeOffset)
			return loc
		}
		loc.CFI = s.fullCFI(index, nil)
		loc.Percent = s.charPercent(index, 0, 0)
		return loc
	}
	if s.Count > 1 {
		loc.Percent = float64(index) / float64(s.Count-1)
	}
	if s.text != nil || s.mobi != nil {
		loc.SpineIndex = index
	} else {
		loc.Page = index
	}
	return loc
}

func (s *Session) spineIndexForPath(point epubcfi.Path) (int, *epubcfi.Path, error) {
	if s == nil || s.epub == nil {
		return 0, nil, errors.New("not an EPUB session")
	}
	if len(point.Steps) < 2 || point.Indirection == nil && len(point.Steps) == 2 && point.Offset != nil {
		// allow two steps plus optional offset only for images/media? still need item match
	}
	if len(point.Steps) < 2 {
		return 0, nil, errors.New("CFI missing package spine steps")
	}
	spineStep := point.Steps[0].Index
	itemStep := point.Steps[1].Index
	itemID := point.Steps[1].ID()
	matched := -1
	// Exact step pair (and compatible id if present).
	for i := range s.epub.SpineItems {
		item := s.epub.SpineItems[i]
		ss, is := item.SpineStep, item.ItemRefStep
		if ss <= 0 {
			ss = 6
		}
		if is <= 0 {
			is = 2 * (i + 1)
		}
		if ss == spineStep && is == itemStep {
			if itemID == "" || item.ItemRefID == "" || itemID == item.ItemRefID {
				matched = i
				break
			}
		}
	}
	if matched < 0 && itemID != "" {
		// ID assertion correction across a changed spine.
		for i := range s.epub.SpineItems {
			if s.epub.SpineItems[i].ItemRefID == itemID {
				matched = i
				break
			}
		}
	}
	if matched < 0 {
		return 0, nil, fmt.Errorf("CFI package path does not match a spine item")
	}
	if len(point.Steps) > 2 {
		return 0, nil, errors.New("unexpected steps in package path")
	}
	if point.Offset != nil {
		// Offset directly on the package step (spine page media) resolves to
		// the spine item's start.
		return matched, nil, nil
	}
	var content *epubcfi.Path
	if point.Indirection != nil {
		if point.Indirection.Path != nil {
			content = point.Indirection.Path
		} else if point.Indirection.Offset != nil {
			// offset directly after ! on the content document root
			content = &epubcfi.Path{Offset: point.Indirection.Offset}
		}
	}
	return matched, content, nil
}

// Resolve parses an EPUB CFI and maps it back to (spine, block, rune offset).
// If the CFI names a package spine step only (fixed-layout page) it returns
// the spine index and block 0 offset 0.
func (s *Session) Resolve(cfi string) (int, int, int, error) {
	if s == nil || s.epub == nil {
		return 0, 0, 0, errors.New("not an EPUB session")
	}
	parsed, err := epubcfi.Parse(cfi)
	if err != nil {
		return 0, 0, 0, err
	}
	point := parsed.StartLocation()
	spine, content, err := s.spineIndexForPath(point)
	if err != nil {
		return 0, 0, 0, err
	}
	if content == nil {
		return spine, 0, 0, nil
	}
	if s.epub.SpineItems[spine].EffectiveLayout() == "pre-paginated" {
		return spine, 0, 0, nil
	}
	pm, err := s.pageMapFor(spine)
	if err != nil {
		return 0, 0, 0, err
	}
	if pm.fixed || pm.doc == nil {
		return spine, 0, 0, nil
	}
	loc, _, err := epubcfi.ResolvePoint(pm.doc, *content)
	if err != nil {
		return 0, 0, 0, err
	}
	if loc.IsText && loc.Node != nil {
		// Find the block containing this text node and offset.
		for bi, bs := range pm.blocks {
			if bs == nil {
				continue
			}
			if off, ok := bs.offsetForPoint(loc.Node, loc.Offset); ok {
				return spine, bi, off, nil
			}
		}
		// Try element ancestor blocks (generated sources/table cells).
		for bi, bs := range pm.blocks {
			if bs != nil && bs.containsNode(loc.Node) {
				return spine, bi, 0, nil
			}
		}
		return 0, 0, 0, fmt.Errorf("text location not mapped to a block")
	}
	if loc.Node != nil {
		for bi, bs := range pm.blocks {
			if bs == nil {
				continue
			}
			if bs.element == loc.Node {
				return spine, bi, 0, nil
			}
		}
		for bi, bs := range pm.blocks {
			if bs != nil && bs.containsNode(loc.Node) {
				return spine, bi, 0, nil
			}
		}
		// CFI may point at an ancestor element such as <p> or <body>.
		for bi, bs := range pm.blocks {
			if bs == nil || bs.element != nil {
				continue
			}
			for _, p := range bs.pieces {
				if p.src.node != nil && isDOMAncestor(loc.Node, p.src.node) {
					return spine, bi, 0, nil
				}
			}
		}
	}
	return 0, 0, 0, fmt.Errorf("CFI location not mapped to a block")
}

// RestoreTarget returns the block/rune target restored from saved progress
// (if a saved CFI resolved when the session opened).
func (s *Session) RestoreTarget() (block, offset int, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.restoreBlock, s.restoreOffset, s.hasRestore
}

// ResolveCFIIndex resolves cfi when only the content path is needed by callers
// testing mapping; it is equivalent to Resolve.
func (s *Session) ResolveCFIIndex(cfi string) (spine, block, offset int, err error) {
	return s.Resolve(cfi)
}
