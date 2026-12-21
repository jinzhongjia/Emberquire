package render

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"net/url"
	"path"
	"strconv"
	"strings"

	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

const maxInlineImageBytes = 16 << 20

// NativeSpan is one styled inline run within a NativeBlock.
type NativeSpan struct {
	Text          string
	Bold          bool
	Italic        bool
	Code          bool
	Underline     bool
	Strikethrough bool
	Sup           bool
	Sub           bool
	Link          bool
}

// NativeBlock is one semantic unit of a natively rendered page. Kind is one
// of "heading", "paragraph", "quote", "list", "code", "divider", "image",
// "caption" or "table". Level is the heading level (1-6) for headings.
type NativeBlock struct {
	Kind         string
	Text         string
	Spans        []NativeSpan
	Level        int
	Align        string  // "", "left", "center", "right", "justify"
	Indent       float32 // first-line indent in em
	FontScale    float32 // optional relative scale multiplier
	Bold         bool
	Italic       bool
	MarginTop    float32
	MarginBottom float32
	Image        image.Image
	HasAlpha     bool
	IsSVG        bool
	SVG          []byte
	Alt          string
	WidthPx      float32
	WidthEm      float32
	WidthPct     float32
	MaxWidthPx   float32
	MaxWidthEm   float32
	MaxWidthPct  float32
	HeightPx     float32
	HeightEm     float32
	HeightPct    float32
	MaxHeightPx  float32
	MaxHeightEm  float32
	MaxHeightPct float32
	Rows         [][]string
	HeaderRows   int
}

// NativePage is what the native reader draws for one chapter or page.
// Image is set for bitmap formats (PDF, CBZ, CBR); Blocks is set for text
// formats. Callers own the returned images.
type NativePage struct {
	Title  string
	Blocks []NativeBlock
	Image  image.Image
}

// NativePage returns the native representation of the section or page at
// index. It never returns raw HTML to the UI: parsed text is broken into
// semantic blocks with inline styles and decoded images here.
func (s *Session) NativePage(index int) (*NativePage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return nil, errors.New("reading session is closed")
	}
	if index < 0 || index >= s.Count {
		return nil, errors.New("page outside document")
	}
	page := &NativePage{Title: s.nativeTitle(index)}
	switch {
	case s.pdf != nil:
		img, err := s.pdf.RenderSize(index, int(1400*s.zoom), int(1800*s.zoom))
		if err != nil {
			return nil, err
		}
		page.Image = img
	case s.cbz != nil:
		data, _, err := s.cbz.Page(index)
		if err != nil {
			return nil, err
		}
		img, err := decodeNativeImage(data)
		if err != nil {
			return nil, err
		}
		page.Image = img
	case s.cbr != nil:
		s.cbrMu.Lock()
		data, _, err := s.pager.Page(index)
		s.cbrMu.Unlock()
		if err != nil {
			return nil, err
		}
		img, err := decodeNativeImage(data)
		if err != nil {
			return nil, err
		}
		page.Image = img
	case s.text != nil:
		data, err := s.text.HTML(index)
		if err != nil {
			return nil, err
		}
		page.Blocks = extractBlocksWith(data, "", s)
	case s.mobi != nil:
		page.Blocks = extractBlocksWith([]byte(s.mobi.Sections[index].HTML), "", s)
	case s.epub != nil:
		name := s.epub.Spine[index]
		data, media, err := s.epub.Resource(name)
		if err != nil {
			return nil, err
		}
		if media != "application/xhtml+xml" && media != "text/html" {
			return nil, fmt.Errorf("unsupported EPUB page type %q", media)
		}
		page.Blocks = extractBlocksWith(data, name, s)
	default:
		return nil, errors.New("unsupported native format")
	}
	if page.Image == nil && len(page.Blocks) == 0 {
		page.Blocks = []NativeBlock{{Kind: "paragraph", Text: "此页没有可显示的内容。"}}
	}
	return page, nil
}

