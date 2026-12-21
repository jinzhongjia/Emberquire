package render

import (
	"sort"
	"strings"

	"golang.org/x/net/html"
)

const (
	maxCSSRules           = 20000
	maxStylesheetBytes    = 2 << 20
	maxCSSParseTotalBytes = 8 << 20
	maxSelectorBytes      = 1024
	maxSelectorCompounds  = 32
	maxSelectorListItems  = 256
	maxCSSImportDepth     = 8
	maxFontFaces          = 256
	maxDeclarations       = 512
)

// cssFontSrc is one src descriptor entry of an @font-face rule.
type cssFontSrc struct {
	Kind   string // "local" or "url"
	Value  string
	Format string // lower-case format() hint, "" when absent
}

// cssFontFace stores a parsed @font-face rule, including its ordered src
// list and the stylesheet path used to resolve relative url()s.
type cssFontFace struct {
	Family       string
	Src          string
	URLs         []string
	SrcList      []cssFontSrc
	Weight       string
	Style        string
	UnicodeRange string
	BasePath     string
}

type cssRule struct {
	selector cssSelector
	order    int
	decls    []cssDecl
}

type cssRuleIndex struct {
	byID      map[string][]int
	byClass   map[string][]int
	byTag     map[string][]int
	universal []int
}

type cssSheet struct {
	rules            []cssRule
	pseudoRules      []cssRule
	fontFaces        []cssFontFace
	nextOrder        int
	index            *cssRuleIndex
	session          *Session
	resolvedFamilies map[string]string
}

func (s *cssSheet) ruleCount() int { return len(s.rules) + len(s.pseudoRules) }

func (s *cssSheet) merge(other cssSheet) {
	base := s.nextOrder
	for _, r := range other.rules {
		if s.ruleCount() >= maxCSSRules {
			break
		}
		r.order += base
		s.rules = append(s.rules, r)
	}
	for _, r := range other.pseudoRules {
		if s.ruleCount() >= maxCSSRules {
			break
		}
		r.order += base
		s.pseudoRules = append(s.pseudoRules, r)
	}
	for _, f := range other.fontFaces {
		if len(s.fontFaces) >= maxFontFaces {
			break
		}
		s.fontFaces = append(s.fontFaces, f)
	}
	s.nextOrder += other.nextOrder
	if other.nextOrder == 0 {
		s.nextOrder = base
	}
	s.index = nil
}

// cssParseContext carries manifest import resolution and resource limits
// while parsing a chapter's stylesheets.
type cssParseContext struct {
	session   *Session
	basePath  string
	depth     int
	stack     map[string]bool
	total     *int
	viewportW float32
}

func stripCSSComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	var quote byte
	escaped := false
	for i := 0; i < len(src); {
		c := src[i]
		if quote != 0 {
			b.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			i++
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			b.WriteByte(c)
			i++
			continue
		}
		if i+1 < len(src) && c == '/' && src[i+1] == '*' {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				break
			}
			i += 2 + end + 2
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func isCSSSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\f'
}

// parseCSS parses a stylesheet with no external imports.
func parseCSS(src string) cssSheet {
	return parseCSSWithContext(src, nil)
}

func parseCSSWithContext(src string, ctx *cssParseContext) cssSheet {
	if len(src) > maxStylesheetBytes {
		src = src[:maxStylesheetBytes]
	}
	if ctx != nil && ctx.total != nil {
		remaining := maxCSSParseTotalBytes - *ctx.total
		if remaining <= 0 {
			return cssSheet{}
		}
		if len(src) > remaining {
			src = src[:remaining]
		}
		*ctx.total += len(src)
	}
	src = stripCSSComments(src)
	sheet := &cssSheet{}
	p := &cssParser{src: src, sheet: sheet, ctx: ctx}
	p.parse()
	return *sheet
}

type cssParser struct {
	src   string
	pos   int
	sheet *cssSheet
	ctx   *cssParseContext
}

