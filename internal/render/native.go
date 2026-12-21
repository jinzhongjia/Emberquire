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
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"

	"emberquire/internal/mathml"
)

const maxInlineImageBytes = 16 << 20

// NativeLink is the parsed destination of a link span. Internal links point
// at a spine index and optional fragment; external links are http/https URLs.
type NativeLink struct {
	External bool
	URL      string
	Spine    int
	Fragment string
}

// NativeSpan is one styled inline run within a NativeBlock.
type NativeSpan struct {
	Text            string
	Bold            bool
	Italic          bool
	Code            bool
	Underline       bool
	Strikethrough   bool
	Overline        bool
	Sup             bool
	Sub             bool
	Link            bool
	Href            *NativeLink
	Note            bool
	Color           string // CSS color accepted by contrast policy, or ""
	BackgroundColor string
	FontFamily      string
	LetterSpacing   float32 // em
	WordSpacing     float32 // em
	LineHeight      float32 // multiplier, 0 unset
	TextTransform   string  // "", "none", "uppercase", ...
	SmallCaps       bool
	WhiteSpace      string
	VerticalAlign   string
	Ruby            []string // ruby annotations (rt text layers), base is Text
	Direction       string   // "", "ltr", "rtl"
	Lang            string
	WritingMode     string
	TextCombine     string       // "", "all", "digits", "digits N"
	Math            *mathml.Node // presentation MathML for inline 2D layout; Text is linear text

	srcs []spanSource // DOM provenance for CFI mapping during extraction
}

// NativeMedia is a parsed <audio> or <video> element. Sources are ordered
// manifest resources; playable ones are those MyGo's media stack handles.
type NativeMedia struct {
	Kind           string // "audio" or "video"
	Sources        []NativeMediaSource
	Poster         image.Image
	PosterAlt      string
	Title          string
	Loop           bool
	FallbackReason string // "unsupported-format", "no-resource", ""
	// FallbackPath/FallbackMediaType identify the first manifest media
	// resource even when MyGo cannot play it, so it can still be exported
	// and opened in the system player.
	FallbackPath      string
	FallbackMediaType string
}

// NativeMediaSource is one candidate media resource from the manifest.
type NativeMediaSource struct {
	Path      string
	MediaType string
	Src       string
}

// NativeTableCell is one table cell with its HTML span attributes.
type NativeTableCell struct {
	Text    string
	ColSpan int
	RowSpan int
	Header  bool
	Align   string
}

// FixedBox is the resolved position of a block within a fixed-layout page's
// viewport coordinate system (CSS px). Missing dimensions are left false.
type FixedBox struct {
	X, Y, W, H             float32
	HasX, HasY, HasW, HasH bool
	ZIndex                 int
}

// FixedLayout carries fixed-layout (pre-paginated) metadata for a NativePage.
type FixedLayout struct {
	Width, Height float32
	Guessed       bool   // true when the viewport fell back to 1200x1600
	PageSpread    string // "left", "right", "center" or ""
	Spread        string // effective rendition:spread
	SVG           bool   // entire spine item is a standalone SVG document
	Background    *NativeBlock
}

// NativeBlock is one semantic unit of a natively rendered page. Kind is one
// of "heading", "paragraph", "quote", "list", "code", "divider", "image",
// "caption", "table", "math", "audio" or "video". Level is the heading
// level (1-6) for headings.
type NativeBlock struct {
	Kind         string
	Text         string
	Spans        []NativeSpan
	Anchors      []string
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
	Cells        [][]NativeTableCell
	HeaderRows   int

	// Extended CSS properties mapped from the cascade. Empty/zero means the
	// property was not set or was rejected by the publisher-style policy.
	TextColor         string
	BackgroundColor   string
	FontFamily        string
	Lang              string
	WritingMode       string
	TextCombine       string
	LineHeight        float32
	LetterSpacing     float32
	WordSpacing       float32
	TextTransform     string
	SmallCaps         bool
	WhiteSpace        string
	VerticalAlign     string
	TextAlignLast     string
	Direction         string
	Hyphens           string
	Float             string
	MarginLeft        float32
	MarginRight       float32
	PaddingTop        float32
	PaddingRight      float32
	PaddingBottom     float32
	PaddingLeft       float32
	BorderTopWidth    float32
	BorderRightWidth  float32
	BorderBottomWidth float32
	BorderLeftWidth   float32
	BorderTopStyle    string
	BorderRightStyle  string
	BorderBottomStyle string
	BorderLeftStyle   string
	BorderTopColor    string
	BorderRightColor  string
	BorderBottomColor string
	BorderLeftColor   string
	PageBreakBefore   string
	PageBreakAfter    string
	PageBreakInside   string
	BreakBefore       string
	BreakAfter        string
	BreakInside       string
	ListStyleType     string
	ListMarker        string
	OrderedList       bool
	FirstLetterScale  float32

	// Fixed-layout placement and absolute CSS font size (CSS px). Fixed is
	// nil for normal-flow blocks.
	Fixed       *FixedBox
	FixedFontPx float32

	// Math carries a display MathML formula (Text is its linearized form).
	Math        *mathml.Node
	MathDisplay bool

	// Media carries a parsed <audio>/<video> element.
	Media *NativeMedia

	// CFI is the full EPUB CFI locating the first source character/element of
	// this block, and CFIEnd the exclusive end of its source text range
	// (empty for non-EPUB formats).
	CFI    string
	CFIEnd string

	src *blockSource // collector provenance consumed by addBlock
}

