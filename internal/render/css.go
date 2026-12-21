package render

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// cssLength holds a CSS or HTML dimension value with unit ("px", "em", or "%").
type cssLength struct {
	val  float32
	unit string
}

func (l cssLength) set() bool { return l.unit != "" && l.val > 0 }

// cssStyle holds the subset of CSS typography properties translated to native
// reader blocks and spans.
type cssStyle struct {
	align        string // "", "left", "center", "right", "justify"
	indent       float32
	hasIndent    bool
	bold         bool
	hasBold      bool
	italic       bool
	hasItalic    bool
	fontScale    float32
	hasFontScale bool
	marginTop    float32
	hasMarginTop bool
	marginBottom float32
	hasMarginBot bool
	width        cssLength
	maxWidth     cssLength
	height       cssLength
	maxHeight    cssLength
	boxWidth     cssLength
	boxMaxWidth  cssLength
	hidden       bool
}

type cssPart struct {
	tag   string
	id    string
	class string
}

type cssSelector struct {
	parts       []cssPart // at most 2 parts (optional ancestor + target)
	specificity int
}

type cssRule struct {
	selector cssSelector
	order    int
	style    cssStyle
}

type cssSheet struct {
	rules []cssRule
}

func (s *cssSheet) merge(other cssSheet) {
	base := len(s.rules)
	for _, r := range other.rules {
		r.order += base
		s.rules = append(s.rules, r)
	}
}

func stripCSSComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); {
		if i+1 < len(src) && src[i] == '/' && src[i+1] == '*' {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				break
			}
			i += 2 + end + 2
			continue
		}
		b.WriteByte(src[i])
		i++
	}
	return b.String()
}

func parseCSS(src string) cssSheet {
	src = stripCSSComments(src)
	var sheet cssSheet
	order := 0
	for i := 0; i < len(src); {
		// Skip whitespace.
		for i < len(src) && isCSSSpace(src[i]) {
			i++
		}
		if i >= len(src) {
			break
		}
		// Skip at-rules (@font-face, @page, @media, @import, @charset, etc.).
		if src[i] == '@' {
			semi := strings.IndexByte(src[i:], ';')
			brace := strings.IndexByte(src[i:], '{')
			if brace >= 0 && (semi < 0 || brace < semi) {
				i = skipCSSBlock(src, i+brace)
			} else if semi >= 0 {
				i += semi + 1
			} else {
				break
			}
			continue
		}
		brace := strings.IndexByte(src[i:], '{')
		if brace < 0 {
			break
		}
		selText := strings.TrimSpace(src[i : i+brace])
		blockStart := i + brace + 1
		blockEnd := findMatchingBrace(src, i+brace)
		if blockEnd < 0 {
			break
		}
		decls := parseCSSDecls(src[blockStart:blockEnd])
		i = blockEnd + 1
		if selText == "" || decls.empty() {
			continue
		}
		for _, rawSel := range strings.Split(selText, ",") {
			if sel, ok := parseSelector(rawSel); ok {
				sheet.rules = append(sheet.rules, cssRule{
					selector: sel,
					order:    order,
					style:    decls,
				})
				order++
			}
		}
	}
	return sheet
}

func isCSSSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\f'
}

func findMatchingBrace(src string, open int) int {
	depth := 0
	for i := open; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func skipCSSBlock(src string, open int) int {
	end := findMatchingBrace(src, open)
	if end < 0 {
		return len(src)
	}
	return end + 1
}

func parseSelector(raw string) (cssSelector, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, ":[]+*~") {
		return cssSelector{}, false
	}
	// Normalize child combinator ">" to whitespace for 1-level ancestor matching.
	raw = strings.ReplaceAll(raw, ">", " ")
	tokens := strings.Fields(raw)
	if len(tokens) == 0 || len(tokens) > 4 {
		return cssSelector{}, false
	}
	// Keep at most the last 2 simple parts (optional parent/ancestor + target).
	if len(tokens) > 2 {
		tokens = tokens[len(tokens)-2:]
	}
	var sel cssSelector
	for _, tok := range tokens {
		part, spec, ok := parseSelectorPart(tok)
		if !ok {
			return cssSelector{}, false
		}
		sel.parts = append(sel.parts, part)
		sel.specificity += spec
	}
	return sel, true
}

