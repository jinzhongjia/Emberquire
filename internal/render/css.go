package render

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// cssLength holds a CSS or HTML dimension value with canonical unit ("px",
// "em", or "%").
type cssLength struct {
	val  float32
	unit string
}

func (l cssLength) set() bool { return l.unit != "" && l.val > 0 }

func (l cssLength) defined() bool { return l.unit != "" }

// cssOffset is a signed CSS length used by the offset properties (left, top,
// right, bottom). Units are normalized to px, %, vw, or vh so fixed-layout
// pages can resolve them against the viewport.
type cssOffset struct {
	val  float32
	unit string
	set  bool
}

func (o cssOffset) resolve(ref, viewportW, viewportH float32) (float32, bool) {
	if !o.set {
		return 0, false
	}
	switch o.unit {
	case "px":
		return o.val, true
	case "%":
		return o.val * ref / 100, true
	case "vw":
		return o.val * viewportW / 100, true
	case "vh":
		return o.val * viewportH / 100, true
	}
	return 0, false
}

// cssStyle holds the resolved computed style of an element for the CSS
// properties understood by the native reader. Inherited properties are
// copied from the parent in compute before matching declarations are applied.
type cssStyle struct {
	// Inherited typography.
	align              string // "", "left", "center", "right", "justify"
	indent             float32
	hasIndent          bool
	bold               bool
	hasBold            bool
	italic             bool
	hasItalic          bool
	fontScale          float32
	hasFontScale       bool
	fontFamily         string
	resolvedFontFamily string
	lineHeight         float32
	hasLineHeight      bool
	letterSpacing      float32 // em
	hasLetterSpacing   bool
	wordSpacing        float32 // em
	hasWordSpacing     bool
	textTransform      string
	underline          bool
	overline           bool
	strikeThrough      bool
	smallCaps          bool
	whiteSpace         string
	textAlignLast      string
	direction          string
	writingMode        string
	textCombine        string
	lang               string
	hyphens            string
	textColor          cssColor
	hasColor           bool
	listStyleType      string
	listStylePos       string

	// Non-inherited box and decorations.
	marginTop    float32
	hasMarginTop bool
	marginBottom float32
	hasMarginBot bool
	marginLeft   float32
	marginRight  float32

	paddingTop    float32
	paddingRight  float32
	paddingBottom float32
	paddingLeft   float32

	borderTopWidth     float32
	borderRightWidth   float32
	borderBottomWidth  float32
	borderLeftWidth    float32
	borderTopStyle     string
	borderRightStyle   string
	borderBottomStyle  string
	borderLeftStyle    string
	borderTopColor     cssColor
	borderRightColor   cssColor
	borderBottomColor  cssColor
	borderLeftColor    cssColor
	hasBorderTopColor  bool
	hasBorderRightCol  bool
	hasBorderBottomCol bool
	hasBorderLeftCol   bool

	background    cssColor
	hasBackground bool
	visibleHidden bool
	display       string
	displayNone   bool
	hidden        bool // display:none or visibility:hidden
	float         string
	verticalAlign string

	width       cssLength
	maxWidth    cssLength
	minWidth    cssLength
	height      cssLength
	maxHeight   cssLength
	minHeight   cssLength
	boxWidth    cssLength
	boxMaxWidth cssLength

	// Fixed-layout positioning (EPUB pre-paginated pages).
	position        string
	left            cssOffset
	top             cssOffset
	right           cssOffset
	bottom          cssOffset
	zIndex          int
	hasZIndex       bool
	backgroundImage string
	fontPx          float32
	hasFontPx       bool

	pageBreakBefore string
	pageBreakAfter  string
	pageBreakInside string
	breakBefore     string
	breakAfter      string
	breakInside     string
}

// cssDecl is one parsed declaration. Values stay as normalized source text
// and are interpreted by applyCSSDeclaration when the cascade reaches them.
type cssDecl struct {
	prop      string
	value     string
	important bool
}

// parseCSSBlock parses the declarations between { } or in a style attribute.
func parseCSSBlock(raw string) []cssDecl {
	var decls []cssDecl
	for _, part := range splitTopLevel(raw, ';') {
		colon := topLevelIndex(part, ':')
		if colon < 0 {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(part[:colon]))
		if !isKnownCSSProperty(prop) {
			continue
		}
		val := strings.TrimSpace(part[colon+1:])
		if val == "" {
			continue
		}
		important := false
		if bang := strings.LastIndexByte(val, '!'); bang >= 0 {
			rest := strings.TrimSpace(val[bang+1:])
			if strings.EqualFold(rest, "important") {
				important = true
				val = strings.TrimSpace(val[:bang])
			}
		}
		if val == "" {
			continue
		}
		decls = append(decls, cssDecl{prop: prop, value: val, important: important})
	}
	return decls
}

// splitTopLevel splits s at sep outside strings and (), [] nesting.
func splitTopLevel(s string, sep byte) []string {
	var out []string
	start := 0
	depth := 0
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

// topLevelIndex finds the first sep outside strings and (), [] nesting.
func topLevelIndex(s string, sep byte) int {
	depth := 0
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				return i
			}
		}
	}
	return -1
}

// splitTopLevelFields splits on whitespace outside quotes and parens.
func splitTopLevelFields(s string) []string {
	var out []string
	var b strings.Builder
	depth := 0
	var quote byte
	escaped := false
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			b.WriteByte(c)
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			b.WriteByte(c)
		case '(', '[':
			depth++
			b.WriteByte(c)
		case ')', ']':
			if depth > 0 {
				depth--
			}
			b.WriteByte(c)
		default:
			if depth == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f') {
				flush()
			} else {
				b.WriteByte(c)
			}
		}
	}
	flush()
	return out
}

func isKnownCSSProperty(prop string) bool {
	switch prop {
	case "color", "background-color", "background",
		"font-family", "font-size", "font-weight", "font-style", "font",
		"font-variant", "font-variant-caps",
		"line-height", "letter-spacing", "word-spacing",
		"text-align", "text-align-last", "text-indent", "text-transform",
		"text-decoration", "text-decoration-line", "text-decoration-color",
		"white-space", "vertical-align", "hyphens", "direction",
		"writing-mode", "-epub-writing-mode", "-webkit-writing-mode", "-ms-writing-mode",
		"text-combine-upright",
		"list-style-type", "list-style-position", "list-style",
		"page-break-before", "page-break-after", "page-break-inside",
		"break-before", "break-after", "break-inside",
		"margin", "margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding", "padding-top", "padding-right", "padding-bottom", "padding-left",
		"border", "border-top", "border-right", "border-bottom", "border-left",
		"border-width", "border-style", "border-color",
		"border-top-width", "border-right-width", "border-bottom-width", "border-left-width",
		"border-top-style", "border-right-style", "border-bottom-style", "border-left-style",
		"border-top-color", "border-right-color", "border-bottom-color", "border-left-color",
		"width", "max-width", "min-width", "height", "max-height", "min-height",
		"display", "visibility", "float",
		"position", "left", "top", "right", "bottom", "z-index", "background-image":
		return true
	}
	return false
}

func isInheritedCSSProperty(prop string) bool {
	switch prop {
	case "color", "font-family", "font-size", "font-weight", "font-style", "font",
		"font-variant", "font-variant-caps", "line-height", "letter-spacing",
		"word-spacing", "text-align", "text-align-last", "text-indent",
		"text-transform", "text-decoration", "text-decoration-line",
		"white-space", "hyphens", "direction",
		"writing-mode", "-epub-writing-mode", "-webkit-writing-mode", "-ms-writing-mode",
		"text-combine-upright", "list-style-type", "list-style-position", "list-style",
		"visibility":
		return true
	}
	return false
}