// NativePage is what the native reader draws for one chapter or page.
// Image is set for bitmap formats (PDF, CBZ, CBR); Blocks is set for text
// formats. Callers own the returned images.
type NativePage struct {
	Title         string
	Blocks        []NativeBlock
	Image         image.Image
	WritingMode   string // "horizontal-tb", "vertical-rl", "vertical-lr"
	PageDirection string // effective page progression: "ltr" or "rtl"
	Fixed         *FixedLayout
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
		blocks, pres := extractNativeWithOptions(data, "", s, extractOptions{})
		page.Blocks, page.WritingMode, page.PageDirection = s.presented(blocks, pres, "")
	case s.mobi != nil:
		blocks, pres := extractNativeWithOptions([]byte(s.mobi.Sections[index].HTML), "", s, extractOptions{})
		page.Blocks, page.WritingMode, page.PageDirection = s.presented(blocks, pres, "")
	case s.epub != nil:
		name := s.epub.Spine[index]
		data, media, err := s.epub.Resource(name)
		if err != nil {
			return nil, err
		}
		if index < len(s.epub.SpineItems) && s.epub.SpineItems[index].EffectiveLayout() == "pre-paginated" {
			if err := s.buildFixedPage(page, index, name, media, data); err != nil {
				return nil, err
			}
			pm := &pageCFIMap{spine: index, fixed: true}
			s.storePageMap(index, pm)
			s.annotateBlockCFIs(page.Blocks, pm, index)
			break
		}
		if media != "application/xhtml+xml" && media != "text/html" {
			return nil, fmt.Errorf("unsupported EPUB page type %q", media)
		}
		doc, err := html.Parse(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		collector := newCFICollector(doc)
		blocks, pres := extractNativeDocWithOptions(doc, name, s, extractOptions{cfi: collector})
		page.Blocks, page.WritingMode, page.PageDirection = s.presented(blocks, pres, s.epub.Rendition.PageProgressionDirection)
		pm := s.buildPageMap(index, doc, page.Blocks, collector)
		s.storePageMap(index, pm)
		s.annotateBlockCFIs(page.Blocks, pm, index)
	default:
		return nil, errors.New("unsupported native format")
	}
	if page.Image != nil && page.Fixed == nil {
		page.WritingMode = "horizontal-tb"
		page.PageDirection = "ltr"
	}
	if page.Image == nil && len(page.Blocks) == 0 {
		page.Blocks = []NativeBlock{{Kind: "paragraph", Text: "此页没有可显示的内容。"}}
	}
	return page, nil
}

// presented fills page writing mode and effective page progression from the
// parsed chapter presentation. An explicit spine page-progression-direction
// wins; otherwise vertical-rl defaults to right-to-left, and vertical-lr to
// left-to-right.
func (s *Session) presented(blocks []NativeBlock, pres nativePresentation, bookDirection string) ([]NativeBlock, string, string) {
	writing := pres.WritingMode
	if writing == "" {
		writing = "horizontal-tb"
	}
	dir := strings.ToLower(strings.TrimSpace(bookDirection))
	if dir != "rtl" && dir != "ltr" {
		switch writing {
		case "vertical-rl":
			dir = "rtl"
		case "vertical-lr":
			dir = "ltr"
		default:
			if pres.Direction == "rtl" {
				dir = "rtl"
			} else {
				dir = "ltr"
			}
		}
	}
	return blocks, writing, dir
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
	budget := 0
	parseSheet := func(src, basePath string, stack map[string]bool) {
		ctx := &cssParseContext{session: s, basePath: basePath, stack: stack, total: &budget, viewportW: readerViewportWidth}
		sheet.merge(parseCSSWithContext(src, ctx))
	}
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
									parseSheet(string(cssBytes), name, map[string]bool{name: true})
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
					parseSheet(b.String(), chapter, map[string]bool{})
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if s != nil {
		sheet.session = s
	}
	return sheet
}

// resolveNativeColors applies the publisher-style contrast policy. Text color
// is first evaluated against the theme background; background color is then
// evaluated against the effective text color and composited over the theme
// background. If a book background is adopted, the text color is revalidated
// on it (falling back to the theme foreground) and the background is checked
// once more with the final text color. Empty strings mean "fall back to the
// theme color".
func resolveNativeColors(s *Session, st cssStyle) (textColor, backgroundColor string) {
	if s == nil || !s.publisherStyles {
		return "", ""
	}
	themeBg := s.readerBackground()
	themeFg := s.readerForeground()

	fg := themeFg
	fgBook := false
	if st.hasColor && !st.textColor.current && wcagContrastRatio(st.textColor, themeBg) >= 4.5 {
		fg = st.textColor
		fgBook = true
	}

	bg := themeBg
	bgBook := false
	var adoptedBg cssColor
	if st.hasBackground && !st.background.current && st.background.A > 0 {
		comp := st.background.over(themeBg)
		if comp.A != 255 {
			comp.A = 255
		}
		if wcagContrastRatio(fg, comp) >= 4.5 {
			bg = comp
			adoptedBg = comp
			bgBook = true
		}
	}

	if bgBook {
		if fgBook && wcagContrastRatio(fg, bg) < 4.5 {
			fg = themeFg
			fgBook = false
		}
		if wcagContrastRatio(fg, bg) < 4.5 {
			bg = themeBg
			bgBook = false
			adoptedBg = cssColor{}
		}
	}
	// Final defensive pass: keep the pair valid or fall back to theme colors.
	if fgBook && wcagContrastRatio(fg, bg) < 4.5 {
		fg = themeFg
		fgBook = false
	}
	if bgBook && wcagContrastRatio(fg, bg) < 4.5 {
		bgBook = false
		adoptedBg = cssColor{}
	}
	if fgBook {
		textColor = fg.hex()
	}
	if bgBook {
		backgroundColor = adoptedBg.hex()
	}
	return textColor, backgroundColor
}

