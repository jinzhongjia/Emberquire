package render

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// FixedPageMeta is the fixed-layout metadata of one EPUB spine item without
// rendering its content. It is used for spread pairing and navigation.
type FixedPageMeta struct {
	Fixed      bool
	PageSpread string
	Spread     string
}

// FixedPageMeta returns fixed-layout metadata for the spine item at index.
func (s *Session) FixedPageMeta(index int) (FixedPageMeta, bool) {
	if s == nil || s.epub == nil || index < 0 || index >= len(s.epub.SpineItems) {
		return FixedPageMeta{}, false
	}
	item := s.epub.SpineItems[index]
	return FixedPageMeta{
		Fixed:      item.EffectiveLayout() == "pre-paginated",
		PageSpread: item.PageSpread,
		Spread:     item.EffectiveSpread(),
	}, true
}

// resolveFixedViewport applies the fixed-layout viewport fallback chain:
// XHTML meta viewport (or SVG intrinsic size) -> rendition:viewport ->
// first image intrinsic size -> 1200x1600 marked as guessed.
func resolveFixedViewport(meta, rendition string, intrinsic func() (float32, float32, bool)) (w, h float32, guessed bool) {
	if mw, mh, ok := parseViewportString(meta); ok {
		return mw, mh, false
	}
	if rw, rh, ok := parseViewportString(rendition); ok {
		return rw, rh, false
	}
	if intrinsic != nil {
		if iw, ih, ok := intrinsic(); ok && iw > 0 && ih > 0 {
			return iw, ih, false
		}
	}
	return 1200, 1600, true
}

// parseViewportString parses width/height pairs in meta viewport or
// rendition:viewport syntax. Separators may be commas, semicolons, or
// whitespace around = or :, and names are case-insensitive.
func parseViewportString(content string) (w, h float32, ok bool) {
	content = strings.ToLower(strings.TrimSpace(content))
	if content == "" {
		return 0, 0, false
	}
	replacer := strings.NewReplacer(";", " ", ",", " ", "=", " = ", ":", " : ")
	tokens := strings.Fields(replacer.Replace(content))
	parseLen := func(raw string) (float32, bool) {
		raw = strings.TrimSpace(raw)
		raw = strings.TrimSuffix(raw, "px")
		raw = strings.TrimSpace(raw)
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1_000_000 {
			return 0, false
		}
		return float32(v), true
	}
	var gotW, gotH bool
	for i := 0; i < len(tokens); i++ {
		key := tokens[i]
		if key != "width" && key != "height" {
			continue
		}
		j := i + 1
		if j < len(tokens) && (tokens[j] == "=" || tokens[j] == ":") {
			j++
		}
		if j >= len(tokens) {
			continue
		}
		val, valid := parseLen(tokens[j])
		if !valid {
			continue
		}
		if key == "width" {
			w, gotW = val, true
		} else {
			h, gotH = val, true
		}
		i = j
	}
	if !gotW || !gotH {
		return 0, 0, false
	}
	return w, h, true
}

func findElementTag(n *html.Node, tag string) *html.Node {
	tag = strings.ToLower(tag)
	var found *html.Node
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if found != nil {
			return
		}
		if node.Type == html.ElementNode && strings.ToLower(node.Data) == tag {
			found = node
			return
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return found
}

func findMetaViewport(doc *html.Node) string {
	var content string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "meta") {
			name := strings.ToLower(strings.TrimSpace(nodeAttr(n, "name")))
			if name == "viewport" {
				if v := strings.TrimSpace(nodeAttr(n, "content")); v != "" {
					content = v
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return content
}

// parseSVGDocumentSize reads width/height or viewBox from an SVG document.
func parseSVGDocumentSize(data []byte) (w, h float32, ok bool) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return 0, 0, false
	}
	svg := findElementTag(doc, "svg")
	if svg == nil {
		return 0, 0, false
	}
	if viewBox := strings.TrimSpace(nodeAttr(svg, "viewBox")); viewBox != "" {
		fields := strings.FieldsFunc(viewBox, func(r rune) bool {
			return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r'
		})
		if len(fields) == 4 {
			if vw, err1 := strconv.ParseFloat(fields[2], 64); err1 == nil {
				if vh, err2 := strconv.ParseFloat(fields[3], 64); err2 == nil && vw > 0 && vh > 0 && vw <= 1_000_000 && vh <= 1_000_000 {
					return float32(vw), float32(vh), true
				}
			}
		}
	}
	parseDim := func(raw string) (float32, bool) {
		raw = strings.ToLower(strings.TrimSpace(raw))
		if raw == "" || strings.HasSuffix(raw, "%") {
			return 0, false
		}
		raw = strings.TrimSuffix(raw, "px")
		v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1_000_000 {
			return 0, false
		}
		return float32(v), true
	}
	sw, wok := parseDim(nodeAttr(svg, "width"))
	sh, hok := parseDim(nodeAttr(svg, "height"))
	if wok && hok {
		return sw, sh, true
	}
	return 0, 0, false
}

func nodeText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}