// parseCSSDecls parses a declaration block into a resolved style. It is kept
// for compatibility and used for inline style attributes by tests.
func parseCSSDecls(raw string) cssStyle {
	decls := parseCSSBlock(raw)
	var st cssStyle
	var parent cssStyle
	for _, d := range decls {
		if !d.important {
			applyCSSDeclaration(&st, &parent, d)
		}
	}
	for _, d := range decls {
		if d.important {
			applyCSSDeclaration(&st, &parent, d)
		}
	}
	st.hidden = st.displayNone || st.visibleHidden
	resolveLogicalStyle(&st)
	return st
}

func parseCSSWritingMode(lower string) (string, bool) {
	switch strings.TrimSpace(lower) {
	case "horizontal-tb", "lr", "lr-tb", "rl", "rl-tb":
		return "horizontal-tb", true
	case "vertical-rl", "tb", "tb-rl":
		return "vertical-rl", true
	case "vertical-lr", "tb-lr":
		return "vertical-lr", true
	}
	return "", false
}

func parseCSSTextCombine(lower string) (string, bool) {
	fields := strings.Fields(lower)
	if len(fields) == 0 {
		return "", false
	}
	switch fields[0] {
	case "none":
		return "", true
	case "all":
		return "all", true
	case "digits":
		if len(fields) == 1 {
			return "digits", true
		}
		if len(fields) == 2 {
			if n, err := strconv.Atoi(fields[1]); err == nil && n >= 1 && n <= 4 {
				return "digits " + strconv.Itoa(n), true
			}
		}
	}
	return "", false
}

// resolveLogicalStyle resolves logical text-align values once the final
// direction and writing mode of the element are known.
func resolveLogicalStyle(st *cssStyle) {
	switch st.align {
	case "start":
		if st.direction == "rtl" {
			st.align = "right"
		} else {
			st.align = "left"
		}
	case "end":
		if st.direction == "rtl" {
			st.align = "left"
		} else {
			st.align = "right"
		}
	}
}

func cssKeyword(val string) string {
	return strings.ToLower(strings.TrimSpace(val))
}