func parseSelectorPart(tok string) (cssPart, int, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return cssPart{}, 0, false
	}
	var p cssPart
	spec := 0
	if idx := strings.IndexByte(tok, '#'); idx >= 0 {
		before := tok[:idx]
		after := tok[idx+1:]
		if dot := strings.IndexByte(after, '.'); dot >= 0 {
			p.id = after[:dot]
			p.class = after[dot+1:]
			spec += 110
		} else {
			p.id = after
			spec += 100
		}
		tok = before
	}
	if idx := strings.IndexByte(tok, '.'); idx >= 0 {
		p.tag = strings.ToLower(tok[:idx])
		cls := tok[idx+1:]
		// Keep first class name if compound like .a.b.
		if dot := strings.IndexByte(cls, '.'); dot >= 0 {
			cls = cls[:dot]
		}
		p.class = cls
		spec += 10
	} else if tok != "" {
		p.tag = strings.ToLower(tok)
	}
	if p.tag != "" {
		spec++
	}
	if p.tag == "" && p.id == "" && p.class == "" {
		return cssPart{}, 0, false
	}
	return p, spec, true
}

func (s cssStyle) empty() bool {
	return s.align == "" && !s.hasIndent && !s.hasBold && !s.hasItalic &&
		!s.hasFontScale && !s.hasMarginTop && !s.hasMarginBot &&
		!s.width.set() && !s.maxWidth.set() && !s.height.set() && !s.maxHeight.set() &&
		!s.hidden
}

func (s *cssStyle) apply(src cssStyle) {
	if src.align != "" {
		s.align = src.align
	}
	if src.hasIndent {
		s.indent, s.hasIndent = src.indent, true
	}
	if src.hasBold {
		s.bold, s.hasBold = src.bold, true
	}
	if src.hasItalic {
		s.italic, s.hasItalic = src.italic, true
	}
	if src.hasFontScale {
		s.fontScale, s.hasFontScale = src.fontScale, true
	}
	if src.hasMarginTop {
		s.marginTop, s.hasMarginTop = src.marginTop, true
	}
	if src.hasMarginBot {
		s.marginBottom, s.hasMarginBot = src.marginBottom, true
	}
	if src.width.set() {
		s.width = src.width
	}
	if src.maxWidth.set() {
		s.maxWidth = src.maxWidth
	}
	if src.height.set() {
		s.height = src.height
	}
	if src.maxHeight.set() {
		s.maxHeight = src.maxHeight
	}
	if src.hidden {
		s.hidden = true
	}
}

func parseCSSDecls(raw string) cssStyle {
	var st cssStyle
	for _, decl := range strings.Split(raw, ";") {
		colon := strings.IndexByte(decl, ':')
		if colon < 0 {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(decl[:colon]))
		val := strings.ToLower(strings.TrimSpace(decl[colon+1:]))
		val = strings.TrimSpace(strings.TrimSuffix(val, "!important"))
		if val == "" {
			continue
		}
		switch prop {
		case "text-align":
			switch val {
			case "left", "start":
				st.align = "left"
			case "center", "middle":
				st.align = "center"
			case "right", "end":
				st.align = "right"
			case "justify":
				st.align = "justify"
			}
		case "text-indent":
			if em, ok := parseCSSEm(val); ok {
				st.indent = clampF32(em, 0, 4)
				st.hasIndent = true
			}
		case "font-weight":
			switch val {
			case "bold", "bolder", "600", "700", "800", "900":
				st.bold, st.hasBold = true, true
			case "normal", "lighter", "100", "200", "300", "400", "500":
				st.bold, st.hasBold = false, true
			}
		case "font-style":
			switch val {
			case "italic", "oblique":
				st.italic, st.hasItalic = true, true
			case "normal":
				st.italic, st.hasItalic = false, true
			}
		case "font-size":
			if scale, ok := parseCSSFontScale(val); ok {
				st.fontScale = clampF32(scale, 0.72, 2.2)
				st.hasFontScale = true
			}
		case "margin-top":
			if px, ok := parseCSSPx(val); ok {
				st.marginTop = clampF32(px, 0, 48)
				st.hasMarginTop = true
			}
		case "margin-bottom":
			if px, ok := parseCSSPx(val); ok {
				st.marginBottom = clampF32(px, 0, 48)
				st.hasMarginBot = true
			}
		case "margin":
			parts := strings.Fields(val)
			switch len(parts) {
			case 1:
				if px, ok := parseCSSPx(parts[0]); ok {
					v := clampF32(px, 0, 48)
					st.marginTop, st.hasMarginTop = v, true
					st.marginBottom, st.hasMarginBot = v, true
				}
			case 2, 3, 4:
				if px, ok := parseCSSPx(parts[0]); ok {
					st.marginTop, st.hasMarginTop = clampF32(px, 0, 48), true
				}
				botIdx := 0
				if len(parts) >= 3 {
					botIdx = 2
				}
				if px, ok := parseCSSPx(parts[botIdx]); ok {
					st.marginBottom, st.hasMarginBot = clampF32(px, 0, 48), true
				}
			}
		case "width":
			if l, ok := parseCSSLength(val); ok {
				st.width = l
			}
		case "max-width":
			if l, ok := parseCSSLength(val); ok {
				st.maxWidth = l
			}
		case "height":
			if l, ok := parseCSSLength(val); ok {
				st.height = l
			}
		case "max-height":
			if l, ok := parseCSSLength(val); ok {
				st.maxHeight = l
			}
		case "display":
			if val == "none" {
				st.hidden = true
			}
		case "visibility":
			if val == "hidden" {
				st.hidden = true
			}
		}
	}
	return st
}