func (s *Session) nativeTitle(index int) string {
	for _, entry := range s.TOC {
		if entry.Index == index && strings.TrimSpace(entry.Label) != "" {
			return strings.TrimSpace(entry.Label)
		}
	}
	switch {
	case s.pdf != nil || s.cbz != nil || s.cbr != nil:
		return fmt.Sprintf("第 %d 页", index+1)
	case s.text != nil && index < len(s.text.Sections):
		return s.text.Sections[index].Title
	case s.mobi != nil && index < len(s.mobi.Sections):
		return s.mobi.Sections[index].Title
	default:
		return fmt.Sprintf("第 %d 节", index+1)
	}
}

func decodeNativeImage(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode page image: %w", err)
	}
	return img, nil
}

func imageHasAlpha(img image.Image) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return false
	}
	stepX := max(1, w/32)
	stepY := max(1, h/32)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			if _, _, _, a := img.At(x, y).RGBA(); a < 0xf800 {
				return true
			}
		}
	}
	// Check corners explicitly for transparent-background diagrams.
	for _, pt := range [][2]int{
		{b.Min.X, b.Min.Y},
		{b.Max.X - 1, b.Min.Y},
		{b.Min.X, b.Max.Y - 1},
		{b.Max.X - 1, b.Max.Y - 1},
	} {
		if _, _, _, a := img.At(pt[0], pt[1]).RGBA(); a < 0xf800 {
			return true
		}
	}
	return false
}

func resolveEPUBPath(chapter, raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, "\\\x00") {
		return "", false
	}
	ref, err := url.Parse(raw)
	if err != nil || ref.IsAbs() || ref.Host != "" {
		return "", false
	}
	p := ref.Path
	if unesc, uerr := url.PathUnescape(p); uerr == nil {
		p = unesc
	}
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return "", false
	}
	baseDir := path.Dir(chapter)
	if baseDir == "." {
		baseDir = ""
	}
	joined := path.Clean(path.Join(baseDir, p))
	if !fs.ValidPath(joined) || joined == "." || strings.HasPrefix(joined, "..") {
		return "", false
	}
	return joined, true
}

func (s *Session) loadChapterStyles(chapter string, doc *html.Node) cssSheet {
	var sheet cssSheet
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "link":
				if s != nil && s.epub != nil && chapter != "" {
					rel := strings.ToLower(nodeAttr(n, "rel"))
					href := nodeAttr(n, "href")
					if strings.Contains(rel, "stylesheet") && href != "" {
						if name, ok := resolveEPUBPath(chapter, href); ok {
							if s.epub.MediaType(name) == "text/css" {
								if cssBytes, media, err := s.epub.Resource(name); err == nil && media == "text/css" {
									sheet.merge(parseCSS(string(cssBytes)))
								}
							}
						}
					}
				}
				return
			case "style":
				var b strings.Builder
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.TextNode {
						b.WriteString(c.Data)
					}
				}
				if b.Len() > 0 {
					sheet.merge(parseCSS(b.String()))
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return sheet
}