// applyCSSDeclaration applies one declaration to st. parent is used for the
// explicit inherit keyword and currentColor resolution.
func applyCSSDeclaration(st *cssStyle, parent *cssStyle, d cssDecl) bool {
	if parent == nil {
		parent = &cssStyle{}
	}
	prop := d.prop
	kw := cssKeyword(d.value)
	switch kw {
	case "inherit":
		inheritCSSProperty(st, parent, prop)
		st.hidden = st.displayNone || st.visibleHidden
		return true
	case "initial":
		initialCSSProperty(st, prop)
		st.hidden = st.displayNone || st.visibleHidden
		return true
	case "unset", "revert":
		if isInheritedCSSProperty(prop) {
			inheritCSSProperty(st, parent, prop)
		} else {
			initialCSSProperty(st, prop)
		}
		st.hidden = st.displayNone || st.visibleHidden
		return true
	}

	ok := false
	val := strings.TrimSpace(d.value)
	lower := strings.ToLower(val)
	switch prop {
	case "color":
		if lower == "currentcolor" {
			if parent.hasColor && !parent.textColor.current {
				st.textColor, st.hasColor = parent.textColor, true
			} else if st.hasColor && !st.textColor.current {
				// keep inherited color
			} else {
				st.textColor, st.hasColor = cssColor{}, false
			}
			ok = true
		} else if c, valid := parseCSSColor(val); valid {
			if c.current {
				if parent.hasColor && !parent.textColor.current {
					c = parent.textColor
				} else if st.hasColor && !st.textColor.current {
					c = st.textColor
				} else {
					c = cssColor{0, 0, 0, 255, false}
				}
			}
			st.textColor, st.hasColor = c, true
			ok = true
		}
	case "background-color":
		if c, valid := resolveCSSColorValue(val, st, parent); valid {
			st.background, st.hasBackground = c, true
			ok = true
		}
	case "background":
		// Accept a color and/or url() image in the background shorthand;
		// gradients are ignored by the native renderer.
		found := false
		if urls := extractCSSURLs(val); len(urls) > 0 {
			st.backgroundImage = urls[0]
			found = true
		}
		for _, tok := range splitTopLevelFields(val) {
			l := strings.ToLower(tok)
			if l == "none" && len(splitTopLevelFields(val)) == 1 {
				st.background, st.hasBackground = cssColor{0, 0, 0, 0, false}, true
				st.backgroundImage = ""
				found = true
				break
			}
			if strings.HasPrefix(l, "url(") || strings.HasPrefix(l, "linear-gradient(") || strings.HasPrefix(l, "radial-gradient(") {
				continue
			}
			if c, valid := resolveCSSColorValue(tok, st, parent); valid {
				st.background, st.hasBackground = c, true
				found = true
				break
			}
		}
		ok = found
	case "background-image":
		if lower == "none" {
			st.backgroundImage = ""
			ok = true
		} else if urls := extractCSSURLs(val); len(urls) > 0 {
			st.backgroundImage = urls[0]
			ok = true
		}
	case "position":
		switch lower {
		case "static", "relative", "absolute", "fixed", "sticky":
			st.position = lower
			ok = true
		}
	case "left":
		if lower == "auto" {
			st.left = cssOffset{}
			ok = true
		} else if off, valid := parseCSSOffset(lower); valid {
			st.left = off
			ok = true
		}
	case "right":
		if lower == "auto" {
			st.right = cssOffset{}
			ok = true
		} else if off, valid := parseCSSOffset(lower); valid {
			st.right = off
			ok = true
		}
	case "top":
		if lower == "auto" {
			st.top = cssOffset{}
			ok = true
		} else if off, valid := parseCSSOffset(lower); valid {
			st.top = off
			ok = true
		}
	case "bottom":
		if lower == "auto" {
			st.bottom = cssOffset{}
			ok = true
		} else if off, valid := parseCSSOffset(lower); valid {
			st.bottom = off
			ok = true
		}
	case "z-index":
		if lower == "auto" {
			st.zIndex, st.hasZIndex = 0, false
			ok = true
		} else if n, err := strconv.Atoi(lower); err == nil {
			st.zIndex = int(clampF32(float32(n), -32768, 32767))
			st.hasZIndex = true
			ok = true
		}
	case "font-family":
		if val != "" {
			st.fontFamily = val
			ok = true
		}
	case "font-size":
		if scale, valid := parseCSSFontScale(lower); valid {
			st.fontScale = clampF32(scale, 0.72, 2.2)
			st.hasFontScale = true
			ok = true
		}
		if px, valid := parseCSSFontPx(lower); valid {
			st.fontPx = px
			st.hasFontPx = true
			ok = true
		}
	case "font-weight":
		switch lower {
		case "bold", "bolder", "600", "700", "800", "900":
			st.bold, st.hasBold = true, true
			ok = true
		case "normal", "lighter", "100", "200", "300", "400", "500":
			st.bold, st.hasBold = false, true
			ok = true
		}
	case "font-style":
		switch lower {
		case "italic", "oblique", "oblique 10deg":
			st.italic, st.hasItalic = true, true
			ok = true
		case "normal":
			st.italic, st.hasItalic = false, true
			ok = true
		}
	case "font-variant", "font-variant-caps":
		fields := splitTopLevelFields(lower)
		if len(fields) == 0 {
			break
		}
		if lower == "normal" || lower == "none" {
			st.smallCaps = false
			ok = true
			break
		}
		for _, f := range fields {
			if f == "small-caps" {
				st.smallCaps = true
				ok = true
			}
		}
	case "font":
		if applyFontShorthand(st, val) {
			ok = true
		}
	case "line-height":
		if lower == "normal" {
			st.lineHeight, st.hasLineHeight = 0, false
			ok = true
		} else if lh, valid := parseCSSLineHeight(lower); valid {
			st.lineHeight, st.hasLineHeight = lh, true
			ok = true
		}
	case "letter-spacing":
		if lower == "normal" {
			st.letterSpacing, st.hasLetterSpacing = 0, false
			ok = true
		} else if em, valid := parseCSSSpacingEm(lower); valid {
			st.letterSpacing, st.hasLetterSpacing = clampF32(em, -0.5, 1.0), true
			ok = true
		}
	case "word-spacing":
		if lower == "normal" {
			st.wordSpacing, st.hasWordSpacing = 0, false
			ok = true
		} else if em, valid := parseCSSSpacingEm(lower); valid {
			st.wordSpacing, st.hasWordSpacing = clampF32(em, -0.5, 2.0), true
			ok = true
		}
	case "text-align":
		switch lower {
		case "left", "center", "middle", "right", "justify":
			if lower == "middle" {
				lower = "center"
			}
			st.align = lower
			ok = true
		case "start", "end":
			st.align = lower
			ok = true
		}
	case "text-align-last":
		switch lower {
		case "auto", "start", "end", "left", "right", "center", "justify":
			st.textAlignLast = lower
			ok = true
		}
	case "text-indent":
		if em, valid := parseCSSEm(lower); valid {
			st.indent = clampF32(em, 0, 4)
			st.hasIndent = true
			ok = true
		}
	case "text-transform":
		switch lower {
		case "none", "uppercase", "lowercase", "capitalize", "full-width":
			st.textTransform = lower
			ok = true
		}
	case "text-decoration", "text-decoration-line":
		fields := splitTopLevelFields(lower)
		if len(fields) > 0 {
			recognized := false
			for _, f := range fields {
				switch f {
				case "none":
					st.underline, st.overline, st.strikeThrough = false, false, false
					recognized = true
				case "underline":
					st.underline = true
					recognized = true
				case "overline":
					st.overline = true
					recognized = true
				case "line-through":
					st.strikeThrough = true
					recognized = true
				case "solid", "double", "dotted", "dashed", "wavy":
					recognized = true
				default:
					if _, valid := parseCSSColor(f); valid {
						recognized = true
					}
				}
			}
			ok = recognized
		}
	case "text-decoration-color":
		if _, valid := parseCSSColor(val); valid {
			ok = true
		}
	case "white-space":
		switch lower {
		case "normal", "nowrap", "pre", "pre-wrap", "pre-line", "break-spaces":
			st.whiteSpace = lower
			ok = true
		}
	case "vertical-align":
		switch lower {
		case "baseline", "sub", "super", "top", "text-top", "middle", "bottom", "text-bottom":
			st.verticalAlign = lower
			ok = true
		default:
			if _, valid := parseCSSSpacingPx(lower); valid {
				st.verticalAlign = lower
				ok = true
			}
		}
	case "hyphens":
		switch lower {
		case "none", "manual", "auto":
			st.hyphens = lower
			ok = true
		}
	case "direction":
		switch lower {
		case "ltr", "rtl":
			st.direction = lower
			ok = true
		}
	case "writing-mode", "-epub-writing-mode", "-webkit-writing-mode", "-ms-writing-mode":
		if mode, valid := parseCSSWritingMode(lower); valid {
			st.writingMode = mode
			ok = true
		}
	case "text-combine-upright":
		if combine, valid := parseCSSTextCombine(lower); valid {
			st.textCombine = combine
			ok = true
		}
	case "list-style-type":
		if t, valid := parseListStyleType(val); valid {
			st.listStyleType = t
			ok = true
		}
	case "list-style-position":
		switch lower {
		case "inside", "outside":
			st.listStylePos = lower
			ok = true
		}
	case "list-style":
		fields := splitTopLevelFields(val)
		if len(fields) > 0 {
			changed := false
			for _, f := range fields {
				l := strings.ToLower(f)
				if l == "inside" || l == "outside" {
					st.listStylePos = l
					changed = true
					continue
				}
				if strings.HasPrefix(l, "url(") {
					continue
				}
				if t, valid := parseListStyleType(f); valid {
					st.listStyleType = t
					changed = true
				}
			}
			ok = changed
		}
	case "margin":
		if vals, valid := parseSpacingBox(val, false); valid {
			st.marginTop, st.marginRight, st.marginBottom, st.marginLeft = vals[0], vals[1], vals[2], vals[3]
			st.hasMarginTop, st.hasMarginBot = true, true
			ok = true
		}
	case "margin-top":
		if px, valid := parseCSSSpacingPx(val); valid {
			st.marginTop, st.hasMarginTop = clampF32(px, 0, 48), true
			ok = true
		}
	case "margin-right":
		if px, valid := parseCSSSpacingPx(val); valid {
			st.marginRight = clampF32(px, 0, 48)
			ok = true
		}
	case "margin-bottom":
		if px, valid := parseCSSSpacingPx(val); valid {
			st.marginBottom, st.hasMarginBot = clampF32(px, 0, 48), true
			ok = true
		}
	case "margin-left":
		if px, valid := parseCSSSpacingPx(val); valid {
			st.marginLeft = clampF32(px, 0, 48)
			ok = true
		}
	case "padding":
		if vals, valid := parseSpacingBox(val, true); valid {
			st.paddingTop, st.paddingRight, st.paddingBottom, st.paddingLeft = vals[0], vals[1], vals[2], vals[3]
			ok = true
		}
	case "padding-top":
		if px, valid := parseCSSSpacingPx(val); valid {
			st.paddingTop = clampF32(px, 0, 64)
			ok = true
		}
	case "padding-right":
		if px, valid := parseCSSSpacingPx(val); valid {
			st.paddingRight = clampF32(px, 0, 64)
			ok = true
		}
	case "padding-bottom":
		if px, valid := parseCSSSpacingPx(val); valid {
			st.paddingBottom = clampF32(px, 0, 64)
			ok = true
		}
	case "padding-left":
		if px, valid := parseCSSSpacingPx(val); valid {
			st.paddingLeft = clampF32(px, 0, 64)
			ok = true
		}
	case "border":
		if bw, bs, bc, hasColor, valid := parseBorderShorthand(val); valid {
			for side := 0; side < 4; side++ {
				setBorderSide(st, side, bw, bs, bc, hasColor, st, parent)
			}
			ok = true
		}
	case "border-top", "border-right", "border-bottom", "border-left":
		if bw, bs, bc, hasColor, valid := parseBorderShorthand(val); valid {
			side := map[string]int{"border-top": 0, "border-right": 1, "border-bottom": 2, "border-left": 3}[prop]
			setBorderSide(st, side, bw, bs, bc, hasColor, st, parent)
			ok = true
		}
	case "border-width", "border-style", "border-color":
		fields := splitTopLevelFields(val)
		if len(fields) >= 1 && len(fields) <= 4 {
			expanded := expandBox4(fields)
			all := true
			var colors [4]cssColor
			var hasColors [4]bool
			if prop == "border-color" {
				for i, f := range expanded {
					c, valid := resolveCSSColorValue(f, st, parent)
					if !valid {
						all = false
						break
					}
					colors[i], hasColors[i] = c, true
				}
				if all {
					for i := 0; i < 4; i++ {
						setBorderColor(st, i, colors[i], hasColors[i])
					}
					ok = true
				}
				break
			}
			for _, f := range expanded {
				switch prop {
				case "border-width":
					if _, valid := parseBorderWidth(f); !valid {
						all = false
					}
				case "border-style":
					if !isBorderStyle(strings.ToLower(f)) {
						all = false
					}
				}
			}
			if all {
				for i, f := range expanded {
					if prop == "border-width" {
						bw, _ := parseBorderWidth(f)
						setBorderWidth(st, i, bw)
					} else {
						setBorderStyle(st, i, strings.ToLower(f))
					}
				}
				ok = true
			}
		}
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		if bw, valid := parseBorderWidth(lower); valid {
			side := borderSideIndex(prop)
			setBorderWidth(st, side, bw)
			ok = true
		}
	case "border-top-style", "border-right-style", "border-bottom-style", "border-left-style":
		if isBorderStyle(lower) {
			setBorderStyle(st, borderSideIndex(prop), lower)
			ok = true
		}
	case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		if c, valid := resolveCSSColorValue(val, st, parent); valid {
			setBorderColor(st, borderSideIndex(prop), c, true)
			ok = true
		}
	case "width":
		if l, valid := parseCSSLength(lower); valid {
			st.width = l
			ok = true
		}
	case "max-width":
		if l, valid := parseCSSLength(lower); valid {
			st.maxWidth = l
			ok = true
		}
	case "min-width":
		if l, valid := parseCSSLength(lower); valid {
			st.minWidth = l
			ok = true
		}
	case "height":
		if l, valid := parseCSSLength(lower); valid {
			st.height = l
			ok = true
		}
	case "max-height":
		if l, valid := parseCSSLength(lower); valid {
			st.maxHeight = l
			ok = true
		}
	case "min-height":
		if l, valid := parseCSSLength(lower); valid {
			st.minHeight = l
			ok = true
		}
	case "display":
		switch lower {
		case "none":
			st.display = "none"
			st.displayNone = true
			ok = true
		case "block", "inline", "inline-block", "list-item", "table", "inline-table",
			"table-row-group", "table-header-group", "table-footer-group", "table-row",
			"table-cell", "table-column-group", "table-column", "table-caption", "run-in", "contents":
			st.display = lower
			st.displayNone = false
			ok = true
		}
	case "visibility":
		switch lower {
		case "visible":
			st.visibleHidden = false
			ok = true
		case "hidden", "collapse":
			st.visibleHidden = true
			ok = true
		}
	case "float":
		switch lower {
		case "left", "right", "none":
			st.float = lower
			ok = true
		}
	case "page-break-before", "break-before":
		if v, valid := normalizeBreakValue(lower); valid {
			if prop == "page-break-before" {
				st.pageBreakBefore = v
			} else {
				st.breakBefore = v
			}
			ok = true
		}
	case "page-break-after", "break-after":
		if v, valid := normalizeBreakValue(lower); valid {
			if prop == "page-break-after" {
				st.pageBreakAfter = v
			} else {
				st.breakAfter = v
			}
			ok = true
		}
	case "page-break-inside", "break-inside":
		if v, valid := normalizeBreakInside(lower); valid {
			if prop == "page-break-inside" {
				st.pageBreakInside = v
			} else {
				st.breakInside = v
			}
			ok = true
		}
	}
	st.hidden = st.displayNone || st.visibleHidden
	return ok
}