func (p *cssParser) parse() {
	for p.pos < len(p.src) {
		for p.pos < len(p.src) && (isCSSSpace(p.src[p.pos]) || p.src[p.pos] == ';') {
			p.pos++
		}
		if p.pos >= len(p.src) {
			break
		}
		if p.src[p.pos] == '@' {
			p.parseAtRule()
			continue
		}
		p.parseQualifiedRule()
	}
}

func (p *cssParser) parseQualifiedRule() {
	start := p.pos
	brace := findTopLevelByte(p.src, start, '{')
	if brace < 0 {
		p.pos = len(p.src)
		return
	}
	selText := strings.TrimSpace(p.src[start:brace])
	end := findMatchingBrace(p.src, brace)
	if end < 0 {
		p.pos = len(p.src)
		return
	}
	block := p.src[brace+1 : end]
	p.pos = end + 1
	if selText == "" || p.sheet.ruleCount() >= maxCSSRules {
		return
	}
	sels, ok := parseSelectorList(selText)
	if !ok || len(sels) == 0 {
		// Invalid selector list: drop this rule only.
		return
	}
	decls := parseCSSBlock(block)
	if len(decls) == 0 {
		return
	}
	if len(decls) > maxDeclarations {
		decls = decls[:maxDeclarations]
	}
	order := p.sheet.nextOrder
	p.sheet.nextOrder++
	for _, sel := range sels {
		if p.sheet.ruleCount() >= maxCSSRules {
			return
		}
		r := cssRule{selector: sel, order: order, decls: decls}
		if sel.pseudoElement != "" {
			p.sheet.pseudoRules = append(p.sheet.pseudoRules, r)
		} else {
			p.sheet.rules = append(p.sheet.rules, r)
		}
	}
}

func (p *cssParser) parseAtRule() {
	// p.src[p.pos] == '@'
	p.pos++
	nameStart := p.pos
	for p.pos < len(p.src) && isIdentChar(p.src[p.pos]) {
		p.pos++
	}
	name := strings.ToLower(p.src[nameStart:p.pos])
	headerStart := p.pos
	// Find the end of the prelude: top-level ';' or '{'.
	scan := p.pos
	depth := 0
	var quote byte
	escaped := false
	delim := byte(0)
	delimPos := -1
	for scan < len(p.src) {
		c := p.src[scan]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			scan++
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			scan++
			continue
		}
		if c == '(' || c == '[' {
			depth++
			scan++
			continue
		}
		if c == ')' || c == ']' {
			if depth > 0 {
				depth--
			}
			scan++
			continue
		}
		if depth == 0 && (c == ';' || c == '{') {
			delim = c
			delimPos = scan
			break
		}
		scan++
	}
	if delimPos < 0 {
		p.pos = len(p.src)
		return
	}
	prelude := strings.TrimSpace(p.src[headerStart:delimPos])
	if delim == ';' {
		p.pos = delimPos + 1
		switch name {
		case "charset", "namespace", "import":
			if name == "import" {
				p.handleImport(prelude)
			}
		}
		return
	}
	end := findMatchingBrace(p.src, delimPos)
	if end < 0 {
		p.pos = len(p.src)
		return
	}
	block := p.src[delimPos+1 : end]
	p.pos = end + 1
	switch name {
	case "media":
		if evalMediaQueryList(prelude, p.viewportWidth()) {
			p.parseNested(block)
		}
	case "supports":
		if evalSupportsCondition(prelude) {
			p.parseNested(block)
		}
	case "font-face":
		p.parseFontFace(block)
	case "page", "namespace", "charset", "keyframes", "-webkit-keyframes", "counter-style", "font-feature-values", "layer":
		// Accepted and ignored without error.
	default:
		if strings.HasPrefix(name, "media") || strings.HasPrefix(name, "supports") {
			return
		}
	}
}

func (p *cssParser) viewportWidth() float32 {
	if p.ctx != nil && p.ctx.viewportW > 0 {
		return p.ctx.viewportW
	}
	return readerViewportWidth
}

func (p *cssParser) parseNested(block string) {
	sub := &cssParser{src: block, sheet: p.sheet, ctx: p.ctx}
	sub.parse()
}