func (s *Session) loadNativeImage(chapter, rawSrc string) (img image.Image, hasAlpha bool, svg []byte, ok bool) {
	rawSrc = strings.TrimSpace(rawSrc)
	if rawSrc == "" {
		return nil, false, nil, false
	}
	// Inline data URIs (base64 only, capped at maxInlineImageBytes).
	if strings.HasPrefix(rawSrc, "data:") {
		comma := strings.IndexByte(rawSrc, ',')
		if comma < 0 {
			return nil, false, nil, false
		}
		meta := strings.ToLower(rawSrc[5:comma])
		payload := rawSrc[comma+1:]
		if !strings.HasSuffix(meta, ";base64") {
			return nil, false, nil, false
		}
		mime := strings.TrimSuffix(meta, ";base64")
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
		if err != nil || len(decoded) == 0 || len(decoded) > maxInlineImageBytes {
			return nil, false, nil, false
		}
		if mime == "image/svg+xml" {
			if clean := sanitizeSVGBytes(decoded); len(clean) > 0 {
				return nil, true, clean, true
			}
			return nil, false, nil, false
		}
		if !strings.HasPrefix(mime, "image/") {
			return nil, false, nil, false
		}
		im, err := decodeNativeImage(decoded)
		if err != nil {
			return nil, false, nil, false
		}
		return im, imageHasAlpha(im), nil, true
	}

	if s == nil {
		return nil, false, nil, false
	}

	// MOBI embedded images.
	if s.mobi != nil && strings.HasPrefix(rawSrc, "mobi-image:") {
		idx, err := strconv.Atoi(strings.TrimPrefix(rawSrc, "mobi-image:"))
		if err != nil || idx < 1 {
			return nil, false, nil, false
		}
		data, _, err := s.mobi.Image(s.file, idx)
		if err != nil || len(data) == 0 || len(data) > maxInlineImageBytes {
			return nil, false, nil, false
		}
		im, err := decodeNativeImage(data)
		if err != nil {
			return nil, false, nil, false
		}
		return im, imageHasAlpha(im), nil, true
	}

	// EPUB manifest image resources.
	if s.epub != nil && chapter != "" {
		name, valid := resolveEPUBPath(chapter, rawSrc)
		if !valid {
			return nil, false, nil, false
		}
		data, media, err := s.epub.Resource(name)
		if err != nil || len(data) == 0 || len(data) > maxInlineImageBytes {
			return nil, false, nil, false
		}
		if !strings.HasPrefix(media, "image/") || !allowedMedia(media) {
			return nil, false, nil, false
		}
		if media == "image/svg+xml" {
			if clean := sanitizeSVGBytes(data); len(clean) > 0 {
				return nil, true, clean, true
			}
			return nil, false, nil, false
		}
		im, err := decodeNativeImage(data)
		if err != nil {
			return nil, false, nil, false
		}
		return im, imageHasAlpha(im), nil, true
	}
	return nil, false, nil, false
}

func sanitizeSVGBytes(raw []byte) []byte {
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	var svgNode *html.Node
	var find func(*html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "svg") {
			svgNode = n
			return
		}
		for c := n.FirstChild; c != nil && svgNode == nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if svgNode == nil {
		return nil
	}
	return serializeSanitizedSVG(svgNode)
}

func serializeSanitizedSVG(svgNode *html.Node) []byte {
	clone := cloneSafeSVG(svgNode)
	if clone == nil {
		return nil
	}
	hasXMLNS := false
	for _, a := range clone.Attr {
		if a.Key == "xmlns" {
			hasXMLNS = true
			break
		}
	}
	if !hasXMLNS {
		clone.Attr = append(clone.Attr, html.Attribute{Key: "xmlns", Val: "http://www.w3.org/2000/svg"})
	}
	var buf bytes.Buffer
	if err := html.Render(&buf, clone); err != nil {
		return nil
	}
	return buf.Bytes()
}

func cloneSafeSVG(n *html.Node) *html.Node {
	if n.Type == html.TextNode {
		return &html.Node{Type: html.TextNode, Data: n.Data}
	}
	if n.Type != html.ElementNode {
		return nil
	}
	tag := strings.ToLower(n.Data)
	switch tag {
	case "script", "foreignobject", "iframe", "object", "embed", "style", "image":
		return nil
	}
	out := &html.Node{Type: html.ElementNode, Data: n.Data}
	for _, a := range n.Attr {
		key := strings.ToLower(a.Key)
		if strings.HasPrefix(key, "on") {
			continue
		}
		if key == "href" || key == "xlink:href" {
			val := strings.ToLower(strings.TrimSpace(a.Val))
			if !strings.HasPrefix(val, "#") {
				continue
			}
		}
		out.Attr = append(out.Attr, a)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if child := cloneSafeSVG(c); child != nil {
			out.AppendChild(child)
		}
	}
	return out
}