func resolveCSSColorValue(val string, st, parent *cssStyle) (cssColor, bool) {
	c, ok := parseCSSColor(val)
	if !ok {
		return cssColor{}, false
	}
	if c.current {
		if st.hasColor && !st.textColor.current {
			return st.textColor, true
		}
		if parent != nil && parent.hasColor && !parent.textColor.current {
			return parent.textColor, true
		}
		return cssColor{0, 0, 0, 255, false}, true
	}
	return c, true
}

func applyFontShorthand(st *cssStyle, val string) bool {
	fields := splitTopLevelFields(val)
	if len(fields) == 0 {
		return false
	}
	any := false
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		l := strings.ToLower(f)
		switch l {
		case "italic", "oblique":
			st.italic, st.hasItalic = true, true
			any = true
			continue
		case "bold", "bolder", "600", "700", "800", "900":
			st.bold, st.hasBold = true, true
			any = true
			continue
		case "normal", "small-caps", "lighter", "100", "200", "300", "400", "500":
			if l == "small-caps" {
				st.smallCaps = true
				any = true
			}
			continue
		}
		if slash := strings.IndexByte(f, '/'); slash >= 0 {
			size := strings.ToLower(f[:slash])
			lh := strings.ToLower(f[slash+1:])
			if scale, ok := parseCSSFontScale(size); ok {
				st.fontScale, st.hasFontScale = clampF32(scale, 0.72, 2.2), true
				if px, pxok := parseCSSFontPx(size); pxok {
					st.fontPx, st.hasFontPx = px, true
				}
				any = true
			}
			if v, ok := parseCSSLineHeight(lh); ok {
				st.lineHeight, st.hasLineHeight = v, true
			}
			if i+1 < len(fields) {
				st.fontFamily = strings.Join(fields[i+1:], " ")
			}
			return any
		}
		if scale, ok := parseCSSFontScale(l); ok {
			st.fontScale, st.hasFontScale = clampF32(scale, 0.72, 2.2), true
			if px, pxok := parseCSSFontPx(l); pxok {
				st.fontPx, st.hasFontPx = px, true
			}
			any = true
			if i+1 < len(fields) {
				st.fontFamily = strings.Join(fields[i+1:], " ")
			}
			return any
		}
	}
	if any && len(fields) > 0 {
		st.fontFamily = fields[len(fields)-1]
	}
	return any
}