// quickImageCandidate reports whether the document body contains only a
// single image (img or svg>image) possibly wrapped in plain containers.
func quickImageCandidate(doc *html.Node) (src, alt string, ok bool) {
	body := findElementTag(doc, "body")
	if body == nil {
		body = doc
	}
	var foundSrc, foundAlt string
	count := 0
	var visit func(*html.Node) bool
	visit = func(n *html.Node) bool {
		switch n.Type {
		case html.TextNode:
			return strings.TrimSpace(n.Data) == ""
		case html.CommentNode:
			return true
		case html.DocumentNode:
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if !visit(c) {
					return false
				}
			}
			return true
		case html.ElementNode:
			tag := strings.ToLower(n.Data)
			switch tag {
			case "script", "style", "noscript", "template", "head", "title", "meta", "link":
				return true
			case "img":
				if count > 0 {
					return false
				}
				s := strings.TrimSpace(nodeAttr(n, "src"))
				if s == "" {
					return false
				}
				foundSrc, foundAlt = s, nodeAttr(n, "alt")
				count++
				return true
			case "svg":
				if count > 0 {
					return false
				}
				href, a := findSVGImageHref(n)
				if strings.TrimSpace(href) == "" {
					return false
				}
				// Reject SVG wrappers that also contain visible text shapes.
				var hasTextOrShape bool
				var scan func(*html.Node)
				scan = func(node *html.Node) {
					if node.Type == html.ElementNode {
						switch strings.ToLower(node.Data) {
						case "text", "tspan", "path", "rect", "circle", "ellipse", "line", "polygon", "polyline":
							hasTextOrShape = true
						}
					}
					for c := node.FirstChild; c != nil; c = c.NextSibling {
						scan(c)
					}
				}
				scan(n)
				if hasTextOrShape {
					return false
				}
				foundSrc, foundAlt = href, a
				count++
				return true
			case "br", "hr", "input", "button", "select", "textarea", "table", "ul", "ol":
				return false
			default:
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if !visit(c) {
						return false
					}
				}
				return true
			}
		}
		return true
	}
	if !visit(body) || count != 1 {
		return "", "", false
	}
	return foundSrc, foundAlt, true
}

func (s *Session) intrinsicImageSize(chapter, raw string) (float32, float32, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, 0, false
	}
	if strings.HasPrefix(raw, "data:") {
		if img, _, svg, ok := s.loadNativeImage(chapter, raw); ok {
			if img != nil {
				b := img.Bounds()
				return float32(b.Dx()), float32(b.Dy()), true
			}
			if len(svg) > 0 {
				return parseSVGDocumentSize(svg)
			}
		}
		return 0, 0, false
	}
	if s == nil || s.epub == nil || chapter == "" {
		return 0, 0, false
	}
	name, valid := resolveEPUBPath(chapter, raw)
	if !valid {
		return 0, 0, false
	}
	data, media, err := s.epub.Resource(name)
	if err != nil || len(data) == 0 || len(data) > maxInlineImageBytes {
		return 0, 0, false
	}
	if media == "image/svg+xml" {
		return parseSVGDocumentSize(data)
	}
	if !strings.HasPrefix(media, "image/") || !allowedMedia(media) {
		return 0, 0, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return float32(cfg.Width), float32(cfg.Height), true
}