func findSVGImageHref(svgNode *html.Node) (href, alt string) {
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if href != "" {
			return
		}
		if n.Type == html.ElementNode && strings.ToLower(n.Data) == "image" {
			for _, a := range n.Attr {
				k := strings.ToLower(a.Key)
				if k == "href" || k == "xlink:href" {
					if strings.TrimSpace(a.Val) != "" {
						href = a.Val
						return
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(svgNode)
	alt = nodeAttr(svgNode, "aria-label")
	return href, alt
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func normalizeInlineText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '\f' {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteRune(r)
		lastSpace = false
	}
	return b.String()
}

func appendSpan(spans []NativeSpan, span NativeSpan) []NativeSpan {
	if span.Text == "" {
		return spans
	}
	if len(spans) > 0 {
		prev := &spans[len(spans)-1]
		if prev.Bold == span.Bold &&
			prev.Italic == span.Italic &&
			prev.Code == span.Code &&
			prev.Underline == span.Underline &&
			prev.Strikethrough == span.Strikethrough &&
			prev.Sup == span.Sup &&
			prev.Sub == span.Sub &&
			prev.Link == span.Link {
			prev.Text += span.Text
			return spans
		}
	}
	return append(spans, span)
}

func trimSpans(spans []NativeSpan) ([]NativeSpan, string) {
	if len(spans) == 0 {
		return nil, ""
	}
	out := make([]NativeSpan, len(spans))
	copy(out, spans)
	// Trim leading spaces/newlines.
	for len(out) > 0 {
		trimmed := strings.TrimLeft(out[0].Text, " \t\n\r")
		if trimmed == "" {
			out = out[1:]
			continue
		}
		out[0].Text = trimmed
		break
	}
	// Trim trailing spaces/newlines.
	for len(out) > 0 {
		trimmed := strings.TrimRight(out[len(out)-1].Text, " \t\n\r")
		if trimmed == "" {
			out = out[:len(out)-1]
			continue
		}
		out[len(out)-1].Text = trimmed
		break
	}
	// Clean spaces directly adjacent to intentional newlines.
	for i := range out {
		if strings.ContainsRune(out[i].Text, '\n') {
			lines := strings.Split(out[i].Text, "\n")
			for j := range lines {
				lines[j] = strings.TrimSpace(lines[j])
			}
			out[i].Text = strings.Join(lines, "\n")
		}
	}
	var b strings.Builder
	for _, sp := range out {
		b.WriteString(sp.Text)
	}
	text := strings.TrimSpace(b.String())
	if text == "" {
		return nil, ""
	}
	return out, text
}

func hasRichStyling(spans []NativeSpan) bool {
	for _, sp := range spans {
		if sp.Bold || sp.Italic || sp.Code || sp.Underline || sp.Strikethrough || sp.Sup || sp.Sub || sp.Link {
			return true
		}
	}
	return false
}

func rawText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch node.Data {
			case "script", "style", "noscript", "template", "head":
				return
			case "br":
				b.WriteByte('\n')
				return
			}
		}
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// extractBlocks turns book HTML into native semantic blocks without loading
// external resources. Kept for backward compatibility.
func extractBlocks(data []byte) []NativeBlock {
	return extractBlocksWith(data, "", nil)
}

// extractBlocksWith parses book HTML together with any EPUB stylesheets and
// embedded image/SVG assets into rich NativeBlocks.
func extractBlocksWith(data []byte, chapter string, session *Session) []NativeBlock {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	sheet := session.loadChapterStyles(chapter, doc)
	var blocks []NativeBlock

	makeBlock := func(kind string, spans []NativeSpan, st cssStyle, level int) (NativeBlock, bool) {
		cleaned, text := trimSpans(spans)
		if text == "" {
			return NativeBlock{}, false
		}
		b := NativeBlock{
			Kind:         kind,
			Text:         text,
			Level:        level,
			Align:        st.align,
			Indent:       st.indent,
			Bold:         st.hasBold && st.bold,
			Italic:       st.hasItalic && st.italic,
			MarginTop:    st.marginTop,
			MarginBottom: st.marginBottom,
		}
		if st.hasFontScale {
			b.FontScale = st.fontScale
		}
		if hasRichStyling(cleaned) || strings.ContainsRune(text, '\n') {
			b.Spans = cleaned
		}
		return b, true
	}

	emitImage := func(img image.Image, hasAlpha bool, svg []byte, alt string, st cssStyle) {
		align := st.align
		if align == "" {
			align = "center"
		}
		b := NativeBlock{
			Kind:         "image",
			Image:        img,
			HasAlpha:     hasAlpha,
			IsSVG:        len(svg) > 0,
			SVG:          svg,
			Alt:          strings.TrimSpace(alt),
			Align:        align,
			MarginTop:    st.marginTop,
			MarginBottom: st.marginBottom,
		}
		// Combine container width constraints with the image's own width / max-width.
		w := st.width
		if w.set() && st.boxWidth.set() {
			w = combineContainerWidth(st.boxWidth, w)
		}
		mw := st.maxWidth
		if st.boxMaxWidth.set() {
			mw = combineContainerWidth(st.boxMaxWidth, mw)
		}
		if !w.set() && st.boxWidth.set() {
			mw = combineContainerWidth(mw, st.boxWidth)
		}
		switch w.unit {
		case "px":
			b.WidthPx = w.val
		case "em":
			b.WidthEm = w.val
		case "%":
			b.WidthPct = w.val
		}
		switch mw.unit {
		case "px":
			b.MaxWidthPx = mw.val
		case "em":
			b.MaxWidthEm = mw.val
		case "%":
			b.MaxWidthPct = mw.val
		}
		switch st.height.unit {
		case "px":
			b.HeightPx = st.height.val
		case "em":
			b.HeightEm = st.height.val
		case "%":
			b.HeightPct = st.height.val
		}
		switch st.maxHeight.unit {
		case "px":
			b.MaxHeightPx = st.maxHeight.val
		case "em":
			b.MaxHeightEm = st.maxHeight.val
		case "%":
			b.MaxHeightPct = st.maxHeight.val
		}
		blocks = append(blocks, b)
	}

	var collectInline func(n *html.Node, ancestors []*html.Node, curStyle cssStyle, curSpan NativeSpan, emitFlush func([]NativeSpan), out *[]NativeSpan)
	collectInline = func(n *html.Node, ancestors []*html.Node, curStyle cssStyle, curSpan NativeSpan, emitFlush func([]NativeSpan), out *[]NativeSpan) {
		if n.Type == html.TextNode {
			txt := normalizeInlineText(n.Data)
			if txt != "" {
				sp := curSpan
				sp.Text = txt
				*out = appendSpan(*out, sp)
			}
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "script", "style", "noscript", "template", "head", "title", "nav", "iframe", "object":
			return
		case "br":
			sp := curSpan
			sp.Text = "\n"
			*out = appendSpan(*out, sp)
			return
		case "img":
			imgStyle := sheet.compute(n, ancestors, curStyle)
			if imgStyle.hidden {
				return
			}
			if img, hasAlpha, svg, ok := session.loadNativeImage(chapter, nodeAttr(n, "src")); ok {
				emitFlush(*out)
				*out = nil
				emitImage(img, hasAlpha, svg, nodeAttr(n, "alt"), imgStyle)
			}
			return
		case "svg":
			svgStyle := sheet.compute(n, ancestors, curStyle)
			if svgStyle.hidden {
				return
			}
			if href, alt := findSVGImageHref(n); href != "" {
				if img, hasAlpha, svg, ok := session.loadNativeImage(chapter, href); ok {
					emitFlush(*out)
					*out = nil
					emitImage(img, hasAlpha, svg, alt, svgStyle)
				}
				return
			}
			if svg := serializeSanitizedSVG(n); len(svg) > 0 {
				emitFlush(*out)
				*out = nil
				emitImage(nil, true, svg, nodeAttr(n, "aria-label"), svgStyle)
			}
			return
		}

		nextStyle := sheet.compute(n, ancestors, curStyle)
		if nextStyle.hidden {
			return
		}
		nextSpan := curSpan
		switch n.Data {
		case "strong", "b":
			nextSpan.Bold = true
		case "em", "i", "cite", "var", "dfn":
			nextSpan.Italic = true
		case "code", "kbd", "samp", "tt":
			nextSpan.Code = true
		case "u", "ins":
			nextSpan.Underline = true
		case "s", "del", "strike":
			nextSpan.Strikethrough = true
		case "sup":
			nextSpan.Sup = true
		case "sub":
			nextSpan.Sub = true
		case "a":
			if nodeAttr(n, "href") != "" {
				nextSpan.Link = true
			}
		}
		if nextStyle.hasBold {
			nextSpan.Bold = nextStyle.bold
		}
		if nextStyle.hasItalic {
			nextSpan.Italic = nextStyle.italic
		}

		nextAnc := append(ancestors, n)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collectInline(c, nextAnc, nextStyle, nextSpan, emitFlush, out)
		}
	}

	extractTable := func(tbl *html.Node, st cssStyle) {
		var rows [][]string
		headerRows := 0
		var walkRows func(*html.Node, bool)
		walkRows = func(n *html.Node, inHead bool) {
			if n.Type == html.ElementNode {
				if n.Data == "thead" {
					inHead = true
				}
				if n.Data == "tr" {
					var row []string
					isHeader := inHead
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
							if c.Data == "th" {
								isHeader = true
							}
							row = append(row, collapseSpace(rawText(c)))
						}
					}
					if len(row) > 0 {
						if isHeader && len(rows) == headerRows {
							headerRows++
						}
						rows = append(rows, row)
					}
					return
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walkRows(c, inHead)
			}
		}
		walkRows(tbl, false)
		if len(rows) == 0 {
			return
		}
		var textBuf strings.Builder
		for i, row := range rows {
			if i > 0 {
				textBuf.WriteByte('\n')
			}
			textBuf.WriteString(strings.Join(row, " | "))
		}
		blocks = append(blocks, NativeBlock{
			Kind:         "table",
			Text:         textBuf.String(),
			Rows:         rows,
			HeaderRows:   headerRows,
			MarginTop:    st.marginTop,
			MarginBottom: st.marginBottom,
		})
	}

	var loose []NativeSpan
	looseStyle := cssStyle{}
	flushLoose := func() {
		if b, ok := makeBlock("paragraph", loose, looseStyle, 0); ok {
			blocks = append(blocks, b)
		}
		loose = nil
		looseStyle = cssStyle{}
	}

	var walk func(n *html.Node, ancestors []*html.Node, parentStyle cssStyle)
	walk = func(n *html.Node, ancestors []*html.Node, parentStyle cssStyle) {
		if n.Type == html.DocumentNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, ancestors, parentStyle)
			}
			return
		}
		if n.Type == html.TextNode {
			txt := normalizeInlineText(n.Data)
			if strings.TrimSpace(txt) != "" || len(loose) > 0 {
				if len(loose) == 0 {
					looseStyle = parentStyle
				}
				loose = appendSpan(loose, NativeSpan{
					Text:   txt,
					Bold:   parentStyle.hasBold && parentStyle.bold,
					Italic: parentStyle.hasItalic && parentStyle.italic,
				})
			}
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "script", "style", "noscript", "template", "head", "title", "nav", "iframe", "object":
			return
		}

		st := sheet.compute(n, ancestors, parentStyle)
		if st.hidden {
			return
		}
		nextAnc := append(ancestors, n)

		switch n.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			flushLoose()
			level := int(n.Data[1] - '0')
			var spans []NativeSpan
			flushHeading := func(cur []NativeSpan) {
				if b, ok := makeBlock("heading", cur, st, level); ok {
					blocks = append(blocks, b)
				}
			}
			baseSpan := NativeSpan{Italic: st.hasItalic && st.italic}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, st, baseSpan, flushHeading, &spans)
			}
			flushHeading(spans)
			return
		case "p":
			flushLoose()
			var spans []NativeSpan
			flushP := func(cur []NativeSpan) {
				if b, ok := makeBlock("paragraph", cur, st, 0); ok {
					blocks = append(blocks, b)
				}
			}
			baseSpan := NativeSpan{
				Bold:   st.hasBold && st.bold,
				Italic: st.hasItalic && st.italic,
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, st, baseSpan, flushP, &spans)
			}
			flushP(spans)
			return
		case "figcaption":
			flushLoose()
			capStyle := st
			if capStyle.align == "" {
				capStyle.align = "center"
			}
			var spans []NativeSpan
			flushCap := func(cur []NativeSpan) {
				if b, ok := makeBlock("caption", cur, capStyle, 0); ok {
					blocks = append(blocks, b)
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, capStyle, NativeSpan{}, flushCap, &spans)
			}
			flushCap(spans)
			return
		case "blockquote":
			flushLoose()
			var spans []NativeSpan
			flushQ := func(cur []NativeSpan) {
				if b, ok := makeBlock("quote", cur, st, 0); ok {
					blocks = append(blocks, b)
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, st, NativeSpan{}, flushQ, &spans)
			}
			flushQ(spans)
			return
		case "li":
			flushLoose()
			var spans []NativeSpan
			flushLI := func(cur []NativeSpan) {
				if b, ok := makeBlock("list", cur, st, 0); ok {
					blocks = append(blocks, b)
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, st, NativeSpan{}, flushLI, &spans)
			}
			flushLI(spans)
			return
		case "pre":
			flushLoose()
			if text := strings.TrimSpace(rawText(n)); text != "" {
				blocks = append(blocks, NativeBlock{
					Kind:         "code",
					Text:         text,
					MarginTop:    st.marginTop,
					MarginBottom: st.marginBottom,
				})
			}
			return
		case "table":
			flushLoose()
			extractTable(n, st)
			return
		case "hr":
			flushLoose()
			blocks = append(blocks, NativeBlock{Kind: "divider"})
			return
		case "br":
			if len(loose) > 0 {
				loose = appendSpan(loose, NativeSpan{Text: "\n"})
			}
			return
		case "img":
			flushLoose()
			if img, hasAlpha, svg, ok := session.loadNativeImage(chapter, nodeAttr(n, "src")); ok {
				emitImage(img, hasAlpha, svg, nodeAttr(n, "alt"), st)
			}
			return
		case "svg":
			flushLoose()
			if href, alt := findSVGImageHref(n); href != "" {
				if img, hasAlpha, svg, ok := session.loadNativeImage(chapter, href); ok {
					emitImage(img, hasAlpha, svg, alt, st)
				}
				return
			}
			if svg := serializeSanitizedSVG(n); len(svg) > 0 {
				emitImage(nil, true, svg, nodeAttr(n, "aria-label"), st)
			}
			return
		case "div", "section", "article", "main", "header", "footer", "aside", "figure", "ul", "ol", "dl", "dt", "dd", "body", "html":
			flushLoose()
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, nextAnc, st)
			}
			flushLoose()
			return
		}

		// Inline wrapper outside a <p> (e.g., <span>, <strong>, <em>, <a>).
		if len(loose) == 0 {
			looseStyle = st
		}
		var spans []NativeSpan
		flushInline := func(cur []NativeSpan) {
			if b, ok := makeBlock("paragraph", cur, looseStyle, 0); ok {
				blocks = append(blocks, b)
			}
		}
		baseSpan := NativeSpan{
			Bold:   st.hasBold && st.bold,
			Italic: st.hasItalic && st.italic,
		}
		collectInline(n, ancestors, parentStyle, baseSpan, func(cur []NativeSpan) {
			loose = append(loose, cur...)
			flushInline(loose)
			loose = nil
		}, &spans)
		for _, sp := range spans {
			loose = appendSpan(loose, sp)
		}
	}

	walk(doc, nil, cssStyle{})
	flushLoose()
	return blocks
}