func inheritCSSProperty(st, parent *cssStyle, prop string) {
	switch prop {
	case "color":
		st.textColor, st.hasColor = parent.textColor, parent.hasColor
	case "background-color", "background":
		st.background, st.hasBackground = parent.background, parent.hasBackground
	case "font-family":
		st.fontFamily = parent.fontFamily
	case "font-size":
		st.fontScale, st.hasFontScale = parent.fontScale, parent.hasFontScale
		st.fontPx, st.hasFontPx = parent.fontPx, parent.hasFontPx
	case "background-image":
		st.backgroundImage = parent.backgroundImage
	case "position":
		st.position = parent.position
	case "left":
		st.left = parent.left
	case "right":
		st.right = parent.right
	case "top":
		st.top = parent.top
	case "bottom":
		st.bottom = parent.bottom
	case "z-index":
		st.zIndex, st.hasZIndex = parent.zIndex, parent.hasZIndex
	case "font-weight":
		st.bold, st.hasBold = parent.bold, parent.hasBold
	case "font-style":
		st.italic, st.hasItalic = parent.italic, parent.hasItalic
	case "font-variant", "font-variant-caps":
		st.smallCaps = parent.smallCaps
	case "font":
		st.fontScale, st.hasFontScale = parent.fontScale, parent.hasFontScale
		st.fontPx, st.hasFontPx = parent.fontPx, parent.hasFontPx
		st.bold, st.hasBold = parent.bold, parent.hasBold
		st.italic, st.hasItalic = parent.italic, parent.hasItalic
		st.fontFamily = parent.fontFamily
		st.smallCaps = parent.smallCaps
		st.lineHeight, st.hasLineHeight = parent.lineHeight, parent.hasLineHeight
	case "line-height":
		st.lineHeight, st.hasLineHeight = parent.lineHeight, parent.hasLineHeight
	case "letter-spacing":
		st.letterSpacing, st.hasLetterSpacing = parent.letterSpacing, parent.hasLetterSpacing
	case "word-spacing":
		st.wordSpacing, st.hasWordSpacing = parent.wordSpacing, parent.hasWordSpacing
	case "text-align":
		st.align = parent.align
	case "text-align-last":
		st.textAlignLast = parent.textAlignLast
	case "text-indent":
		st.indent, st.hasIndent = parent.indent, parent.hasIndent
	case "text-transform":
		st.textTransform = parent.textTransform
	case "text-decoration", "text-decoration-line":
		st.underline, st.overline, st.strikeThrough = parent.underline, parent.overline, parent.strikeThrough
	case "text-decoration-color":
		// Decoration color is not surfaced yet; accepting inherit is enough.
	case "white-space":
		st.whiteSpace = parent.whiteSpace
	case "vertical-align":
		st.verticalAlign = parent.verticalAlign
	case "hyphens":
		st.hyphens = parent.hyphens
	case "direction":
		st.direction = parent.direction
	case "writing-mode", "-epub-writing-mode", "-webkit-writing-mode", "-ms-writing-mode":
		st.writingMode = parent.writingMode
	case "text-combine-upright":
		st.textCombine = parent.textCombine
	case "list-style-type":
		st.listStyleType = parent.listStyleType
	case "list-style-position":
		st.listStylePos = parent.listStylePos
	case "list-style":
		st.listStyleType = parent.listStyleType
		st.listStylePos = parent.listStylePos
	case "margin":
		st.marginTop, st.marginRight, st.marginBottom, st.marginLeft = parent.marginTop, parent.marginRight, parent.marginBottom, parent.marginLeft
		st.hasMarginTop, st.hasMarginBot = parent.hasMarginTop, parent.hasMarginBot
	case "margin-top":
		st.marginTop, st.hasMarginTop = parent.marginTop, parent.hasMarginTop
	case "margin-right":
		st.marginRight = parent.marginRight
	case "margin-bottom":
		st.marginBottom, st.hasMarginBot = parent.marginBottom, parent.hasMarginBot
	case "margin-left":
		st.marginLeft = parent.marginLeft
	case "padding":
		st.paddingTop, st.paddingRight, st.paddingBottom, st.paddingLeft = parent.paddingTop, parent.paddingRight, parent.paddingBottom, parent.paddingLeft
	case "padding-top":
		st.paddingTop = parent.paddingTop
	case "padding-right":
		st.paddingRight = parent.paddingRight
	case "padding-bottom":
		st.paddingBottom = parent.paddingBottom
	case "padding-left":
		st.paddingLeft = parent.paddingLeft
	case "border":
		st.borderTopWidth, st.borderRightWidth, st.borderBottomWidth, st.borderLeftWidth = parent.borderTopWidth, parent.borderRightWidth, parent.borderBottomWidth, parent.borderLeftWidth
		st.borderTopStyle, st.borderRightStyle, st.borderBottomStyle, st.borderLeftStyle = parent.borderTopStyle, parent.borderRightStyle, parent.borderBottomStyle, parent.borderLeftStyle
		st.borderTopColor, st.borderRightColor, st.borderBottomColor, st.borderLeftColor = parent.borderTopColor, parent.borderRightColor, parent.borderBottomColor, parent.borderLeftColor
		st.hasBorderTopColor, st.hasBorderRightCol, st.hasBorderBottomCol, st.hasBorderLeftCol = parent.hasBorderTopColor, parent.hasBorderRightCol, parent.hasBorderBottomCol, parent.hasBorderLeftCol
	case "border-top":
		st.borderTopWidth, st.borderTopStyle, st.borderTopColor, st.hasBorderTopColor = parent.borderTopWidth, parent.borderTopStyle, parent.borderTopColor, parent.hasBorderTopColor
	case "border-right":
		st.borderRightWidth, st.borderRightStyle, st.borderRightColor, st.hasBorderRightCol = parent.borderRightWidth, parent.borderRightStyle, parent.borderRightColor, parent.hasBorderRightCol
	case "border-bottom":
		st.borderBottomWidth, st.borderBottomStyle, st.borderBottomColor, st.hasBorderBottomCol = parent.borderBottomWidth, parent.borderBottomStyle, parent.borderBottomColor, parent.hasBorderBottomCol
	case "border-left":
		st.borderLeftWidth, st.borderLeftStyle, st.borderLeftColor, st.hasBorderLeftCol = parent.borderLeftWidth, parent.borderLeftStyle, parent.borderLeftColor, parent.hasBorderLeftCol
	case "border-width":
		st.borderTopWidth, st.borderRightWidth, st.borderBottomWidth, st.borderLeftWidth = parent.borderTopWidth, parent.borderRightWidth, parent.borderBottomWidth, parent.borderLeftWidth
	case "border-style":
		st.borderTopStyle, st.borderRightStyle, st.borderBottomStyle, st.borderLeftStyle = parent.borderTopStyle, parent.borderRightStyle, parent.borderBottomStyle, parent.borderLeftStyle
	case "border-color":
		st.borderTopColor, st.borderRightColor, st.borderBottomColor, st.borderLeftColor = parent.borderTopColor, parent.borderRightColor, parent.borderBottomColor, parent.borderLeftColor
		st.hasBorderTopColor, st.hasBorderRightCol, st.hasBorderBottomCol, st.hasBorderLeftCol = parent.hasBorderTopColor, parent.hasBorderRightCol, parent.hasBorderBottomCol, parent.hasBorderLeftCol
	case "border-top-width":
		st.borderTopWidth = parent.borderTopWidth
	case "border-right-width":
		st.borderRightWidth = parent.borderRightWidth
	case "border-bottom-width":
		st.borderBottomWidth = parent.borderBottomWidth
	case "border-left-width":
		st.borderLeftWidth = parent.borderLeftWidth
	case "border-top-style":
		st.borderTopStyle = parent.borderTopStyle
	case "border-right-style":
		st.borderRightStyle = parent.borderRightStyle
	case "border-bottom-style":
		st.borderBottomStyle = parent.borderBottomStyle
	case "border-left-style":
		st.borderLeftStyle = parent.borderLeftStyle
	case "border-top-color":
		st.borderTopColor, st.hasBorderTopColor = parent.borderTopColor, parent.hasBorderTopColor
	case "border-right-color":
		st.borderRightColor, st.hasBorderRightCol = parent.borderRightColor, parent.hasBorderRightCol
	case "border-bottom-color":
		st.borderBottomColor, st.hasBorderBottomCol = parent.borderBottomColor, parent.hasBorderBottomCol
	case "border-left-color":
		st.borderLeftColor, st.hasBorderLeftCol = parent.borderLeftColor, parent.hasBorderLeftCol
	case "width":
		st.width = parent.width
	case "max-width":
		st.maxWidth = parent.maxWidth
	case "min-width":
		st.minWidth = parent.minWidth
	case "height":
		st.height = parent.height
	case "max-height":
		st.maxHeight = parent.maxHeight
	case "min-height":
		st.minHeight = parent.minHeight
	case "display":
		st.display, st.displayNone = parent.display, parent.displayNone
	case "visibility":
		st.visibleHidden = parent.visibleHidden
	case "float":
		st.float = parent.float
	case "page-break-before":
		st.pageBreakBefore = parent.pageBreakBefore
	case "page-break-after":
		st.pageBreakAfter = parent.pageBreakAfter
	case "page-break-inside":
		st.pageBreakInside = parent.pageBreakInside
	case "break-before":
		st.breakBefore = parent.breakBefore
	case "break-after":
		st.breakAfter = parent.breakAfter
	case "break-inside":
		st.breakInside = parent.breakInside
	}
}