func (p *cssParser) parseFontFace(block string) {
	if len(p.sheet.fontFaces) >= maxFontFaces {
		return
	}
	var ff cssFontFace
	for _, part := range splitTopLevel(block, ';') {
		colon := topLevelIndex(part, ':')
		if colon < 0 {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(part[:colon]))
		val := strings.TrimSpace(part[colon+1:])
		switch prop {
		case "font-family":
			ff.Family = strings.Trim(val, `"'`)
		case "src":
			ff.Src = val
			ff.SrcList = parseFontSrcList(val)
			for _, src := range ff.SrcList {
				if src.Kind == "url" {
					ff.URLs = append(ff.URLs, src.Value)
				}
			}
			if len(ff.URLs) == 0 {
				ff.URLs = extractCSSURLs(val)
			}
		case "font-weight":
			ff.Weight = val
		case "font-style":
			ff.Style = val
		case "unicode-range":
			ff.UnicodeRange = val
		}
	}
	if p.ctx != nil {
		ff.BasePath = p.ctx.basePath
	}
	if ff.Family != "" || ff.Src != "" {
		p.sheet.fontFaces = append(p.sheet.fontFaces, ff)
	}
}

// parseFontSrcList parses a CSS @font-face src list in source order.
func parseFontSrcList(src string) []cssFontSrc {
	var out []cssFontSrc
	for _, item := range splitTopLevel(src, ',') {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		var cur cssFontSrc
		for _, fn := range parseCSSFunctions(item) {
			switch fn.name {
			case "local":
				if cur.Kind == "" {
					val := strings.Trim(strings.TrimSpace(fn.arg), `"'`)
					if val != "" {
						cur.Kind, cur.Value = "local", val
					}
				}
			case "url":
				if cur.Kind == "" {
					val := strings.Trim(strings.TrimSpace(fn.arg), `"'`)
					if val != "" {
						cur.Kind, cur.Value = "url", val
					}
				}
			case "format":
				val := strings.TrimSpace(fn.arg)
				if comma := topLevelIndex(val, ','); comma >= 0 {
					val = val[:comma]
				}
				cur.Format = strings.ToLower(strings.Trim(strings.TrimSpace(val), `"'`))
			}
		}
		if cur.Kind != "" {
			out = append(out, cur)
		}
	}
	return out
}

type cssFunctionToken struct {
	name string
	arg  string
}