// firstDocImageSize finds the first image in a parsed document and returns
// its intrinsic size for the fixed-layout viewport fallback chain.
func (s *Session) firstDocImageSize(chapter string, doc *html.Node) (float32, float32, bool) {
	var src string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if src != "" {
			return
		}
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "img" {
				if v := strings.TrimSpace(nodeAttr(n, "src")); v != "" {
					src = v
					return
				}
			}
			if tag == "image" {
				for _, key := range []string{"href", "xlink:href"} {
					if v := strings.TrimSpace(nodeAttr(n, key)); v != "" {
						src = v
						return
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if src == "" {
		return 0, 0, false
	}
	return s.intrinsicImageSize(chapter, src)
}

func (s *Session) directionFromDoc(doc *html.Node) nativePresentation {
	var pres nativePresentation
	for _, tag := range []string{"html", "body"} {
		n := findElementTag(doc, tag)
		if n == nil {
			continue
		}
		if dir := strings.ToLower(strings.TrimSpace(attrFold(n, "dir"))); dir == "ltr" || dir == "rtl" {
			pres.Direction = dir
		}
		if lang := strings.TrimSpace(attrFold(n, "lang")); lang != "" {
			pres.Lang = lang
		}
	}
	return pres
}

func (s *Session) buildFixedPage(page *NativePage, index int, name, media string, data []byte) error {
	item := s.epub.SpineItems[index]
	fixed := &FixedLayout{
		PageSpread: item.PageSpread,
		Spread:     item.EffectiveSpread(),
	}
	page.Fixed = fixed
	bookDir := ""
	if s.epub != nil {
		bookDir = s.epub.Rendition.PageProgressionDirection
	}

	if media == "image/svg+xml" {
		doc, err := html.Parse(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("parse SVG page: %w", err)
		}
		svgSize := func() (float32, float32, bool) {
			if w, h, ok := parseSVGDocumentSize(data); ok {
				return w, h, true
			}
			return s.firstDocImageSize(name, doc)
		}
		var meta string
		var w, h float32
		var guessed bool
		if sw, sh, ok := parseSVGDocumentSize(data); ok {
			w, h = sw, sh
		} else {
			w, h, guessed = resolveFixedViewport(meta, item.Viewport, svgSize)
		}
		fixed.Width, fixed.Height, fixed.Guessed = w, h, guessed
		fixed.SVG = true
		clean := sanitizeSVGBytes(data)
		alt := ""
		if svg := findElementTag(doc, "svg"); svg != nil {
			alt = nodeAttr(svg, "aria-label")
			if alt == "" {
				if title := findElementTag(svg, "title"); title != nil {
					alt = nodeText(title)
				}
			}
		}
		box := &FixedBox{X: 0, Y: 0, W: w, H: h, HasX: true, HasY: true, HasW: true, HasH: true}
		if len(clean) > 0 {
			page.Blocks = []NativeBlock{{
				Kind: "image", IsSVG: true, SVG: clean, HasAlpha: true, Alt: alt,
				Align: "center", Fixed: box,
			}}
		}
		_, page.WritingMode, page.PageDirection = s.presented(nil, s.directionFromDoc(doc), bookDir)
		return nil
	}
	if media != "application/xhtml+xml" && media != "text/html" {
		return fmt.Errorf("unsupported EPUB page type %q", media)
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("parse fixed page: %w", err)
	}
	meta := findMetaViewport(doc)
	pres := s.directionFromDoc(doc)

	// Quick path: a single image page becomes a bitmap page, reusing the
	// PDF/CBZ bitmap and spread rendering in the UI.
	if src, alt, ok := quickImageCandidate(doc); ok {
		if img, hasAlpha, svg, loaded := s.loadNativeImage(name, src); loaded {
			if img != nil {
				bounds := img.Bounds()
				iw, ih := float32(bounds.Dx()), float32(bounds.Dy())
				w, h, guessed := resolveFixedViewport(meta, item.Viewport, func() (float32, float32, bool) {
					return iw, ih, true
				})
				fixed.Width, fixed.Height, fixed.Guessed = w, h, guessed
				page.Image = img
				_ = hasAlpha
				_, page.WritingMode, page.PageDirection = s.presented(nil, pres, bookDir)
				return nil
			}
			if len(svg) > 0 {
				intrinsic := func() (float32, float32, bool) {
					if w, h, ok := parseSVGDocumentSize(svg); ok {
						return w, h, true
					}
					return 0, 0, false
				}
				w, h, guessed := resolveFixedViewport(meta, item.Viewport, intrinsic)
				fixed.Width, fixed.Height, fixed.Guessed = w, h, guessed
				fixed.SVG = true
				box := &FixedBox{X: 0, Y: 0, W: w, H: h, HasX: true, HasY: true, HasW: true, HasH: true}
				page.Blocks = []NativeBlock{{
					Kind: "image", IsSVG: true, SVG: svg, HasAlpha: true, Alt: alt,
					Align: "center", Fixed: box,
				}}
				_, page.WritingMode, page.PageDirection = s.presented(nil, pres, bookDir)
				return nil
			}
		}
	}

	w, h, guessed := resolveFixedViewport(meta, item.Viewport, func() (float32, float32, bool) {
		return s.firstDocImageSize(name, doc)
	})
	fixed.Width, fixed.Height, fixed.Guessed = w, h, guessed

	sheet := s.loadChapterStyles(name, doc)
	fixed.Background = s.findFixedBackground(name, doc, sheet)
	blocks, extractedPres := extractNativeDocWithOptions(doc, name, s, extractOptions{
		fixedWidth:  w,
		fixedHeight: h,
		fixed:       true,
	})
	if extractedPres.Direction != "" {
		pres.Direction = extractedPres.Direction
	}
	if extractedPres.Lang != "" {
		pres.Lang = extractedPres.Lang
	}
	page.Blocks = blocks
	_, page.WritingMode, page.PageDirection = s.presented(blocks, pres, bookDir)
	return nil
}

func (s *Session) findFixedBackground(chapter string, doc *html.Node, sheet cssSheet) *NativeBlock {
	var found *NativeBlock
	var walk func(n *html.Node, ancestors []*html.Node, parent cssStyle)
	walk = func(n *html.Node, ancestors []*html.Node, parent cssStyle) {
		if found != nil {
			return
		}
		if n.Type == html.ElementNode {
			st := sheet.compute(n, ancestors, parent)
			if !st.hidden && st.backgroundImage != "" {
				if img, hasAlpha, svg, ok := s.loadNativeImage(chapter, st.backgroundImage); ok {
					found = &NativeBlock{
						Kind: "image", Image: img, HasAlpha: hasAlpha,
						IsSVG: len(svg) > 0, SVG: svg, Align: "center",
					}
					return
				}
			}
			next := append(ancestors, n)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, next, st)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, ancestors, parent)
		}
	}
	walk(doc, nil, cssStyle{})
	return found
}

// fixedContext carries the positioning box of the nearest absolute/fixed
// ancestor while walking a fixed-layout document.
type fixedContext struct {
	base  FixedBox
	z     int
	nextY float32
	count int
}

func newFixedContext(box FixedBox) *fixedContext {
	return &fixedContext{base: box, z: box.ZIndex, nextY: box.Y}
}

func isFixedPositioned(st cssStyle) bool {
	return st.position == "absolute" || st.position == "fixed"
}

func fixedBlockZ(b NativeBlock) int {
	if b.Fixed != nil {
		return b.Fixed.ZIndex
	}
	return 0
}

func fixedFontPxFor(st cssStyle, kind string, level int) float32 {
	if st.hasFontPx && st.fontPx > 0 {
		return st.fontPx
	}
	switch kind {
	case "heading":
		factor := float32(1.22)
		switch level {
		case 1:
			factor = 1.62
		case 2:
			factor = 1.38
		case 3:
			factor = 1.18
		case 4:
			factor = 1.10
		}
		return 16 * factor
	case "caption":
		return 16 * 0.84
	case "code":
		return 16 * 0.82
	}
	return 16
}

func resolveFixedLength(l cssLength, ref float32) float32 {
	switch l.unit {
	case "px":
		return l.val
	case "%":
		return l.val * ref / 100
	case "em":
		return l.val * 16
	}
	return 0
}

// resolveFixedBox maps CSS position/left/top/right/bottom/width/height onto
// viewport coordinates. Percentages resolve against the viewport (width for
// horizontal values, height for vertical values). Over-constrained boxes
// follow CSS: left+width wins over right, top+height wins over bottom.
func resolveFixedBox(st cssStyle, vw, vh float32) *FixedBox {
	if !isFixedPositioned(st) {
		return nil
	}
	box := &FixedBox{ZIndex: st.zIndex}
	var w, h float32
	hasW, hasH := false, false
	if st.width.defined() {
		w, hasW = resolveFixedLength(st.width, vw), true
	}
	if st.height.defined() {
		h, hasH = resolveFixedLength(st.height, vh), true
	}
	left, hasL := st.left.resolve(vw, vw, vh)
	right, hasR := st.right.resolve(vw, vw, vh)
	top, hasT := st.top.resolve(vh, vw, vh)
	bottom, hasB := st.bottom.resolve(vh, vw, vh)

	switch {
	case hasL:
		box.X, box.HasX = left, true
		if !hasW && hasR {
			w = vw - left - right
			if w < 0 {
				w = 0
			}
			hasW = true
		}
	case hasR:
		if hasW {
			box.X, box.HasX = vw-right-w, true
		} else {
			box.X, box.HasX = 0, true
			w = vw - right
			if w < 0 {
				w = 0
			}
			hasW = true
		}
	default:
		box.X, box.HasX = 0, true
	}
	if hasW {
		box.W, box.HasW = w, true
	}

	switch {
	case hasT:
		box.Y, box.HasY = top, true
		if !hasH && hasB {
			h = vh - top - bottom
			if h < 0 {
				h = 0
			}
			hasH = true
		}
	case hasB:
		if hasH {
			box.Y, box.HasY = vh-bottom-h, true
		} else {
			box.Y, box.HasY = 0, true
			h = vh - bottom
			if h < 0 {
				h = 0
			}
			hasH = true
		}
	default:
		box.Y, box.HasY = 0, true
	}
	if hasH {
		box.H, box.HasH = h, true
	}
	return box
}

func applyFixedPlacement(b *NativeBlock, ctx *fixedContext, opts extractOptions) {
	if b == nil || ctx == nil || opts.fixedWidth <= 0 {
		return
	}
	box := ctx.base
	if ctx.count > 0 {
		box.Y = ctx.nextY
		box.HasY = true
		if box.HasH {
			box.H, box.HasH = 0, false
		}
	}
	if b.Kind == "image" {
		var natW, natH float32
		haveNat := false
		if b.Image != nil {
			bounds := b.Image.Bounds()
			natW, natH, haveNat = float32(bounds.Dx()), float32(bounds.Dy()), true
		} else if len(b.SVG) > 0 {
			if sw, sh, ok := parseSVGDocumentSize(b.SVG); ok {
				natW, natH, haveNat = sw, sh, true
			}
		}
		if haveNat && natW > 0 && natH > 0 {
			switch {
			case !box.HasW && !box.HasH:
				box.W, box.H = natW, natH
				box.HasW, box.HasH = true, true
			case box.HasW && !box.HasH:
				box.H, box.HasH = box.W*natH/natW, true
			case !box.HasW && box.HasH:
				box.W, box.HasW = box.H*natW/natH, true
			}
		}
	}
	b.Fixed = &box
	step := float32(24)
	if b.FixedFontPx > 0 {
		step = b.FixedFontPx * 1.45
	}
	if ctx.count == 0 && box.HasH && box.H > 0 {
		ctx.nextY = box.Y + box.H
	} else {
		ctx.nextY = box.Y + step
	}
	ctx.count++
}