func initialCSSProperty(st *cssStyle, prop string) {
	switch prop {
	case "color":
		st.textColor, st.hasColor = cssColor{}, false
	case "background-color", "background":
		st.background, st.hasBackground = cssColor{}, false
	case "font-family":
		st.fontFamily = ""
	case "font-size":
		st.fontScale, st.hasFontScale = 0, false
		st.fontPx, st.hasFontPx = 0, false
	case "background-image":
		st.backgroundImage = ""
	case "position":
		st.position = "static"
	case "left":
		st.left = cssOffset{}
	case "right":
		st.right = cssOffset{}
	case "top":
		st.top = cssOffset{}
	case "bottom":
		st.bottom = cssOffset{}
	case "z-index":
		st.zIndex, st.hasZIndex = 0, false
	case "font-weight":
		st.bold, st.hasBold = false, true
	case "font-style":
		st.italic, st.hasItalic = false, true
	case "font-variant", "font-variant-caps":
		st.smallCaps = false
	case "font":
		st.fontScale, st.hasFontScale = 0, false
		st.bold, st.hasBold = false, false
		st.italic, st.hasItalic = false, false
		st.fontFamily = ""
		st.smallCaps = false
		st.lineHeight, st.hasLineHeight = 0, false
	case "line-height":
		st.lineHeight, st.hasLineHeight = 0, false
	case "letter-spacing":
		st.letterSpacing, st.hasLetterSpacing = 0, false
	case "word-spacing":
		st.wordSpacing, st.hasWordSpacing = 0, false
	case "text-align":
		st.align = ""
	case "text-align-last":
		st.textAlignLast = ""
	case "text-indent":
		st.indent, st.hasIndent = 0, false
	case "text-transform":
		st.textTransform = ""
	case "text-decoration", "text-decoration-line":
		st.underline, st.overline, st.strikeThrough = false, false, false
	case "text-decoration-color":
	case "white-space":
		st.whiteSpace = "normal"
	case "vertical-align":
		st.verticalAlign = ""
	case "hyphens":
		st.hyphens = ""
	case "direction":
		st.direction = ""
	case "writing-mode", "-epub-writing-mode", "-webkit-writing-mode", "-ms-writing-mode":
		st.writingMode = "horizontal-tb"
	case "text-combine-upright":
		st.textCombine = ""
	case "list-style-type":
		st.listStyleType = "disc"
	case "list-style-position":
		st.listStylePos = "outside"
	case "list-style":
		st.listStyleType = "disc"
		st.listStylePos = "outside"
	case "margin":
		st.marginTop, st.marginRight, st.marginBottom, st.marginLeft = 0, 0, 0, 0
		st.hasMarginTop, st.hasMarginBot = true, true
	case "margin-top":
		st.marginTop, st.hasMarginTop = 0, true
	case "margin-right":
		st.marginRight = 0
	case "margin-bottom":
		st.marginBottom, st.hasMarginBot = 0, true
	case "margin-left":
		st.marginLeft = 0
	case "padding":
		st.paddingTop, st.paddingRight, st.paddingBottom, st.paddingLeft = 0, 0, 0, 0
	case "padding-top":
		st.paddingTop = 0
	case "padding-right":
		st.paddingRight = 0
	case "padding-bottom":
		st.paddingBottom = 0
	case "padding-left":
		st.paddingLeft = 0
	case "border":
		st.borderTopWidth, st.borderRightWidth, st.borderBottomWidth, st.borderLeftWidth = 0, 0, 0, 0
		st.borderTopStyle, st.borderRightStyle, st.borderBottomStyle, st.borderLeftStyle = "none", "none", "none", "none"
		st.borderTopColor, st.borderRightColor, st.borderBottomColor, st.borderLeftColor = cssColor{}, cssColor{}, cssColor{}, cssColor{}
		st.hasBorderTopColor, st.hasBorderRightCol, st.hasBorderBottomCol, st.hasBorderLeftCol = false, false, false, false
	case "border-top":
		st.borderTopWidth, st.borderTopStyle, st.borderTopColor, st.hasBorderTopColor = 0, "none", cssColor{}, false
	case "border-right":
		st.borderRightWidth, st.borderRightStyle, st.borderRightColor, st.hasBorderRightCol = 0, "none", cssColor{}, false
	case "border-bottom":
		st.borderBottomWidth, st.borderBottomStyle, st.borderBottomColor, st.hasBorderBottomCol = 0, "none", cssColor{}, false
	case "border-left":
		st.borderLeftWidth, st.borderLeftStyle, st.borderLeftColor, st.hasBorderLeftCol = 0, "none", cssColor{}, false
	case "border-width":
		st.borderTopWidth, st.borderRightWidth, st.borderBottomWidth, st.borderLeftWidth = 0, 0, 0, 0
	case "border-style":
		st.borderTopStyle, st.borderRightStyle, st.borderBottomStyle, st.borderLeftStyle = "none", "none", "none", "none"
	case "border-color":
		st.borderTopColor, st.borderRightColor, st.borderBottomColor, st.borderLeftColor = cssColor{}, cssColor{}, cssColor{}, cssColor{}
		st.hasBorderTopColor, st.hasBorderRightCol, st.hasBorderBottomCol, st.hasBorderLeftCol = false, false, false, false
	case "border-top-width":
		st.borderTopWidth = 0
	case "border-right-width":
		st.borderRightWidth = 0
	case "border-bottom-width":
		st.borderBottomWidth = 0
	case "border-left-width":
		st.borderLeftWidth = 0
	case "border-top-style":
		st.borderTopStyle = "none"
	case "border-right-style":
		st.borderRightStyle = "none"
	case "border-bottom-style":
		st.borderBottomStyle = "none"
	case "border-left-style":
		st.borderLeftStyle = "none"
	case "border-top-color":
		st.borderTopColor, st.hasBorderTopColor = cssColor{}, false
	case "border-right-color":
		st.borderRightColor, st.hasBorderRightCol = cssColor{}, false
	case "border-bottom-color":
		st.borderBottomColor, st.hasBorderBottomCol = cssColor{}, false
	case "border-left-color":
		st.borderLeftColor, st.hasBorderLeftCol = cssColor{}, false
	case "width":
		st.width = cssLength{}
	case "max-width":
		st.maxWidth = cssLength{}
	case "min-width":
		st.minWidth = cssLength{}
	case "height":
		st.height = cssLength{}
	case "max-height":
		st.maxHeight = cssLength{}
	case "min-height":
		st.minHeight = cssLength{}
	case "display":
		st.display, st.displayNone = "", false
	case "visibility":
		st.visibleHidden = false
	case "float":
		st.float = ""
	case "page-break-before":
		st.pageBreakBefore = ""
	case "page-break-after":
		st.pageBreakAfter = ""
	case "page-break-inside":
		st.pageBreakInside = ""
	case "break-before":
		st.breakBefore = ""
	case "break-after":
		st.breakAfter = ""
	case "break-inside":
		st.breakInside = ""
	}
}

func borderSideIndex(prop string) int {
	switch {
	case strings.Contains(prop, "-top-"):
		return 0
	case strings.Contains(prop, "-right-"):
		return 1
	case strings.Contains(prop, "-bottom-"):
		return 2
	default:
		return 3
	}
}

func setBorderWidth(st *cssStyle, side int, w float32) {
	switch side {
	case 0:
		st.borderTopWidth = w
	case 1:
		st.borderRightWidth = w
	case 2:
		st.borderBottomWidth = w
	default:
		st.borderLeftWidth = w
	}
}

func setBorderStyle(st *cssStyle, side int, s string) {
	if s == "none" || s == "hidden" {
		setBorderWidth(st, side, 0)
	}
	switch side {
	case 0:
		st.borderTopStyle = s
	case 1:
		st.borderRightStyle = s
	case 2:
		st.borderBottomStyle = s
	default:
		st.borderLeftStyle = s
	}
}