// nativeColorFor resolves a standalone foreground color against the theme
// background (used for non-text decorations such as borders).
func nativeColorFor(s *Session, c cssColor, has bool) string {
	var st cssStyle
	st.hasColor, st.textColor = has, c
	text, _ := resolveNativeColors(s, st)
	return text
}

// nativeBackgroundFor resolves a background using the theme foreground as the
// actual text color when no foreground color accompanies it.
func nativeBackgroundFor(s *Session, c cssColor, has bool) string {
	var st cssStyle
	st.hasBackground, st.background = has, c
	_, bg := resolveNativeColors(s, st)
	return bg
}

func applyBlockStyle(b *NativeBlock, st cssStyle, s *Session) {
	b.TextColor, b.BackgroundColor = resolveNativeColors(s, st)
	if st.resolvedFontFamily != "" {
		b.FontFamily = st.resolvedFontFamily
	}
	if st.hasLineHeight {
		b.LineHeight = st.lineHeight
	}
	if st.hasLetterSpacing {
		b.LetterSpacing = st.letterSpacing
	}
	if st.hasWordSpacing {
		b.WordSpacing = st.wordSpacing
	}
	b.TextTransform = st.textTransform
	b.SmallCaps = st.smallCaps
	b.WhiteSpace = st.whiteSpace
	b.VerticalAlign = st.verticalAlign
	b.TextAlignLast = st.textAlignLast
	b.Direction = st.direction
	b.Lang = st.lang
	b.WritingMode = st.writingMode
	b.TextCombine = st.textCombine
	b.Hyphens = st.hyphens
	b.Float = st.float
	b.MarginLeft = st.marginLeft
	b.MarginRight = st.marginRight
	b.PaddingTop = st.paddingTop
	b.PaddingRight = st.paddingRight
	b.PaddingBottom = st.paddingBottom
	b.PaddingLeft = st.paddingLeft
	b.BorderTopWidth = st.borderTopWidth
	b.BorderRightWidth = st.borderRightWidth
	b.BorderBottomWidth = st.borderBottomWidth
	b.BorderLeftWidth = st.borderLeftWidth
	b.BorderTopStyle = st.borderTopStyle
	b.BorderRightStyle = st.borderRightStyle
	b.BorderBottomStyle = st.borderBottomStyle
	b.BorderLeftStyle = st.borderLeftStyle
	b.BorderTopColor = nativeColorFor(s, st.borderTopColor, st.hasBorderTopColor)
	b.BorderRightColor = nativeColorFor(s, st.borderRightColor, st.hasBorderRightCol)
	b.BorderBottomColor = nativeColorFor(s, st.borderBottomColor, st.hasBorderBottomCol)
	b.BorderLeftColor = nativeColorFor(s, st.borderLeftColor, st.hasBorderLeftCol)
	b.PageBreakBefore = st.pageBreakBefore
	b.PageBreakAfter = st.pageBreakAfter
	b.PageBreakInside = st.pageBreakInside
	b.BreakBefore = st.breakBefore
	b.BreakAfter = st.breakAfter
	b.BreakInside = st.breakInside
	if st.listStyleType != "" {
		b.ListStyleType = st.listStyleType
	}
}

func applySpanStyle(sp *NativeSpan, st cssStyle, s *Session) {
	if st.hasBold {
		sp.Bold = st.bold
	}
	if st.hasItalic {
		sp.Italic = st.italic
	}
	sp.Color, sp.BackgroundColor = resolveNativeColors(s, st)
	if st.resolvedFontFamily != "" {
		sp.FontFamily = st.resolvedFontFamily
	}
	if st.hasLineHeight {
		sp.LineHeight = st.lineHeight
	}
	if st.hasLetterSpacing {
		sp.LetterSpacing = st.letterSpacing
	}
	if st.hasWordSpacing {
		sp.WordSpacing = st.wordSpacing
	}
	sp.TextTransform = st.textTransform
	sp.SmallCaps = st.smallCaps
	sp.WhiteSpace = st.whiteSpace
	sp.VerticalAlign = st.verticalAlign
	switch st.verticalAlign {
	case "super":
		sp.Sup, sp.Sub = true, false
	case "sub":
		sp.Sub, sp.Sup = true, false
	}
	if st.underline {
		sp.Underline = true
	}
	if st.lineThrough() {
		sp.Strikethrough = true
	}
	if st.overline {
		sp.Overline = true
	}
	if st.direction != "" {
		sp.Direction = st.direction
	}
	if st.lang != "" {
		sp.Lang = st.lang
	}
	if st.writingMode != "" {
		sp.WritingMode = st.writingMode
	}
	if st.textCombine != "" {
		sp.TextCombine = st.textCombine
	}
}

func (st cssStyle) lineThrough() bool {
	return st.strikeThrough
}