func parseCSSEm(val string) (float32, bool) {
	if val == "0" {
		return 0, true
	}
	if s, ok := strings.CutSuffix(val, "rem"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f), err == nil
	}
	if s, ok := strings.CutSuffix(val, "em"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f), err == nil
	}
	if s, ok := strings.CutSuffix(val, "px"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f / 16), err == nil
	}
	if s, ok := strings.CutSuffix(val, "pt"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f / 12), err == nil
	}
	return 0, false
}

func parseCSSLength(val string) (cssLength, bool) {
	val = strings.ToLower(strings.TrimSpace(val))
	switch val {
	case "", "0", "auto", "none", "initial", "inherit", "unset", "fit-content", "max-content", "min-content":
		return cssLength{}, false
	}
	if s, ok := strings.CutSuffix(val, "%"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if err != nil || f <= 0 {
			return cssLength{}, false
		}
		return cssLength{val: clampF32(float32(f), 1, 100), unit: "%"}, true
	}
	if s, ok := strings.CutSuffix(val, "vw"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if err != nil || f <= 0 {
			return cssLength{}, false
		}
		return cssLength{val: clampF32(float32(f), 1, 100), unit: "%"}, true
	}
	if s, ok := strings.CutSuffix(val, "vh"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if err != nil || f <= 0 {
			return cssLength{}, false
		}
		return cssLength{val: clampF32(float32(f), 1, 100), unit: "%"}, true
	}
	if s, ok := strings.CutSuffix(val, "px"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if err != nil || f <= 0 {
			return cssLength{}, false
		}
		return cssLength{val: float32(f), unit: "px"}, true
	}
	if s, ok := strings.CutSuffix(val, "pt"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if err != nil || f <= 0 {
			return cssLength{}, false
		}
		return cssLength{val: float32(f * 1.333), unit: "px"}, true
	}
	if s, ok := strings.CutSuffix(val, "rem"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if err != nil || f <= 0 {
			return cssLength{}, false
		}
		return cssLength{val: float32(f), unit: "em"}, true
	}
	if s, ok := strings.CutSuffix(val, "em"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if err != nil || f <= 0 {
			return cssLength{}, false
		}
		return cssLength{val: float32(f), unit: "em"}, true
	}
	return cssLength{}, false
}

func parseHTMLDimension(val string) (cssLength, bool) {
	val = strings.ToLower(strings.TrimSpace(val))
	if val == "" || val == "0" || val == "auto" {
		return cssLength{}, false
	}
	if l, ok := parseCSSLength(val); ok {
		return l, true
	}
	f, err := strconv.ParseFloat(val, 32)
	if err != nil || f <= 0 {
		return cssLength{}, false
	}
	return cssLength{val: float32(f), unit: "px"}, true
}

func combineContainerWidth(outer, inner cssLength) cssLength {
	if !inner.set() {
		return outer
	}
	if !outer.set() {
		return inner
	}
	if outer.unit == "%" && inner.unit == "%" {
		return cssLength{val: clampF32(outer.val*inner.val/100, 1, 100), unit: "%"}
	}
	if inner.unit == "%" {
		if inner.val >= 99 {
			return outer
		}
		return cssLength{val: outer.val * inner.val / 100, unit: outer.unit}
	}
	if outer.unit == "%" {
		return inner
	}
	if outer.unit == inner.unit {
		if inner.val < outer.val {
			return inner
		}
		return outer
	}
	return inner
}

func parseCSSPx(val string) (float32, bool) {
	if val == "0" {
		return 0, true
	}
	if val == "auto" {
		return 0, false
	}
	if s, ok := strings.CutSuffix(val, "px"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f), err == nil
	}
	if s, ok := strings.CutSuffix(val, "rem"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f * 16), err == nil
	}
	if s, ok := strings.CutSuffix(val, "em"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f * 16), err == nil
	}
	if s, ok := strings.CutSuffix(val, "pt"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f * 1.333), err == nil
	}
	return 0, false
}