func setBorderColor(st *cssStyle, side int, c cssColor, has bool) {
	switch side {
	case 0:
		st.borderTopColor, st.hasBorderTopColor = c, has
	case 1:
		st.borderRightColor, st.hasBorderRightCol = c, has
	case 2:
		st.borderBottomColor, st.hasBorderBottomCol = c, has
	default:
		st.borderLeftColor, st.hasBorderLeftCol = c, has
	}
}

func setBorderSide(st *cssStyle, side int, w float32, style string, c cssColor, hasColor bool, cur, parent *cssStyle) {
	setBorderStyle(st, side, style)
	if style != "none" && style != "hidden" {
		setBorderWidth(st, side, w)
	}
	if hasColor {
		if c.current {
			resolved, _ := resolveCSSColorValue("currentcolor", cur, parent)
			c = resolved
		}
		setBorderColor(st, side, c, true)
	}
}

func isBorderStyle(s string) bool {
	switch s {
	case "none", "hidden", "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func parseBorderWidth(s string) (float32, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "thin":
		return 1, true
	case "medium":
		return 3, true
	case "thick":
		return 5, true
	}
	px, ok := parseCSSSpacingPx(s)
	if !ok {
		return 0, false
	}
	if px < 0 {
		return 0, false
	}
	if px > 32 {
		px = 32
	}
	return px, true
}

func parseBorderShorthand(val string) (width float32, style string, color cssColor, hasColor, ok bool) {
	fields := splitTopLevelFields(val)
	if len(fields) == 0 {
		return 0, "", cssColor{}, false, false
	}
	parsedAny := false
	hasWidth := false
	for _, f := range fields {
		l := strings.ToLower(f)
		if isBorderStyle(l) {
			style = l
			parsedAny = true
			continue
		}
		if w, valid := parseBorderWidth(l); valid {
			width = w
			hasWidth = true
			parsedAny = true
			continue
		}
		if c, valid := parseCSSColor(f); valid {
			color = c
			hasColor = true
			parsedAny = true
			continue
		}
	}
	if !parsedAny {
		return 0, "", cssColor{}, false, false
	}
	if style == "" {
		style = "none"
	}
	if style != "none" && style != "hidden" && !hasWidth {
		width = 3
	}
	if style == "none" || style == "hidden" {
		width = 0
	}
	return width, style, color, hasColor, true
}

func expandBox4(fields []string) []string {
	switch len(fields) {
	case 1:
		return []string{fields[0], fields[0], fields[0], fields[0]}
	case 2:
		return []string{fields[0], fields[1], fields[0], fields[1]}
	case 3:
		return []string{fields[0], fields[1], fields[2], fields[1]}
	case 4:
		return fields
	default:
		return nil
	}
}

func parseSpacingBox(val string, padding bool) ([4]float32, bool) {
	fields := splitTopLevelFields(val)
	if len(fields) < 1 || len(fields) > 4 {
		return [4]float32{}, false
	}
	expanded := expandBox4(fields)
	var out [4]float32
	for i, f := range expanded {
		if padding && strings.EqualFold(f, "auto") {
			return out, false
		}
		px, ok := parseCSSSpacingPx(f)
		if !ok {
			return out, false
		}
		if padding {
			px = clampF32(px, 0, 64)
		} else {
			px = clampF32(px, 0, 48)
		}
		out[i] = px
	}
	return out, true
}

func normalizeBreakValue(s string) (string, bool) {
	switch s {
	case "auto", "always", "avoid", "page", "left", "right", "recto", "verso", "column", "avoid-page", "avoid-column":
		return s, true
	}
	return "", false
}

func normalizeBreakInside(s string) (string, bool) {
	switch s {
	case "auto", "avoid", "avoid-page", "avoid-column", "avoid-region":
		return s, true
	}
	return "", false
}

func parseListStyleType(val string) (string, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return "", false
	}
	if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
		if unq, err := strconv.Unquote(val); err == nil {
			return unq, true
		}
		return val[1 : len(val)-1], true
	}
	l := strings.ToLower(val)
	for i := 0; i < len(l); i++ {
		c := l[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return "", false
		}
	}
	switch l {
	case "decimal", "decimal-leading-zero", "lower-alpha", "lower-latin",
		"upper-alpha", "upper-latin", "lower-roman", "upper-roman",
		"cjk-ideographic", "disc", "circle", "square", "none",
		"lower-greek", "armenian", "georgian":
		return l, true
	}
	return l, true
}

func parseCSSLineHeight(lower string) (float32, bool) {
	if f, err := strconv.ParseFloat(lower, 32); err == nil {
		if f <= 0 || math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return 0, false
		}
		return clampF32(float32(f), 0.8, 4), true
	}
	if strings.HasSuffix(lower, "%") {
		if f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(lower, "%")), 32); err == nil && f > 0 {
			return clampF32(float32(f)/100, 0.8, 4), true
		}
		return 0, false
	}
	px, ok := parseCSSSpacingPx(lower)
	if !ok || px <= 0 {
		return 0, false
	}
	return clampF32(px/16, 0.8, 4), true
}

// parseCSSSpacingEm converts a length to em units (1em = 16px base).
func parseCSSSpacingEm(lower string) (float32, bool) {
	lower = strings.TrimSpace(lower)
	if lower == "0" {
		return 0, true
	}
	if s, ok := strings.CutSuffix(lower, "em"); ok && !strings.HasSuffix(lower, "rem") {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		return float32(f), err == nil
	}
	px, ok := parseCSSSpacingPx(lower)
	if !ok {
		return 0, false
	}
	return px / 16, true
}

// parseCSSEm is the legacy text-indent parser, extended to all units.
func parseCSSEm(val string) (float32, bool) {
	val = strings.ToLower(strings.TrimSpace(val))
	if val == "0" {
		return 0, true
	}
	if strings.HasSuffix(val, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "%")), 32)
		if err != nil {
			return 0, false
		}
		return float32(f) * readerViewportWidth / 100 / 16, true
	}
	if strings.HasSuffix(val, "em") && !strings.HasSuffix(val, "rem") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "em")), 32)
		return float32(f), err == nil
	}
	px, ok := parseCSSSpacingPx(val)
	if !ok {
		return 0, false
	}
	return px / 16, true
}

const (
	readerViewportWidth  = float32(680)
	readerViewportHeight = float32(1000)
)

// parseCSSSpacingPx converts any supported CSS length to pixels in the
// reader's approximate viewport. Percentages and vw/vh use the 680px reading
// width estimate.
func parseCSSSpacingPx(val string) (float32, bool) {
	val = strings.ToLower(strings.TrimSpace(val))
	if val == "" {
		return 0, false
	}
	if val == "0" || val == "+0" || val == "-0" {
		return 0, true
	}
	parse := func(s, unit string) (float32, bool) {
		f64, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsNaN(f64) || math.IsInf(f64, 0) {
			return 0, false
		}
		f := float32(f64)
		switch unit {
		case "px":
			return f, true
		case "pt":
			return f * 4 / 3, true
		case "pc":
			return f * 16, true
		case "in":
			return f * 96, true
		case "cm":
			return f * 96 / 2.54, true
		case "mm":
			return f * 96 / 25.4, true
		case "q":
			return f * 96 / 101.6, true
		case "em", "rem":
			return f * 16, true
		case "ex", "ch":
			return f * 8, true
		case "%", "vw":
			return f * readerViewportWidth / 100, true
		case "vh":
			return f * readerViewportHeight / 100, true
		}
		return 0, false
	}
	units := []string{"rem", "px", "pt", "pc", "in", "cm", "mm", "em", "ex", "ch", "vw", "vh", "q", "%"}
	for _, u := range units {
		if strings.HasSuffix(val, u) {
			s := strings.TrimSpace(strings.TrimSuffix(val, u))
			if s == "" {
				return 0, false
			}
			return parse(s, u)
		}
	}
	f, err := strconv.ParseFloat(val, 32)
	if err == nil && f == 0 {
		return 0, true
	}
	return 0, false
}