// parseCSSFunctions extracts name(arg) tokens from one src item, honoring
// quotes and nested parentheses.
func parseCSSFunctions(s string) []cssFunctionToken {
	var out []cssFunctionToken
	for i := 0; i < len(s); {
		for i < len(s) && (isCSSSpace(s[i]) || s[i] == ',') {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		for i < len(s) && isIdentChar(s[i]) {
			i++
		}
		name := strings.ToLower(s[start:i])
		for i < len(s) && isCSSSpace(s[i]) {
			i++
		}
		if name != "" && i < len(s) && s[i] == '(' {
			open := i
			depth := 0
			var quote byte
			escaped := false
			i++
			for i < len(s) {
				c := s[i]
				if quote != 0 {
					if escaped {
						escaped = false
					} else if c == '\\' {
						escaped = true
					} else if c == quote {
						quote = 0
					}
					i++
					continue
				}
				if c == '\'' || c == '"' {
					quote = c
					i++
					continue
				}
				if c == '(' {
					depth++
				} else if c == ')' {
					if depth == 0 {
						out = append(out, cssFunctionToken{name: name, arg: s[open+1 : i]})
						i++
						break
					}
					depth--
				}
				i++
			}
			continue
		}
		if name == "" {
			i++
		}
	}
	return out
}

func (p *cssParser) handleImport(prelude string) {
	if p.ctx == nil || p.ctx.session == nil || p.ctx.basePath == "" {
		return
	}
	if p.ctx.depth >= maxCSSImportDepth {
		return
	}
	rest := strings.TrimSpace(prelude)
	if rest == "" {
		return
	}
	target := ""
	lower := strings.ToLower(rest)
	if strings.HasPrefix(lower, "url(") {
		end := -1
		var quote byte
		escaped := false
		for i := 4; i < len(rest); i++ {
			c := rest[i]
			if quote != 0 {
				if escaped {
					escaped = false
				} else if c == '\\' {
					escaped = true
				} else if c == quote {
					quote = 0
				}
				continue
			}
			if c == '\'' || c == '"' {
				quote = c
				continue
			}
			if c == ')' {
				end = i
				break
			}
		}
		if end < 0 {
			return
		}
		target = strings.TrimSpace(rest[4:end])
		target = strings.Trim(target, `"'`)
		rest = strings.TrimSpace(rest[end+1:])
	} else if rest[0] == '\'' || rest[0] == '"' {
		q := rest[0]
		end := strings.IndexByte(rest[1:], q)
		if end < 0 {
			return
		}
		target = rest[1 : 1+end]
		rest = strings.TrimSpace(rest[2+end:])
	} else {
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return
		}
		target = fields[0]
		rest = strings.TrimSpace(strings.TrimPrefix(rest, target))
	}
	if target == "" {
		return
	}
	// Ignore layer()/supports() qualifiers in the media tail.
	if rest != "" && !evalMediaQueryList(rest, p.viewportWidth()) {
		return
	}
	name, ok := resolveEPUBPath(p.ctx.basePath, target)
	if !ok {
		return
	}
	if p.ctx.stack != nil && p.ctx.stack[name] {
		return // import cycle
	}
	s := p.ctx.session
	if s == nil || s.epub == nil {
		return
	}
	if s.epub.MediaType(name) != "text/css" {
		return
	}
	data, media, err := s.epub.Resource(name)
	if err != nil || media != "text/css" {
		return
	}
	if p.ctx.stack == nil {
		p.ctx.stack = map[string]bool{}
	}
	p.ctx.stack[name] = true
	childCtx := *p.ctx
	childCtx.basePath = name
	childCtx.depth = p.ctx.depth + 1
	child := parseCSSWithContext(string(data), &childCtx)
	delete(p.ctx.stack, name)
	// Splice imported rules at the import's source position.
	base := p.sheet.nextOrder
	for _, r := range child.rules {
		if p.sheet.ruleCount() >= maxCSSRules {
			break
		}
		r.order += base
		p.sheet.rules = append(p.sheet.rules, r)
	}
	for _, r := range child.pseudoRules {
		if p.sheet.ruleCount() >= maxCSSRules {
			break
		}
		r.order += base
		p.sheet.pseudoRules = append(p.sheet.pseudoRules, r)
	}
	for _, ff := range child.fontFaces {
		if len(p.sheet.fontFaces) < maxFontFaces {
			p.sheet.fontFaces = append(p.sheet.fontFaces, ff)
		}
	}
	p.sheet.nextOrder += child.nextOrder
	p.sheet.index = nil
}