func parseCSSFontScale(val string) (float32, bool) {
	switch val {
	case "xx-small":
		return 0.72, true
	case "x-small":
		return 0.78, true
	case "small", "smaller":
		return 0.88, true
	case "medium":
		return 1.0, true
	case "large", "larger":
		return 1.18, true
	case "x-large":
		return 1.42, true
	case "xx-large":
		return 1.72, true
	}
	if s, ok := strings.CutSuffix(val, "%"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f / 100), err == nil && f > 0
	}
	if s, ok := strings.CutSuffix(val, "rem"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f), err == nil && f > 0
	}
	if s, ok := strings.CutSuffix(val, "em"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f), err == nil && f > 0
	}
	if s, ok := strings.CutSuffix(val, "px"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f / 16), err == nil && f > 0
	}
	if s, ok := strings.CutSuffix(val, "pt"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f / 12), err == nil && f > 0
	}
	return 0, false
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func nodeAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	if class == "" {
		return true
	}
	for _, c := range strings.Fields(nodeAttr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

func matchPart(n *html.Node, p cssPart) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	if p.tag != "" && n.Data != p.tag {
		return false
	}
	if p.id != "" && nodeAttr(n, "id") != p.id {
		return false
	}
	if p.class != "" && !hasClass(n, p.class) {
		return false
	}
	return true
}

func matchSelector(sel cssSelector, n *html.Node, ancestors []*html.Node) bool {
	if len(sel.parts) == 0 {
		return false
	}
	if !matchPart(n, sel.parts[len(sel.parts)-1]) {
		return false
	}
	if len(sel.parts) == 1 {
		return true
	}
	wantAnc := sel.parts[0]
	for i := len(ancestors) - 1; i >= 0; i-- {
		if matchPart(ancestors[i], wantAnc) {
			return true
		}
	}
	return false
}

func (s *cssSheet) compute(n *html.Node, ancestors []*html.Node, parent cssStyle) cssStyle {
	// Inherit inheritable properties only, plus container width constraints for images.
	st := cssStyle{
		align:        parent.align,
		indent:       parent.indent,
		hasIndent:    parent.hasIndent,
		bold:         parent.bold,
		hasBold:      parent.hasBold,
		italic:       parent.italic,
		hasItalic:    parent.hasItalic,
		fontScale:    parent.fontScale,
		hasFontScale: parent.hasFontScale,
		boxWidth:     combineContainerWidth(parent.boxWidth, parent.width),
		boxMaxWidth:  combineContainerWidth(parent.boxMaxWidth, parent.maxWidth),
		hidden:       parent.hidden,
	}
	// Reset first-line indent on headings, quotes, figures, captions, code, and tables.
	if n.Type == html.ElementNode {
		switch n.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "figure", "figcaption", "pre", "table", "li":
			st.indent, st.hasIndent = 0, false
		}
	}

	// Collect and sort matching rules by (specificity, order).
	type match struct {
		spec, order int
		style       cssStyle
	}
	var matches []match
	for _, r := range s.rules {
		if matchSelector(r.selector, n, ancestors) {
			matches = append(matches, match{spec: r.selector.specificity, order: r.order, style: r.style})
		}
	}
	// Small insertion sort (typically < 10 matching rules per element).
	for i := 1; i < len(matches); i++ {
		cur := matches[i]
		j := i - 1
		for j >= 0 && (matches[j].spec > cur.spec || (matches[j].spec == cur.spec && matches[j].order > cur.order)) {
			matches[j+1] = matches[j]
			j--
		}
		matches[j+1] = cur
	}
	// Legacy HTML align / image dimension attributes sit below CSS rules and inline style.
	if n.Type == html.ElementNode && (n.Data == "img" || n.Data == "svg") {
		if w, ok := parseHTMLDimension(nodeAttr(n, "width")); ok {
			st.width = w
		}
		if h, ok := parseHTMLDimension(nodeAttr(n, "height")); ok {
			st.height = h
		}
	}
	for _, m := range matches {
		st.apply(m.style)
	}

	// Legacy HTML align attribute.
	if align := strings.ToLower(strings.TrimSpace(nodeAttr(n, "align"))); align != "" {
		switch align {
		case "left", "center", "right", "justify":
			st.align = align
		}
	}

	// Inline style attribute has highest specificity.
	if inline := nodeAttr(n, "style"); inline != "" {
		st.apply(parseCSSDecls(inline))
	}
	return st
}