// parseCSSPx is kept for compatibility with existing tests/code.
func parseCSSPx(val string) (float32, bool) {
	if val == "auto" {
		return 0, false
	}
	return parseCSSSpacingPx(val)
}

func parseCSSLength(val string) (cssLength, bool) {
	val = strings.ToLower(strings.TrimSpace(val))
	switch val {
	case "", "auto", "none", "initial", "inherit", "unset", "fit-content", "max-content", "min-content":
		return cssLength{}, false
	}
	if val == "0" {
		return cssLength{val: 0, unit: "px"}, true
	}
	if s, ok := strings.CutSuffix(val, "%"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || f < 0 {
			return cssLength{}, false
		}
		if f == 0 {
			return cssLength{val: 0, unit: "px"}, true
		}
		return cssLength{val: clampF32(float32(f), 0.1, 100), unit: "%"}, true
	}
	if s, ok := strings.CutSuffix(val, "vw"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || f < 0 {
			return cssLength{}, false
		}
		if f == 0 {
			return cssLength{val: 0, unit: "px"}, true
		}
		return cssLength{val: clampF32(float32(f), 0.1, 100), unit: "%"}, true
	}
	if s, ok := strings.CutSuffix(val, "vh"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || f < 0 {
			return cssLength{}, false
		}
		if f == 0 {
			return cssLength{val: 0, unit: "px"}, true
		}
		return cssLength{val: clampF32(float32(f), 0.1, 100), unit: "%"}, true
	}
	px, ok := parseCSSSpacingPx(val)
	if !ok || px < 0 {
		return cssLength{}, false
	}
	if px == 0 {
		return cssLength{val: 0, unit: "px"}, true
	}
	if strings.HasSuffix(val, "em") && !strings.HasSuffix(val, "rem") {
		return cssLength{val: clampF32(px/16, 0.01, 100), unit: "em"}, true
	}
	if strings.HasSuffix(val, "rem") {
		return cssLength{val: clampF32(px/16, 0.01, 100), unit: "em"}, true
	}
	if strings.HasSuffix(val, "ex") || strings.HasSuffix(val, "ch") {
		return cssLength{val: clampF32(px/16, 0.01, 100), unit: "em"}, true
	}
	return cssLength{val: px, unit: "px"}, true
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

// parseCSSOffset parses a signed length for left/top/right/bottom. Absolute
// units normalize to px; percentages and viewport units stay relative.
func parseCSSOffset(val string) (cssOffset, bool) {
	val = strings.ToLower(strings.TrimSpace(val))
	if val == "" {
		return cssOffset{}, false
	}
	if val == "0" || val == "+0" || val == "-0" {
		return cssOffset{val: 0, unit: "px", set: true}, true
	}
	units := []string{"rem", "px", "pt", "pc", "in", "cm", "mm", "em", "ex", "ch", "vw", "vh", "q", "%"}
	for _, unit := range units {
		if !strings.HasSuffix(val, unit) {
			continue
		}
		raw := strings.TrimSpace(strings.TrimSuffix(val, unit))
		if raw == "" {
			return cssOffset{}, false
		}
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return cssOffset{}, false
		}
		v := float32(f)
		switch unit {
		case "px":
			return cssOffset{val: v, unit: "px", set: true}, true
		case "pt":
			return cssOffset{val: v * 4 / 3, unit: "px", set: true}, true
		case "pc":
			return cssOffset{val: v * 16, unit: "px", set: true}, true
		case "in":
			return cssOffset{val: v * 96, unit: "px", set: true}, true
		case "cm":
			return cssOffset{val: v * 96 / 2.54, unit: "px", set: true}, true
		case "mm":
			return cssOffset{val: v * 96 / 25.4, unit: "px", set: true}, true
		case "q":
			return cssOffset{val: v * 96 / 101.6, unit: "px", set: true}, true
		case "em", "rem":
			return cssOffset{val: clampF32(v*16, -100000, 100000), unit: "px", set: true}, true
		case "ex", "ch":
			return cssOffset{val: v * 8, unit: "px", set: true}, true
		case "vw":
			return cssOffset{val: v, unit: "vw", set: true}, true
		case "vh":
			return cssOffset{val: v, unit: "vh", set: true}, true
		case "%":
			return cssOffset{val: v, unit: "%", set: true}, true
		}
	}
	return cssOffset{}, false
}

// parseCSSFontPx parses font-size into an absolute CSS px value for
// fixed-layout pages (the reflowable reader keeps using fontScale).
func parseCSSFontPx(val string) (float32, bool) {
	val = strings.ToLower(strings.TrimSpace(val))
	switch val {
	case "xx-small":
		return 9, true
	case "x-small":
		return 10, true
	case "small", "smaller":
		return 13, true
	case "medium":
		return 16, true
	case "large", "larger":
		return 18, true
	case "x-large":
		return 24, true
	case "xx-large":
		return 32, true
	case "xxx-large":
		return 48, true
	}
	parse := func(s string, mult float32) (float32, bool) {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
			return 0, false
		}
		px := float32(f) * mult
		if px <= 0 || px > 512 {
			return 0, false
		}
		return px, true
	}
	switch {
	case strings.HasSuffix(val, "%"):
		return parse(strings.TrimSuffix(val, "%"), 16.0/100)
	case strings.HasSuffix(val, "rem"):
		return parse(strings.TrimSuffix(val, "rem"), 16)
	case strings.HasSuffix(val, "em"):
		return parse(strings.TrimSuffix(val, "em"), 16)
	case strings.HasSuffix(val, "px"):
		return parse(strings.TrimSuffix(val, "px"), 1)
	case strings.HasSuffix(val, "pt"):
		return parse(strings.TrimSuffix(val, "pt"), 4.0/3)
	case strings.HasSuffix(val, "ex"), strings.HasSuffix(val, "ch"):
		return parse(strings.TrimSuffix(strings.TrimSuffix(val, "ex"), "ch"), 8)
	}
	return 0, false
}

func parseCSSFontScale(val string) (float32, bool) {
	val = strings.ToLower(strings.TrimSpace(val))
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
	case "xxx-large":
		return 2.0, true
	}
	if strings.HasSuffix(val, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "%")), 32)
		return float32(f / 100), err == nil && f > 0
	}
	if strings.HasSuffix(val, "em") && !strings.HasSuffix(val, "rem") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "em")), 32)
		return float32(f), err == nil && f > 0
	}
	if strings.HasSuffix(val, "rem") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "rem")), 32)
		return float32(f), err == nil && f > 0
	}
	if strings.HasSuffix(val, "px") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "px")), 32)
		return float32(f / 16), err == nil && f > 0
	}
	if strings.HasSuffix(val, "pt") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "pt")), 32)
		return float32(f / 12), err == nil && f > 0
	}
	if strings.HasSuffix(val, "ex") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "ex")), 32)
		return float32(f * 0.5), err == nil && f > 0
	}
	if strings.HasSuffix(val, "ch") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "ch")), 32)
		return float32(f * 0.5), err == nil && f > 0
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
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func hasNodeAttr(n *html.Node, key string) bool {
	if n == nil {
		return false
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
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