func baseSpanForStyle(st cssStyle, s *Session) NativeSpan {
	var sp NativeSpan
	applySpanStyle(&sp, st, s)
	return sp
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

func parseTableSpan(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 1
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 {
		return 1
	}
	if v > 100 {
		return 100
	}
	return v
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func normalizeInlineTextForStyle(s, whiteSpace string) string {
	switch whiteSpace {
	case "pre", "pre-wrap", "break-spaces":
		return strings.ReplaceAll(s, "\r\n", "\n")
	case "pre-line":
		lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
		for i, line := range lines {
			lines[i] = normalizeInlineText(line)
		}
		return strings.Join(lines, "\n")
	default:
		return normalizeInlineText(s)
	}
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

func sameNativeLink(a, b *NativeLink) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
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
			prev.Overline == span.Overline &&
			prev.Sup == span.Sup &&
			prev.Sub == span.Sub &&
			prev.Link == span.Link &&
			prev.Note == span.Note &&
			prev.Color == span.Color &&
			prev.BackgroundColor == span.BackgroundColor &&
			prev.FontFamily == span.FontFamily &&
			prev.LetterSpacing == span.LetterSpacing &&
			prev.WordSpacing == span.WordSpacing &&
			prev.LineHeight == span.LineHeight &&
			prev.TextTransform == span.TextTransform &&
			prev.SmallCaps == span.SmallCaps &&
			prev.WhiteSpace == span.WhiteSpace &&
			prev.VerticalAlign == span.VerticalAlign &&
			prev.Direction == span.Direction &&
			prev.Lang == span.Lang &&
			prev.WritingMode == span.WritingMode &&
			prev.TextCombine == span.TextCombine &&
			prev.Math == nil && span.Math == nil &&
			sameRuby(prev.Ruby, span.Ruby) &&
			sameNativeLink(prev.Href, span.Href) {
			prev.Text += span.Text
			if len(span.srcs) > 0 {
				prev.srcs = append(prev.srcs, span.srcs...)
			}
			return spans
		}
	}
	return append(spans, span)
}

func sameRuby(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func trimSpans(spans []NativeSpan) ([]NativeSpan, string) {
	if len(spans) == 0 {
		return nil, ""
	}
	out := make([]NativeSpan, len(spans))
	copy(out, spans)
	// Trim leading spaces/newlines.
	for len(out) > 0 {
		old := out[0].Text
		trimmed := strings.TrimLeft(old, " \t\n\r")
		if trimmed == "" {
			out = out[1:]
			continue
		}
		if trimmed != old {
			removed := utf8.RuneCountInString(old) - utf8.RuneCountInString(trimmed)
			out[0].Text = trimmed
			if len(out[0].srcs) > 0 && removed > 0 {
				out[0].srcs = trimSpanSourcesLeft(out[0].srcs, removed)
			}
		}
		break
	}
	// Trim trailing spaces/newlines.
	for len(out) > 0 {
		last := &out[len(out)-1]
		old := last.Text
		trimmed := strings.TrimRight(old, " \t\n\r")
		if trimmed == "" {
			out = out[:len(out)-1]
			continue
		}
		if trimmed != old {
			removed := utf8.RuneCountInString(old) - utf8.RuneCountInString(trimmed)
			last.Text = trimmed
			if len(last.srcs) > 0 && removed > 0 {
				last.srcs = trimSpanSourcesRight(last.srcs, removed)
			}
		}
		break
	}
	// Clean spaces directly adjacent to intentional newlines.
	for i := range out {
		if strings.ContainsRune(out[i].Text, '\n') {
			old := out[i].Text
			lines := strings.Split(old, "\n")
			for j := range lines {
				lines[j] = strings.TrimSpace(lines[j])
			}
			newText := strings.Join(lines, "\n")
			if newText != old {
				if len(out[i].srcs) > 0 {
					out[i].srcs = realignSpanSources(old, out[i].srcs, newText)
				}
				out[i].Text = newText
			}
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
		if sp.Bold || sp.Italic || sp.Code || sp.Underline || sp.Strikethrough || sp.Overline ||
			sp.Sup || sp.Sub || sp.Link || sp.Note || sp.Href != nil ||
			sp.Color != "" || sp.BackgroundColor != "" || sp.FontFamily != "" ||
			sp.LetterSpacing != 0 || sp.WordSpacing != 0 || sp.LineHeight != 0 ||
			sp.TextTransform != "" || sp.SmallCaps || sp.WhiteSpace != "" || sp.VerticalAlign != "" ||
			len(sp.Ruby) > 0 || sp.Direction != "" || sp.Lang != "" || sp.TextCombine != "" {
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
			case "math":
				if text := mathml.Linearize(node); text != "" {
					b.WriteString(text)
					b.WriteByte(' ')
				}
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
	return extractBlocksWithOptions(data, chapter, session, extractOptions{})
}

type nativePresentation struct {
	WritingMode string
	Direction   string
	Lang        string
}

func extractBlocksWithOptions(data []byte, chapter string, session *Session, opts extractOptions) []NativeBlock {
	blocks, _ := extractNativeWithOptions(data, chapter, session, opts)
	return blocks
}

func extractNativeWithOptions(data []byte, chapter string, session *Session, opts extractOptions) ([]NativeBlock, nativePresentation) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, nativePresentation{}
	}
	return extractNativeDocWithOptions(doc, chapter, session, opts)
}

func extractNativeDocWithOptions(doc *html.Node, chapter string, session *Session, opts extractOptions) ([]NativeBlock, nativePresentation) {
	var presentation nativePresentation
	sheet := session.loadChapterStyles(chapter, doc)
	var blocks []NativeBlock
	collector := opts.cfi

	spineIndex := newSpineIndex(session)
	chapterSpine := -1
	if len(spineIndex) > 0 && chapter != "" {
		if index, ok := spineIndex[chapter]; ok {
			chapterSpine = index
		}
	}
	chapterDocs := make(map[int]*html.Node)
	if chapterSpine >= 0 {
		chapterDocs[chapterSpine] = doc
	}
	docForSpine := func(index int) *html.Node {
		if index == chapterSpine {
			return doc
		}
		if cached, ok := chapterDocs[index]; ok {
			return cached
		}
		parsed := session.parseSpineDoc(index)
		chapterDocs[index] = parsed
		return parsed
	}
	targetNode := func(link *NativeLink) *html.Node {
		if link == nil || link.External || link.Fragment == "" {
			return nil
		}
		return findElementByID(docForSpine(link.Spine), link.Fragment)
	}
	linkIsNote := func(n *html.Node, ancestors []*html.Node, link *NativeLink) bool {
		if link == nil || link.External {
			return false
		}
		target := targetNode(link)
		if target == nil {
			return false
		}
		if isNoteReferenceSource(n) || isNoteTarget(target) {
			return true
		}
		if link.Fragment == "" {
			return false
		}
		text := strings.TrimSpace(rawText(n))
		marker := containsTag(n, "sup") || hasAncestorTag(ancestors, "sup") || isFootnoteMarker(text)
		if !marker {
			return false
		}
		return noteTargetShort(target)
	}

	var pendingAnchors []string
	pushAnchors := func(ids []string) func() {
		if len(ids) == 0 {
			return func() {}
		}
		start := len(pendingAnchors)
		pendingAnchors = append(pendingAnchors, ids...)
		return func() {
			if len(pendingAnchors) > start {
				pendingAnchors = pendingAnchors[:start]
			}
		}
	}
	addBlock := func(b NativeBlock, fixedCtx *fixedContext, extra ...string) {
		src := b.src
		b.src = nil
		if opts.fixedWidth > 0 {
			applyFixedPlacement(&b, fixedCtx, opts)
		}
		if anchors := mergeAnchors(pendingAnchors, extra); len(anchors) > 0 {
			b.Anchors = anchors
		}
		pendingAnchors = nil
		if collector != nil && opts.fixedWidth == 0 {
			if src == nil {
				src = &blockSource{}
			}
			collector.addBlock(len(blocks), src)
		}
		blocks = append(blocks, b)
	}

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
		if collector != nil {
			b.src = blockSourceFromSpans(cleaned)
		}
		if st.hasFontScale {
			b.FontScale = st.fontScale
		}
		applyBlockStyle(&b, st, session)
		if opts.fixedWidth > 0 {
			fontPx := fixedFontPxFor(st, kind, level)
			b.FixedFontPx = fontPx
			b.FontScale = fontPx / 16
		}
		if hasRichStyling(cleaned) || strings.ContainsRune(text, '\n') {
			b.Spans = cleaned
		}
		return b, true
	}

	emitImage := func(img image.Image, hasAlpha bool, svg []byte, alt string, st cssStyle, fixedCtx *fixedContext, node *html.Node) {
		align := st.align
		switch st.float {
		case "left":
			align = "left"
		case "right":
			align = "right"
		}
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
		if collector != nil {
			b.src = elementBlockSource(node, 0)
		}
		applyBlockStyle(&b, st, session)
		imgCtx := fixedCtx
		if opts.fixedWidth > 0 && isFixedPositioned(st) {
			if box := resolveFixedBox(st, opts.fixedWidth, opts.fixedHeight); box != nil {
				imgCtx = newFixedContext(*box)
			}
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
		addBlock(b, imgCtx)
	}

	var collectInline func(n *html.Node, ancestors []*html.Node, curStyle cssStyle, curSpan NativeSpan, emitFlush func([]NativeSpan), out *[]NativeSpan, fixedCtx *fixedContext)
	collectInline = func(n *html.Node, ancestors []*html.Node, curStyle cssStyle, curSpan NativeSpan, emitFlush func([]NativeSpan), out *[]NativeSpan, fixedCtx *fixedContext) {
		if n.Type == html.TextNode {
			txt, srcs := normalizeInlineTextForStyleMapped(n.Data, curStyle.whiteSpace, n)
			if txt != "" {
				sp := curSpan
				sp.Text = txt
				if collector != nil {
					sp.srcs = srcs
				}
				*out = appendSpan(*out, sp)
			}
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "script", "style", "noscript", "template", "head", "title", "nav", "iframe", "object", "audio", "video", "source":
			return
		case "br":
			sp := curSpan
			sp.Text = "\n"
			if collector != nil {
				sp.srcs = elementSource(n, 1)
			}
			*out = appendSpan(*out, sp)
			return
		case "math":
			mathStyle := sheet.compute(n, ancestors, curStyle)
			if mathStyle.hidden {
				return
			}
			linear := mathml.Linearize(n)
			if linear == "" {
				return
			}
			sp := curSpan
			applySpanStyle(&sp, mathStyle, session)
			sp.Text = linear
			sp.Math = mathml.Parse(n)
			if collector != nil {
				sp.srcs = sourceFromOrigins(mathOriginsFromLinear(n, linear))
			}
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
				emitImage(img, hasAlpha, svg, nodeAttr(n, "alt"), imgStyle, fixedCtx, n)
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
					emitImage(img, hasAlpha, svg, alt, svgStyle, fixedCtx, n)
				}
				return
			}
			if svg := serializeSanitizedSVG(n); len(svg) > 0 {
				emitFlush(*out)
				*out = nil
				emitImage(nil, true, svg, nodeAttr(n, "aria-label"), svgStyle, fixedCtx, n)
			}
			return
		}

		if n.Data == "rt" || n.Data == "rp" || n.Data == "rtc" {
			return
		}
		nextStyle := sheet.compute(n, ancestors, curStyle)
		if nextStyle.hidden {
			return
		}
		nextSpan := curSpan
		if n.Data == "ruby" {
			applySpanStyle(&nextSpan, nextStyle, session)
			for _, rs := range parseRubySpansTracked(n, nextSpan, collector != nil) {
				*out = appendSpan(*out, rs)
			}
			return
		}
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
			if rawHref := attrFold(n, "href"); rawHref != "" {
				if target, ok := resolveLinkTarget(chapter, rawHref, spineIndex); ok {
					nextSpan.Link = true
					link := target
					nextSpan.Href = &link
					if linkIsNote(n, ancestors, &link) {
						nextSpan.Note = true
					}
				}
			}
		}
		applySpanStyle(&nextSpan, nextStyle, session)

		nextAnc := append(ancestors, n)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collectInline(c, nextAnc, nextStyle, nextSpan, emitFlush, out, fixedCtx)
		}
	}

	extractTable := func(tbl *html.Node, st cssStyle, fixedCtx *fixedContext) {
		var rows [][]string
		var cells [][]NativeTableCell
		var cellNodes [][]*html.Node
		headerRows := 0
		var walkRows func(*html.Node, bool)
		walkRows = func(n *html.Node, inHead bool) {
			if n.Type == html.ElementNode {
				if n.Data == "thead" {
					inHead = true
				}
				if n.Data == "tr" {
					var row []string
					var cellRow []NativeTableCell
					var nodeRow []*html.Node
					isHeader := inHead
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
							if c.Data == "th" {
								isHeader = true
							}
							text := collapseSpace(rawText(c))
							row = append(row, text)
							nodeRow = append(nodeRow, c)
							cellRow = append(cellRow, NativeTableCell{
								Text:    text,
								ColSpan: parseTableSpan(nodeAttr(c, "colspan")),
								RowSpan: parseTableSpan(nodeAttr(c, "rowspan")),
								Header:  c.Data == "th",
								Align:   strings.ToLower(strings.TrimSpace(nodeAttr(c, "align"))),
							})
						}
					}
					if len(row) > 0 {
						if isHeader && len(rows) == headerRows {
							headerRows++
						}
						rows = append(rows, row)
						cells = append(cells, cellRow)
						cellNodes = append(cellNodes, nodeRow)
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
		var sources []spanSource
		for i, row := range rows {
			if i > 0 {
				textBuf.WriteByte('\n')
				if collector != nil {
					addGeneratedSource(&sources, rowSepNode(cellNodes, i), 1)
				}
			}
			for j, cell := range row {
				if j > 0 {
					textBuf.WriteString(" | ")
					if collector != nil {
						addGeneratedSource(&sources, cellSepNode(cellNodes, i, j), 3)
					}
				}
				textBuf.WriteString(cell)
				if collector != nil {
					raw, origins := collectOrigins(cellNodes[i][j], func(n *html.Node) bool {
						switch strings.ToLower(n.Data) {
						case "script", "style", "noscript", "template", "head":
							return true
						}
						return false
					}, linearMathOrigins)
					_, norm := normalizeOriginsCollapse(raw, origins)
					sources = append(sources, sourceFromOrigins(norm)...)
				}
			}
		}
		text := textBuf.String()
		b := NativeBlock{
			Kind:         "table",
			Text:         text,
			Rows:         rows,
			Cells:        cells,
			HeaderRows:   headerRows,
			MarginTop:    st.marginTop,
			MarginBottom: st.marginBottom,
		}
		if collector != nil {
			b.src = blockSourceFromSources(sources, utf8.RuneCountInString(text), tbl)
		}
		applyBlockStyle(&b, st, session)
		if opts.fixedWidth > 0 {
			fontPx := fixedFontPxFor(st, "table", 0)
			b.FixedFontPx = fontPx
			b.FontScale = fontPx / 16
		}
		if collector != nil {
			fixBlockSourceRunes(b.src, utf8.RuneCountInString(text), tbl)
		}
		addBlock(b, fixedCtx)
	}

	var loose []NativeSpan
	var looseAnchors []string
	var looseFixed *fixedContext
	looseStyle := cssStyle{}
	flushLoose := func() {
		if b, ok := makeBlock("paragraph", loose, looseStyle, 0); ok {
			addBlock(b, looseFixed, looseAnchors...)
		}
		loose = nil
		looseStyle = cssStyle{}
		looseAnchors = nil
		looseFixed = nil
	}

	var listStack []*listContext
	var walk func(n *html.Node, ancestors []*html.Node, parentStyle cssStyle, fixedCtx *fixedContext)
	walk = func(n *html.Node, ancestors []*html.Node, parentStyle cssStyle, fixedCtx *fixedContext) {
		if n.Type == html.DocumentNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, ancestors, parentStyle, fixedCtx)
			}
			return
		}
		if n.Type == html.TextNode {
			txt, srcs := normalizeInlineTextForStyleMapped(n.Data, parentStyle.whiteSpace, n)
			if strings.TrimSpace(txt) != "" || len(loose) > 0 {
				if len(loose) == 0 {
					looseStyle = parentStyle
					looseFixed = fixedCtx
				}
				sp := baseSpanForStyle(parentStyle, session)
				sp.Text = txt
				if collector != nil {
					sp.srcs = srcs
				}
				loose = appendSpan(loose, sp)
			}
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "script", "style", "noscript", "template", "head", "title", "nav", "iframe", "object", "source":
			return
		case "aside":
			if !opts.includeNoteAsides && isFootnoteAside(n) {
				return
			}
		}

		st := sheet.compute(n, ancestors, parentStyle)
		if st.hidden {
			return
		}
		blockCtx := fixedCtx
		if opts.fixedWidth > 0 && isFixedPositioned(st) && n.Data != "html" && n.Data != "body" {
			if box := resolveFixedBox(st, opts.fixedWidth, opts.fixedHeight); box != nil {
				blockCtx = newFixedContext(*box)
			}
		}
		if n.Data == "html" || n.Data == "body" {
			if st.writingMode != "" {
				presentation.WritingMode = st.writingMode
			}
			if st.direction != "" {
				presentation.Direction = st.direction
			}
			if st.lang != "" {
				presentation.Lang = st.lang
			}
		}
		nextAnc := append(ancestors, n)

		switch n.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			level := int(n.Data[1] - '0')
			var spans []NativeSpan
			flushHeading := func(cur []NativeSpan) {
				if b, ok := makeBlock("heading", cur, st, level); ok {
					addBlock(b, blockCtx)
				}
			}
			baseSpan := baseSpanForStyle(st, session)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, st, baseSpan, flushHeading, &spans, blockCtx)
			}
			flushHeading(spans)
			cleanup()
			return
		case "p":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			var spans []NativeSpan
			flushP := func(cur []NativeSpan) {
				if b, ok := makeBlock("paragraph", cur, st, 0); ok {
					addBlock(b, blockCtx)
				}
			}
			baseSpan := baseSpanForStyle(st, session)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, st, baseSpan, flushP, &spans, blockCtx)
			}
			flushP(spans)
			cleanup()
			return
		case "figcaption":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			capStyle := st
			if capStyle.align == "" {
				capStyle.align = "center"
			}
			var spans []NativeSpan
			flushCap := func(cur []NativeSpan) {
				if b, ok := makeBlock("caption", cur, capStyle, 0); ok {
					addBlock(b, blockCtx)
				}
			}
			capBase := baseSpanForStyle(capStyle, session)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, capStyle, capBase, flushCap, &spans, blockCtx)
			}
			flushCap(spans)
			cleanup()
			return
		case "blockquote":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			var spans []NativeSpan
			flushQ := func(cur []NativeSpan) {
				if b, ok := makeBlock("quote", cur, st, 0); ok {
					addBlock(b, blockCtx)
				}
			}
			quoteBase := baseSpanForStyle(st, session)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, st, quoteBase, flushQ, &spans, blockCtx)
			}
			flushQ(spans)
			cleanup()
			return
		case "li":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			styleType := st.listStyleType
			ordered := false
			marker := ""
			if len(listStack) > 0 {
				lc := listStack[len(listStack)-1]
				if styleType == "" {
					styleType = lc.style
				}
				ordered = lc.ordered
				num := lc.next
				if val, ok := parseHTMLIntAttr(n, "value"); ok {
					num = val
				}
				marker = formatListMarker(styleType, num, ordered)
				if ordered {
					if lc.reversed {
						lc.next = num - 1
					} else {
						lc.next = num + 1
					}
				}
			} else {
				if styleType == "" {
					styleType = "disc"
				}
				marker = formatListMarker(styleType, 1, false)
			}
			var spans []NativeSpan
			liBase := baseSpanForStyle(st, session)
			flushLI := func(cur []NativeSpan) {
				if b, ok := makeBlock("list", cur, st, 0); ok {
					b.ListMarker = marker
					b.ListStyleType = styleType
					b.OrderedList = ordered
					addBlock(b, blockCtx)
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				collectInline(c, nextAnc, st, liBase, flushLI, &spans, blockCtx)
			}
			flushLI(spans)
			cleanup()
			return
		case "pre":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			if text := strings.TrimSpace(rawText(n)); text != "" {
				b := NativeBlock{
					Kind:         "code",
					Text:         text,
					MarginTop:    st.marginTop,
					MarginBottom: st.marginBottom,
				}
				if collector != nil {
					raw, origins := collectOrigins(n, func(node *html.Node) bool {
						switch strings.ToLower(node.Data) {
						case "script", "style", "noscript", "template", "head":
							return true
						}
						return false
					}, linearMathOrigins)
					normText, normOrigins := normalizeOriginsTrim(raw, origins)
					if normText != "" {
						b.Text = normText
					}
					b.src = blockSourceFromSources(sourceFromOrigins(normOrigins), utf8.RuneCountInString(b.Text), n)
				}
				applyBlockStyle(&b, st, session)
				if opts.fixedWidth > 0 {
					fontPx := fixedFontPxFor(st, "code", 0)
					b.FixedFontPx = fontPx
					b.FontScale = fontPx / 16
				}
				addBlock(b, blockCtx)
			}
			cleanup()
			return
		case "table":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			extractTable(n, st, blockCtx)
			cleanup()
			return
		case "hr":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			b := NativeBlock{Kind: "divider"}
			if collector != nil {
				b.src = elementBlockSource(n, 0)
			}
			addBlock(b, blockCtx)
			cleanup()
			return
		case "math":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			if linear := mathml.Linearize(n); linear != "" {
				displayAttr := strings.ToLower(strings.TrimSpace(nodeAttr(n, "display")))
				display := displayAttr != "inline"
				b := NativeBlock{
					Kind:         "math",
					Text:         linear,
					Math:         mathml.Parse(n),
					MathDisplay:  display,
					MarginTop:    st.marginTop,
					MarginBottom: st.marginBottom,
				}
				if display && b.Align == "" {
					b.Align = "center"
				}
				if collector != nil {
					b.src = mathSourceFromLinear(n, linear)
				}
				applyBlockStyle(&b, st, session)
				if opts.fixedWidth > 0 {
					fontPx := fixedFontPxFor(st, "math", 0)
					b.FixedFontPx = fontPx
					b.FontScale = fontPx / 16
				}
				addBlock(b, blockCtx)
			}
			cleanup()
			return
		case "audio", "video":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			media := parseNativeMedia(n, n.Data, chapter, session)
			b := NativeBlock{
				Kind:         n.Data,
				Text:         media.Title,
				Media:        media,
				MarginTop:    st.marginTop,
				MarginBottom: st.marginBottom,
			}
			if collector != nil {
				b.src = elementBlockSource(n, 0)
			}
			applyBlockStyle(&b, st, session)
			if opts.fixedWidth > 0 {
				fontPx := fixedFontPxFor(st, n.Data, 0)
				b.FixedFontPx = fontPx
				b.FontScale = fontPx / 16
			}
			addBlock(b, blockCtx)
			cleanup()
			return
		case "source":
			return
		case "br":
			if len(loose) > 0 {
				loose = appendSpan(loose, NativeSpan{Text: "\n"})
			}
			return
		case "img":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			if img, hasAlpha, svg, ok := session.loadNativeImage(chapter, nodeAttr(n, "src")); ok {
				emitImage(img, hasAlpha, svg, nodeAttr(n, "alt"), st, blockCtx, n)
			}
			cleanup()
			return
		case "svg":
			flushLoose()
			cleanup := pushAnchors(collectNodeIDs(n))
			if href, alt := findSVGImageHref(n); href != "" {
				if img, hasAlpha, svg, ok := session.loadNativeImage(chapter, href); ok {
					emitImage(img, hasAlpha, svg, alt, st, blockCtx, n)
				}
				cleanup()
				return
			}
			if svg := serializeSanitizedSVG(n); len(svg) > 0 {
				emitImage(nil, true, svg, nodeAttr(n, "aria-label"), st, blockCtx, n)
			}
			cleanup()
			return
		case "ul", "ol":
			flushLoose()
			cleanup := pushAnchors(selfIDs(n))
			ordered := n.Data == "ol"
			styleType := st.listStyleType
			if styleType == "" {
				styleType = listStyleFromTypeAttr(n, ordered)
			}
			if styleType == "" {
				if ordered {
					styleType = "decimal"
				} else {
					styleType = "disc"
				}
			}
			lc := &listContext{ordered: ordered, style: styleType}
			if ordered {
				count := countDirectLI(n)
				start := 1
				hasStart := false
				if v, ok := parseHTMLIntAttr(n, "start"); ok {
					start = v
					hasStart = true
				}
				if hasNodeAttr(n, "reversed") {
					lc.reversed = true
					if !hasStart {
						start = count
					}
				}
				lc.start = start
				lc.next = start
			}
			listStack = append(listStack, lc)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, nextAnc, st, blockCtx)
			}
			listStack = listStack[:len(listStack)-1]
			flushLoose()
			cleanup()
			return
		case "div", "section", "article", "main", "header", "footer", "aside", "figure", "dl", "dt", "dd", "body", "html":
			flushLoose()
			cleanup := pushAnchors(selfIDs(n))
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, nextAnc, st, blockCtx)
			}
			flushLoose()
			cleanup()
			return
		}

		// Inline wrapper outside a <p> (e.g., <span>, <strong>, <em>, <a>).
		if len(loose) == 0 {
			looseStyle = st
			looseFixed = blockCtx
		}
		looseAnchors = mergeAnchors(looseAnchors, collectNodeIDs(n))
		var spans []NativeSpan
		flushInline := func(cur []NativeSpan) {
			if b, ok := makeBlock("paragraph", cur, looseStyle, 0); ok {
				addBlock(b, looseFixed, looseAnchors...)
				looseAnchors = nil
			}
		}
		baseSpan := baseSpanForStyle(st, session)
		collectInline(n, ancestors, parentStyle, baseSpan, func(cur []NativeSpan) {
			loose = append(loose, cur...)
			flushInline(loose)
			loose = nil
		}, &spans, blockCtx)
		for _, sp := range spans {
			loose = appendSpan(loose, sp)
		}
	}

	walk(doc, nil, cssStyle{}, nil)
	flushLoose()
	if opts.fixedWidth > 0 {
		sort.SliceStable(blocks, func(i, j int) bool {
			return fixedBlockZ(blocks[i]) < fixedBlockZ(blocks[j])
		})
	}
	return blocks, presentation
}