func findTopLevelByte(src string, start int, want byte) int {
	depth := 0
	var quote byte
	escaped := false
	for i := start; i < len(src); i++ {
		c := src[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		switch c {
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		default:
			if c == want && depth == 0 {
				return i
			}
		}
	}
	return -1
}

func findMatchingBrace(src string, open int) int {
	depth := 0
	var quote byte
	escaped := false
	for i := open; i < len(src); i++ {
		c := src[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		switch c {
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

// evalMediaQueryList evaluates a comma-separated media query list against
// the approximate reading viewport. Only screen/all and min/max-width are
// true; print and amazon device media types never match.
func evalMediaQueryList(q string, width float32) bool {
	q = strings.TrimSpace(q)
	if q == "" {
		return true
	}
	for _, part := range splitTopLevel(q, ',') {
		if evalMediaQuery(strings.TrimSpace(part), width) {
			return true
		}
	}
	return false
}

func splitMediaTokens(q string) []string {
	var out []string
	var b strings.Builder
	depth := 0
	var quote byte
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for i := 0; i < len(q); i++ {
		c := q[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			b.WriteByte(c)
		case '(':
			depth++
			b.WriteByte(c)
		case ')':
			if depth > 0 {
				depth--
			}
			b.WriteByte(c)
		default:
			if depth == 0 && isCSSSpace(c) {
				flush()
			} else {
				b.WriteByte(c)
			}
		}
	}
	flush()
	return out
}

func evalMediaQuery(query string, width float32) bool {
	if query == "" {
		return true
	}
	tokens := splitMediaTokens(query)
	if len(tokens) == 0 {
		return false
	}
	negate := false
	if strings.EqualFold(tokens[0], "not") {
		negate = true
		tokens = tokens[1:]
	} else if strings.EqualFold(tokens[0], "only") {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return false
	}
	result := true
	typeSeen := false
	// Handle "or" alternatives conservatively.
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		lower := strings.ToLower(tok)
		if lower == "and" {
			continue
		}
		if lower == "or" {
			return false
		}
		if strings.HasPrefix(lower, "(") && strings.HasSuffix(lower, ")") {
			if !evalMediaFeature(lower[1:len(lower)-1], width) {
				result = false
			}
			continue
		}
		if strings.ContainsAny(lower, "()") {
			// malformed or function-like token
			result = false
			continue
		}
		if typeSeen {
			result = false
			continue
		}
		typeSeen = true
		switch lower {
		case "all", "screen":
			// matches
		default:
			// print, speech, amzn-kf8, amzn-mobi, ...
			result = false
		}
	}
	if negate {
		return !result
	}
	return result
}

func evalMediaFeature(inner string, width float32) bool {
	inner = strings.ToLower(strings.TrimSpace(inner))
	if inner == "" {
		return false
	}
	if strings.HasPrefix(inner, "not ") {
		return !evalMediaFeature(strings.TrimSpace(strings.TrimPrefix(inner, "not ")), width)
	}
	// Range syntax (width >= 600px) is not needed for the conservative
	// reader viewport, only legacy colon features.
	colon := strings.IndexByte(inner, ':')
	if colon < 0 {
		return false
	}
	name := strings.TrimSpace(inner[:colon])
	val := strings.TrimSpace(inner[colon+1:])
	switch name {
	case "min-width", "device-width-min":
		px, ok := parseCSSSpacingPx(val)
		return ok && width >= px
	case "max-width":
		px, ok := parseCSSSpacingPx(val)
		return ok && width <= px
	case "width":
		px, ok := parseCSSSpacingPx(val)
		return ok && width == px
	}
	return false
}

// evalSupportsCondition evaluates @supports conservatively: only declarations
// whose property and value the native renderer understands are true.
func evalSupportsCondition(cond string) bool {
	cond = strings.TrimSpace(cond)
	if cond == "" {
		return false
	}
	if idx := findSupportsLogical(cond, "or"); idx >= 0 {
		return evalSupportsCondition(cond[:idx]) || evalSupportsCondition(cond[idx+2:])
	}
	if idx := findSupportsLogical(cond, "and"); idx >= 0 {
		return evalSupportsCondition(cond[:idx]) && evalSupportsCondition(cond[idx+3:])
	}
	lower := strings.ToLower(cond)
	if strings.HasPrefix(lower, "not ") || strings.HasPrefix(lower, "not(") {
		rest := strings.TrimSpace(cond[3:])
		return !evalSupportsCondition(rest)
	}
	if strings.HasPrefix(cond, "(") && strings.HasSuffix(cond, ")") && matchingOuterParens(cond) {
		inner := strings.TrimSpace(cond[1 : len(cond)-1])
		if strings.HasPrefix(strings.ToLower(inner), "selector(") || strings.HasPrefix(strings.ToLower(inner), "font-tech(") {
			return false
		}
		colon := topLevelIndex(inner, ':')
		if colon < 0 {
			return evalSupportsCondition(inner)
		}
		prop := strings.ToLower(strings.TrimSpace(inner[:colon]))
		val := strings.TrimSpace(inner[colon+1:])
		if !isKnownCSSProperty(prop) || val == "" {
			return false
		}
		var probe, parent cssStyle
		return applyCSSDeclaration(&probe, &parent, cssDecl{prop: prop, value: val})
	}
	return false
}

func matchingOuterParens(s string) bool {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if c == '(' {
			depth++
		} else if c == ')' {
			depth--
			if depth == 0 && i != len(s)-1 {
				return false
			}
		}
	}
	return depth == 0
}

func findSupportsLogical(cond, op string) int {
	depth := 0
	var quote byte
	lower := strings.ToLower(cond)
	for i := 0; i < len(cond); i++ {
		c := cond[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if c == '(' {
			depth++
			continue
		}
		if c == ')' {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 {
			continue
		}
		if strings.HasPrefix(lower[i:], op) {
			beforeOK := i == 0 || isCSSSpace(cond[i-1]) || cond[i-1] == ')'
			after := i + len(op)
			afterOK := after < len(cond) && (isCSSSpace(cond[after]) || cond[after] == '(')
			if beforeOK && afterOK {
				return i
			}
		}
	}
	return -1
}

// ensureIndex builds the rightmost-compound index of normal rules lazily.
func (s *cssSheet) ensureIndex() {
	if s.index != nil {
		return
	}
	idx := &cssRuleIndex{
		byID:    map[string][]int{},
		byClass: map[string][]int{},
		byTag:   map[string][]int{},
	}
	for i := range s.rules {
		r := &s.rules[i]
		if len(r.selector.compounds) == 0 {
			continue
		}
		right := r.selector.compounds[len(r.selector.compounds)-1]
		switch {
		case len(right.ids) > 0:
			idx.byID[right.ids[0]] = append(idx.byID[right.ids[0]], i)
		case len(right.classes) > 0:
			idx.byClass[right.classes[0]] = append(idx.byClass[right.classes[0]], i)
		case right.tag != "":
			idx.byTag[right.tag] = append(idx.byTag[right.tag], i)
		default:
			idx.universal = append(idx.universal, i)
		}
	}
	s.index = idx
}

// compute resolves the cascade for one element node. ancestors is retained
// for compatibility; sibling and ancestor combinator matching walks the DOM
// links on n directly.
func (s *cssSheet) compute(n *html.Node, ancestors []*html.Node, parent cssStyle) cssStyle {
	s.ensureIndex()
	st := cssStyle{
		align:              parent.align,
		indent:             parent.indent,
		hasIndent:          parent.hasIndent,
		bold:               parent.bold,
		hasBold:            parent.hasBold,
		italic:             parent.italic,
		hasItalic:          parent.hasItalic,
		fontScale:          parent.fontScale,
		hasFontScale:       parent.hasFontScale,
		fontPx:             parent.fontPx,
		hasFontPx:          parent.hasFontPx,
		fontFamily:         parent.fontFamily,
		resolvedFontFamily: parent.resolvedFontFamily,
		lineHeight:         parent.lineHeight,
		hasLineHeight:      parent.hasLineHeight,
		letterSpacing:      parent.letterSpacing,
		hasLetterSpacing:   parent.hasLetterSpacing,
		wordSpacing:        parent.wordSpacing,
		hasWordSpacing:     parent.hasWordSpacing,
		textTransform:      parent.textTransform,
		underline:          parent.underline,
		overline:           parent.overline,
		strikeThrough:      parent.strikeThrough,
		smallCaps:          parent.smallCaps,
		whiteSpace:         parent.whiteSpace,
		textAlignLast:      parent.textAlignLast,
		direction:          parent.direction,
		writingMode:        parent.writingMode,
		textCombine:        parent.textCombine,
		lang:               parent.lang,
		hyphens:            parent.hyphens,
		textColor:          parent.textColor,
		hasColor:           parent.hasColor,
		listStyleType:      parent.listStyleType,
		listStylePos:       parent.listStylePos,
		boxWidth:           combineContainerWidth(parent.boxWidth, parent.width),
		boxMaxWidth:        combineContainerWidth(parent.boxMaxWidth, parent.maxWidth),
		visibleHidden:      parent.visibleHidden,
	}
	st.hidden = st.visibleHidden
	if n.Type == html.ElementNode {
		switch n.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "figure", "figcaption", "pre", "table", "li":
			st.indent, st.hasIndent = 0, false
		}
		// HTML direction, language and legacy presentational hints sit below
		// author CSS and above inherited values.
		if dir := strings.ToLower(strings.TrimSpace(attrFold(n, "dir"))); dir != "" {
			switch dir {
			case "ltr", "rtl":
				st.direction = dir
			case "auto":
				if d := firstStrongDir(n); d != "" {
					st.direction = d
				}
			}
		}
		if lang := nodeLanguage(n); lang != "" {
			st.lang = lang
		}
		// Legacy presentational attributes sit below author CSS.
		if align := strings.ToLower(strings.TrimSpace(nodeAttr(n, "align"))); align != "" {
			switch align {
			case "left", "center", "right", "justify":
				st.align = align
			}
		}
		if n.Data == "img" || n.Data == "svg" {
			if w, ok := parseHTMLDimension(nodeAttr(n, "width")); ok {
				st.width = w
			}
			if h, ok := parseHTMLDimension(nodeAttr(n, "height")); ok {
				st.height = h
			}
		}
	}

	type matchedRule struct {
		spec  cssSpecificity
		order int
		rule  *cssRule
	}
	var candidates []int
	if n.Type == html.ElementNode && s.index != nil {
		// Pseudo-element rules never apply to the element itself; only gather
		// normal candidates from the index.
		idx := s.index
		if id := nodeAttr(n, "id"); id != "" {
			candidates = append(candidates, idx.byID[id]...)
		}
		if classAttr := nodeAttr(n, "class"); classAttr != "" {
			fields := strings.Fields(classAttr)
			if len(fields) == 1 {
				candidates = append(candidates, idx.byClass[fields[0]]...)
			} else {
				seen := make(map[string]bool, len(fields))
				for _, cls := range fields {
					if seen[cls] {
						continue
					}
					seen[cls] = true
					candidates = append(candidates, idx.byClass[cls]...)
				}
			}
		}
		tag := strings.ToLower(n.Data)
		candidates = append(candidates, idx.byTag[tag]...)
		candidates = append(candidates, idx.universal...)
	}
	var matches []matchedRule
	for _, ri := range candidates {
		r := &s.rules[ri]
		if matchSelector(r.selector, n, ancestors) {
			matches = append(matches, matchedRule{spec: r.selector.specificity, order: r.order, rule: r})
		}
	}
	for i := 1; i < len(matches); i++ {
		cur := matches[i]
		j := i - 1
		for j >= 0 && (matches[j].spec.compare(cur.spec) > 0 || (matches[j].spec.compare(cur.spec) == 0 && matches[j].order > cur.order)) {
			matches[j+1] = matches[j]
			j--
		}
		matches[j+1] = cur
	}
	for _, m := range matches {
		for _, d := range m.rule.decls {
			if !d.important {
				applyCSSDeclaration(&st, &parent, d)
			}
		}
	}

	// Inline style has higher priority than stylesheet selectors. Normal
	// inline declarations apply after normal stylesheet rules; important
	// stylesheet rules still beat normal inline ones.
	inlineDecls := parseCSSBlock(nodeAttr(n, "style"))
	for _, d := range inlineDecls {
		if !d.important {
			applyCSSDeclaration(&st, &parent, d)
		}
	}
	for _, m := range matches {
		for _, d := range m.rule.decls {
			if d.important {
				applyCSSDeclaration(&st, &parent, d)
			}
		}
	}
	for _, d := range inlineDecls {
		if d.important {
			applyCSSDeclaration(&st, &parent, d)
		}
	}
	st.hidden = st.displayNone || st.visibleHidden
	resolveLogicalStyle(&st)
	st.resolvedFontFamily = s.resolveFontFamily(st.fontFamily)
	return st
}

// resolveFontFamily maps a raw CSS font-family stack to the family the
// native UI should use, caching results per sheet.
func (s *cssSheet) resolveFontFamily(raw string) string {
	if s.session == nil {
		return raw
	}
	if raw == "" {
		return ""
	}
	if s.resolvedFamilies == nil {
		s.resolvedFamilies = map[string]string{}
	}
	if value, ok := s.resolvedFamilies[raw]; ok {
		return value
	}
	value := s.session.resolveFontStack(s, raw)
	s.resolvedFamilies[raw] = value
	return value
}

// computePseudo applies rules with the given pseudo-element to the element's
// computed style. Used by ::first-letter support in the native extractor.
func (s *cssSheet) computePseudo(n *html.Node, ancestors []*html.Node, parent cssStyle, pseudo string) cssStyle {
	base := s.compute(n, ancestors, parent)
	type matched struct {
		spec  cssSpecificity
		order int
		rule  *cssRule
	}
	var matches []matched
	for i := range s.pseudoRules {
		r := &s.pseudoRules[i]
		if r.selector.pseudoElement != pseudo {
			continue
		}
		if matchSelectorWithPseudo(r.selector, n, pseudo) {
			matches = append(matches, matched{spec: r.selector.specificity, order: r.order, rule: r})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		c := matches[i].spec.compare(matches[j].spec)
		if c != 0 {
			return c < 0
		}
		return matches[i].order < matches[j].order
	})
	for _, m := range matches {
		for _, d := range m.rule.decls {
			if !d.important {
				applyCSSDeclaration(&base, &parent, d)
			}
		}
	}
	for _, m := range matches {
		for _, d := range m.rule.decls {
			if d.important {
				applyCSSDeclaration(&base, &parent, d)
			}
		}
	}
	base.hidden = base.displayNone || base.visibleHidden
	resolveLogicalStyle(&base)
	base.resolvedFontFamily = s.resolveFontFamily(base.fontFamily)
	return base
}

// nodeLanguage returns the element's lang or xml:lang attribute.
func nodeLanguage(n *html.Node) string {
	if n == nil || n.Type != html.ElementNode {
		return ""
	}
	if v := strings.TrimSpace(attrFold(n, "lang")); v != "" {
		return v
	}
	return strings.TrimSpace(attrFold(n, "xml:lang"))
}

// firstStrongDir implements the HTML dir="auto" heuristic: the direction of
// the first strongly directional character in the element's text.
func firstStrongDir(root *html.Node) string {
	var walk func(*html.Node) string
	walk = func(n *html.Node) string {
		if n.Type == html.TextNode {
			for _, r := range n.Data {
				switch {
				case isRTLRune(r):
					return "rtl"
				case isLTRRune(r):
					return "ltr"
				}
			}
			return ""
		}
		if n.Type == html.ElementNode {
			switch strings.ToLower(n.Data) {
			case "script", "style", "noscript", "template":
				return ""
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if d := walk(c); d != "" {
				return d
			}
		}
		return ""
	}
	return walk(root)
}

func isRTLRune(r rune) bool {
	if (r >= 0x0590 && r <= 0x08FF) || (r >= 0xFB1D && r <= 0xFDFF) || (r >= 0xFE70 && r <= 0xFEFF) {
		return true
	}
	switch r {
	case 0x200F, 0x061C:
		return true
	}
	return false
}

func isLTRRune(r rune) bool {
	if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= 0x00C0 && r <= 0x058F && !isRTLRune(r) || r >= 0x0900 && r <= 0x1FFF || r >= 0x2C00 && r <= 0xA4CF || r >= 0xAC00 && r <= 0xD7AF || r >= 0x3040 && r <= 0x30FF || r >= 0x4E00 && r <= 0x9FFF || r >= 0xF900 && r <= 0xFAFF || r >= 0x200E {
		return true
	}
	return false
}

func extractCSSURLs(src string) []string {
	var out []string
	for i := 0; i+4 <= len(src); {
		if !((src[i]|0x20) == 'u' && (src[i+1]|0x20) == 'r' && (src[i+2]|0x20) == 'l' && src[i+3] == '(') {
			i++
			continue
		}
		start := i + 4
		if start > len(src) {
			break
		}
		end := strings.IndexByte(src[start:], ')')
		if end < 0 {
			break
		}
		u := strings.TrimSpace(src[start : start+end])
		u = strings.Trim(u, `"'`)
		if u != "" {
			out = append(out, u)
		}
		i = start + end + 1
	}
	return out
}
