package render

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// cssSpecificity is the (a, b, c) selector specificity tuple: IDs, classes /
// attributes / pseudo-classes, and type selectors / pseudo-elements.
type cssSpecificity struct {
	a, b, c int
}

func (s cssSpecificity) compare(o cssSpecificity) int {
	if s.a != o.a {
		if s.a < o.a {
			return -1
		}
		return 1
	}
	if s.b != o.b {
		if s.b < o.b {
			return -1
		}
		return 1
	}
	if s.c != o.c {
		if s.c < o.c {
			return -1
		}
		return 1
	}
	return 0
}

func (s *cssSpecificity) add(o cssSpecificity) {
	s.a += o.a
	s.b += o.b
	s.c += o.c
}

type cssAttrSel struct {
	name            string
	namespace       string
	op              string // "", "=", "~=", "|=", "^=", "$=", "*="
	value           string
	caseInsensitive bool
}

type cssPseudoKind int

const (
	pseudoFirstChild cssPseudoKind = iota + 1
	pseudoLastChild
	pseudoOnlyChild
	pseudoNthChild
	pseudoNthLastChild
	pseudoNthOfType
	pseudoNthLastOfType
	pseudoNot
	pseudoRoot
	pseudoEmpty
	pseudoLang
)

type cssPseudo struct {
	kind cssPseudoKind
	a, b int
	not  []cssSelector
	lang string
}

type cssCompound struct {
	tag       string
	universal bool
	ids       []string
	classes   []string
	attrs     []cssAttrSel
	pseudos   []cssPseudo
}

type cssSelector struct {
	compounds     []cssCompound
	combinators   []byte // len == len(compounds)-1; ' ', '>', '+', '~'
	pseudoElement string // "", "first-letter", "first-line"
	specificity   cssSpecificity
}

func parseSelector(raw string) (cssSelector, bool) {
	return parseSelectorInternal(raw, true)
}

func parseSelectorList(raw string) ([]cssSelector, bool) {
	parts := splitTopLevel(raw, ',')
	if len(parts) == 0 {
		return nil, false
	}
	var out []cssSelector
	for _, part := range parts {
		within := strings.TrimSpace(part)
		if within == "" {
			return nil, false
		}
		sel, ok := parseSelector(within)
		if !ok {
			return nil, false
		}
		out = append(out, sel)
	}
	return out, true
}

func parseSelectorInternal(raw string, allowCombinators bool) (cssSelector, bool) {
	if len(raw) > maxSelectorBytes {
		return cssSelector{}, false
	}
	p := &cssSelParser{src: raw}
	p.skipSpace()
	var sel cssSelector
	compounds := 0
	for {
		comp, spec, ok := p.parseCompound()
		if !ok {
			return cssSelector{}, false
		}
		if p.pseudoElement != "" {
			sel.pseudoElement = p.pseudoElement
		}
		sel.compounds = append(sel.compounds, comp)
		sel.specificity.add(spec)
		compounds++
		if compounds > maxSelectorCompounds {
			return cssSelector{}, false
		}
		hadSpace := p.skipSpace()
		if p.eof() {
			break
		}
		if p.pseudoElement != "" {
			return cssSelector{}, false
		}
		if !allowCombinators {
			return cssSelector{}, false
		}
		var comb byte
		c := p.src[p.i]
		switch c {
		case '>', '+', '~':
			comb = c
			p.i++
			p.skipSpace()
		default:
			if !hadSpace {
				return cssSelector{}, false
			}
			comb = ' '
		}
		if p.eof() {
			return cssSelector{}, false
		}
		sel.combinators = append(sel.combinators, comb)
	}
	if len(sel.compounds) == 0 {
		return cssSelector{}, false
	}
	return sel, true
}

type cssSelParser struct {
	src           string
	i             int
	pseudoElement string
}

func (p *cssSelParser) eof() bool { return p.i >= len(p.src) }

func (p *cssSelParser) skipSpace() bool {
	start := p.i
	for !p.eof() && isCSSSpace(p.src[p.i]) {
		p.i++
	}
	return p.i > start
}

func (p *cssSelParser) parseCompound() (cssCompound, cssSpecificity, bool) {
	var comp cssCompound
	var spec cssSpecificity
	for !p.eof() {
		c := p.src[p.i]
		if isCSSSpace(c) || c == '>' || c == '+' || c == '~' || c == ',' {
			break
		}
		switch c {
		case '*':
			p.i++
			if !p.eof() && p.src[p.i] == '|' {
				// *|tag: namespace wildcard
				p.i++
				tag, ok := p.readIdent()
				if !ok {
					return comp, spec, false
				}
				if tag == "*" {
					comp.universal = true
				} else {
					comp.tag = strings.ToLower(tag)
					spec.c++
				}
				continue
			}
			comp.universal = true
		case '#':
			p.i++
			id, ok := p.readIdent()
			if !ok {
				return comp, spec, false
			}
			comp.ids = append(comp.ids, id)
			spec.a++
		case '.':
			p.i++
			cls, ok := p.readIdent()
			if !ok {
				return comp, spec, false
			}
			comp.classes = append(comp.classes, cls)
			spec.b++
		case '[':
			p.i++
			start := p.i
			// find the closing bracket outside quotes
			depth := 1
			var quote byte
			escaped := false
			for !p.eof() {
				ch := p.src[p.i]
				if quote != 0 {
					if escaped {
						escaped = false
					} else if ch == '\\' {
						escaped = true
					} else if ch == quote {
						quote = 0
					}
					p.i++
					continue
				}
				if ch == '\'' || ch == '"' {
					quote = ch
					p.i++
					continue
				}
				if ch == '[' {
					depth++
				} else if ch == ']' {
					depth--
					if depth == 0 {
						inner := p.src[start:p.i]
						p.i++
						attr, ok := parseAttrSelector(inner)
						if !ok {
							return comp, spec, false
						}
						comp.attrs = append(comp.attrs, attr)
						spec.b++
						goto next
					}
				}
				p.i++
			}
			return comp, spec, false
		case ':':
			p.i++
			double := false
			if !p.eof() && p.src[p.i] == ':' {
				double = true
				p.i++
			}
			name, ok := p.readIdent()
			if !ok {
				return comp, spec, false
			}
			lname := strings.ToLower(name)
			// Pseudo-element: ::first-letter / ::first-line, and the legacy
			// single-colon spelling.
			if double || lname == "first-letter" || lname == "first-line" {
				if lname != "first-letter" && lname != "first-line" {
					return comp, spec, false
				}
				if p.pseudoElement != "" {
					return comp, spec, false
				}
				// no arguments for pseudo-elements
				if !p.eof() && p.src[p.i] == '(' {
					return comp, spec, false
				}
				p.pseudoElement = lname
				spec.c++
				continue
			}
			inner := ""
			if !p.eof() && p.src[p.i] == '(' {
				start := p.i + 1
				depth := 1
				p.i++
				var quote byte
				escaped := false
				for !p.eof() && depth > 0 {
					ch := p.src[p.i]
					if quote != 0 {
						if escaped {
							escaped = false
						} else if ch == '\\' {
							escaped = true
						} else if ch == quote {
							quote = 0
						}
						p.i++
						continue
					}
					if ch == '\'' || ch == '"' {
						quote = ch
					} else if ch == '(' {
						depth++
					} else if ch == ')' {
						depth--
						if depth == 0 {
							inner = p.src[start:p.i]
							p.i++
							break
						}
					}
					p.i++
				}
				if depth != 0 {
					return comp, spec, false
				}
			}
			pseudo, pspec, ok := parsePseudoClass(lname, inner)
			if !ok {
				return comp, spec, false
			}
			comp.pseudos = append(comp.pseudos, pseudo)
			spec.add(pspec)
		default:
			start := p.i
			for !p.eof() {
				ch := p.src[p.i]
				if isCSSSpace(ch) || ch == '>' || ch == '+' || ch == '~' || ch == ',' ||
					ch == '.' || ch == '#' || ch == '[' || ch == ':' || ch == '*' {
					break
				}
				p.i++
			}
			if p.i == start {
				return comp, spec, false
			}
			rawTag := p.src[start:p.i]
			// Namespace prefix (epub|section or xhtml|p): match local name.
			if bar := strings.IndexByte(rawTag, '|'); bar >= 0 {
				local := rawTag[bar+1:]
				if local == "*" {
					comp.universal = true
					continue
				}
				if local == "" {
					return comp, spec, false
				}
				rawTag = local
			}
			comp.tag = strings.ToLower(unescapeCSSIdent(rawTag))
			spec.c++
		}
	next:
	}
	if comp.tag == "" && !comp.universal && len(comp.ids) == 0 && len(comp.classes) == 0 && len(comp.attrs) == 0 && len(comp.pseudos) == 0 {
		return comp, spec, false
	}
	if p.pseudoElement != "" && p.i < len(p.src) {
		ch := p.src[p.i]
		if !isCSSSpace(ch) && ch != '>' && ch != '+' && ch != '~' && ch != ',' {
			return comp, spec, false
		}
	}
	return comp, spec, true
}

func (p *cssSelParser) readIdent() (string, bool) {
	start := p.i
	for !p.eof() {
		c := p.src[p.i]
		if c == '\\' && p.i+1 < len(p.src) {
			p.i += 2
			continue
		}
		if isIdentChar(c) || c >= 0x80 {
			p.i++
			continue
		}
		break
	}
	if p.i == start {
		return "", false
	}
	return unescapeCSSIdent(p.src[start:p.i]), true
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
}

func unescapeCSSIdent(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(s[i])
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func parseAttrSelector(raw string) (cssAttrSel, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return cssAttrSel{}, false
	}
	op := ""
	opIdx := -1
	var quote byte
	escaped := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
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
		if c == '=' {
			opIdx = i
			if i > 0 {
				switch raw[i-1] {
				case '~', '|', '^', '$', '*':
					op = raw[i-1 : i+1]
					opIdx = i - 1
				default:
					op = "="
				}
			} else {
				op = "="
			}
			break
		}
	}
	var namePart, valuePart string
	if opIdx < 0 {
		namePart = strings.TrimSpace(raw)
	} else {
		namePart = strings.TrimSpace(raw[:opIdx])
		valuePart = strings.TrimSpace(raw[opIdx+len(op):])
	}
	if namePart == "" {
		return cssAttrSel{}, false
	}
	var sel cssAttrSel
	sel.op = op
	if pipe := strings.IndexByte(namePart, '|'); pipe >= 0 {
		sel.namespace = strings.TrimSpace(namePart[:pipe])
		namePart = strings.TrimSpace(namePart[pipe+1:])
	} else if colon := strings.IndexByte(namePart, ':'); colon >= 0 {
		sel.namespace = strings.TrimSpace(namePart[:colon])
		namePart = strings.TrimSpace(namePart[colon+1:])
	}
	if namePart == "" {
		return cssAttrSel{}, false
	}
	sel.name = strings.ToLower(namePart)
	sel.namespace = strings.ToLower(sel.namespace)
	if opIdx >= 0 {
		if valuePart == "" {
			return cssAttrSel{}, false
		}
		if valuePart[0] == '\'' || valuePart[0] == '"' {
			q := valuePart[0]
			end := -1
			escaped := false
			for i := 1; i < len(valuePart); i++ {
				if escaped {
					escaped = false
					continue
				}
				if valuePart[i] == '\\' {
					escaped = true
					continue
				}
				if valuePart[i] == q {
					end = i
					break
				}
			}
			if end < 0 {
				return cssAttrSel{}, false
			}
			sel.value = unescapeCSSString(valuePart[1:end])
			rest := strings.TrimSpace(valuePart[end+1:])
			if rest != "" {
				if !strings.EqualFold(rest, "i") && !strings.EqualFold(rest, "s") {
					return cssAttrSel{}, false
				}
				sel.caseInsensitive = strings.EqualFold(rest, "i")
			}
		} else {
			fields := strings.Fields(valuePart)
			if len(fields) == 0 || len(fields) > 2 {
				return cssAttrSel{}, false
			}
			sel.value = fields[0]
			if len(fields) == 2 {
				if !strings.EqualFold(fields[1], "i") && !strings.EqualFold(fields[1], "s") {
					return cssAttrSel{}, false
				}
				sel.caseInsensitive = strings.EqualFold(fields[1], "i")
			}
		}
	} else if valuePart != "" {
		return cssAttrSel{}, false
	}
	return sel, true
}

func unescapeCSSString(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(s[i])
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func parsePseudoClass(name, inner string) (cssPseudo, cssSpecificity, bool) {
	noArgs := strings.TrimSpace(inner) == ""
	switch name {
	case "first-child":
		if !noArgs {
			return cssPseudo{}, cssSpecificity{}, false
		}
		return cssPseudo{kind: pseudoFirstChild}, cssSpecificity{b: 1}, true
	case "last-child":
		if !noArgs {
			return cssPseudo{}, cssSpecificity{}, false
		}
		return cssPseudo{kind: pseudoLastChild}, cssSpecificity{b: 1}, true
	case "only-child":
		if !noArgs {
			return cssPseudo{}, cssSpecificity{}, false
		}
		return cssPseudo{kind: pseudoOnlyChild}, cssSpecificity{b: 1}, true
	case "root":
		if !noArgs {
			return cssPseudo{}, cssSpecificity{}, false
		}
		return cssPseudo{kind: pseudoRoot}, cssSpecificity{b: 1}, true
	case "empty":
		if !noArgs {
			return cssPseudo{}, cssSpecificity{}, false
		}
		return cssPseudo{kind: pseudoEmpty}, cssSpecificity{b: 1}, true
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
		if noArgs {
			return cssPseudo{}, cssSpecificity{}, false
		}
		a, b, ok := parseAnPlusB(inner)
		if !ok {
			return cssPseudo{}, cssSpecificity{}, false
		}
		kind := pseudoNthChild
		switch name {
		case "nth-last-child":
			kind = pseudoNthLastChild
		case "nth-of-type":
			kind = pseudoNthOfType
		case "nth-last-of-type":
			kind = pseudoNthLastOfType
		}
		return cssPseudo{kind: kind, a: a, b: b}, cssSpecificity{b: 1}, true
	case "not":
		if noArgs {
			return cssPseudo{}, cssSpecificity{}, false
		}
		parts := splitTopLevel(inner, ',')
		if len(parts) == 0 {
			return cssPseudo{}, cssSpecificity{}, false
		}
		ps := cssPseudo{kind: pseudoNot}
		var maxSpec cssSpecificity
		for _, part := range parts {
			within := strings.TrimSpace(part)
			if within == "" {
				return cssPseudo{}, cssSpecificity{}, false
			}
			sel, ok := parseSelectorInternal(within, false)
			if !ok || sel.pseudoElement != "" || len(sel.combinators) != 0 {
				return cssPseudo{}, cssSpecificity{}, false
			}
			ps.not = append(ps.not, sel)
			if sel.specificity.compare(maxSpec) > 0 {
				maxSpec = sel.specificity
			}
		}
		return ps, maxSpec, true
	case "lang":
		if noArgs {
			return cssPseudo{}, cssSpecificity{}, false
		}
		lang := strings.TrimSpace(inner)
		if len(lang) >= 2 && (lang[0] == '\'' || lang[0] == '"') && lang[len(lang)-1] == lang[0] {
			lang = unescapeCSSString(lang[1 : len(lang)-1])
		}
		lang = strings.ToLower(strings.TrimSpace(lang))
		if lang == "" {
			return cssPseudo{}, cssSpecificity{}, false
		}
		return cssPseudo{kind: pseudoLang, lang: lang}, cssSpecificity{b: 1}, true
	}
	return cssPseudo{}, cssSpecificity{}, false
}

func parseAnPlusB(raw string) (int, int, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.Join(strings.Fields(s), "")
	if s == "" {
		return 0, 0, false
	}
	switch s {
	case "odd":
		return 2, 1, true
	case "even":
		return 2, 0, true
	}
	if idx := strings.IndexByte(s, 'n'); idx >= 0 {
		before := s[:idx]
		after := s[idx+1:]
		var a int
		switch before {
		case "", "+":
			a = 1
		case "-":
			a = -1
		default:
			v, err := strconv.Atoi(before)
			if err != nil {
				return 0, 0, false
			}
			a = v
		}
		b := 0
		if after != "" {
			v, err := strconv.Atoi(after)
			if err != nil {
				return 0, 0, false
			}
			b = v
		}
		return a, b, true
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, 0, false
	}
	return 0, v, true
}

func matchCompound(comp cssCompound, n *html.Node) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	if comp.tag != "" && !strings.EqualFold(n.Data, comp.tag) {
		return false
	}
	for _, id := range comp.ids {
		if attrFold(n, "id") != id {
			return false
		}
	}
	for _, class := range comp.classes {
		if !hasClass(n, class) {
			return false
		}
	}
	for _, attr := range comp.attrs {
		if !matchAttr(n, attr) {
			return false
		}
	}
	for _, pseudo := range comp.pseudos {
		if !matchPseudo(pseudo, n) {
			return false
		}
	}
	return true
}

func matchAttrNodeName(a html.Attribute, sel cssAttrSel) bool {
	key := strings.ToLower(a.Key)
	ns := strings.ToLower(a.Namespace)
	switch sel.namespace {
	case "":
		// Unnamespaced selector only matches an attribute without a namespace.
		if ns != "" {
			return false
		}
		return key == sel.name
	case "*":
		if key == sel.name {
			return true
		}
		if colon := strings.IndexByte(key, ':'); colon >= 0 {
			return key[colon+1:] == sel.name
		}
		return false
	default:
		if ns == sel.namespace && key == sel.name {
			return true
		}
		return key == sel.namespace+":"+sel.name
	}
}

func matchAttr(n *html.Node, sel cssAttrSel) bool {
	for _, a := range n.Attr {
		if !matchAttrNodeName(a, sel) {
			continue
		}
		if sel.op == "" {
			return true
		}
		got := a.Val
		want := sel.value
		if sel.caseInsensitive {
			got = strings.ToLower(got)
			want = strings.ToLower(want)
		}
		switch sel.op {
		case "=":
			if got == want {
				return true
			}
		case "~=":
			if want == "" {
				continue
			}
			for _, tok := range strings.Fields(got) {
				if tok == want {
					return true
				}
			}
		case "|=":
			if got == want || strings.HasPrefix(got, want+"-") {
				return true
			}
		case "^=":
			if want != "" && strings.HasPrefix(got, want) {
				return true
			}
		case "$=":
			if want != "" && strings.HasSuffix(got, want) {
				return true
			}
		case "*=":
			if want != "" && strings.Contains(got, want) {
				return true
			}
		}
	}
	return false
}

func elementSiblings(n *html.Node) (before, after, total int) {
	if n == nil || n.Parent == nil {
		return 0, 0, 1
	}
	for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		total++
		if c == n {
			continue
		}
		if nodeBefore(c, n) {
			before++
		} else {
			after++
		}
	}
	return before, after, total
}

func nodeBefore(a, b *html.Node) bool {
	for c := b.PrevSibling; c != nil; c = c.PrevSibling {
		if c == a {
			return true
		}
	}
	return false
}

func typeSiblings(n *html.Node) (before, after, total int) {
	if n == nil || n.Parent == nil {
		return 0, 0, 1
	}
	for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || !strings.EqualFold(c.Data, n.Data) {
			continue
		}
		total++
		if c == n {
			continue
		}
		if nodeBefore(c, n) {
			before++
		} else {
			after++
		}
	}
	return before, after, total
}

func anPlusBMatches(a, b, idx int) bool {
	if a == 0 {
		return idx == b
	}
	diff := idx - b
	if diff%a != 0 {
		return false
	}
	k := diff / a
	return k >= 0
}

func matchPseudo(p cssPseudo, n *html.Node) bool {
	switch p.kind {
	case pseudoFirstChild:
		before, _, _ := elementSiblings(n)
		return before == 0
	case pseudoLastChild:
		_, after, _ := elementSiblings(n)
		return after == 0
	case pseudoOnlyChild:
		before, after, _ := elementSiblings(n)
		return before == 0 && after == 0
	case pseudoNthChild:
		before, _, _ := elementSiblings(n)
		return anPlusBMatches(p.a, p.b, before+1)
	case pseudoNthLastChild:
		_, after, _ := elementSiblings(n)
		return anPlusBMatches(p.a, p.b, after+1)
	case pseudoNthOfType:
		before, _, _ := typeSiblings(n)
		return anPlusBMatches(p.a, p.b, before+1)
	case pseudoNthLastOfType:
		_, after, _ := typeSiblings(n)
		return anPlusBMatches(p.a, p.b, after+1)
	case pseudoNot:
		for _, sel := range p.not {
			if matchSelector(sel, n, nil) {
				return false
			}
		}
		return true
	case pseudoRoot:
		return parentElement(n) == nil
	case pseudoEmpty:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				return false
			}
			if c.Type == html.TextNode && c.Data != "" {
				return false
			}
		}
		return true
	case pseudoLang:
		lang := closestLang(n)
		if lang == "" {
			return false
		}
		return lang == p.lang || strings.HasPrefix(lang, p.lang+"-")
	}
	return false
}

func closestLang(n *html.Node) string {
	for cur := n; cur != nil; cur = cur.Parent {
		if cur.Type != html.ElementNode {
			continue
		}
		if v := strings.ToLower(strings.TrimSpace(attrFoldParts(cur, "xml:lang"))); v != "" {
			return v
		}
		if v := strings.ToLower(strings.TrimSpace(attrFold(cur, "lang"))); v != "" {
			return v
		}
	}
	return ""
}

func parentElement(n *html.Node) *html.Node {
	if n == nil {
		return nil
	}
	p := n.Parent
	for p != nil && p.Type != html.ElementNode {
		p = p.Parent
	}
	return p
}

func prevElementSibling(n *html.Node) *html.Node {
	if n == nil {
		return nil
	}
	for s := n.PrevSibling; s != nil; s = s.PrevSibling {
		if s.Type == html.ElementNode {
			return s
		}
	}
	return nil
}

// matchSelector reports whether sel matches n. Rules with a pseudo-element
// (::first-letter / ::first-line) never match the element itself.
func matchSelector(sel cssSelector, n *html.Node, ancestors []*html.Node) bool {
	if sel.pseudoElement != "" {
		return false
	}
	return matchSelectorCompounds(sel, len(sel.compounds)-1, n)
}

func matchSelectorWithPseudo(sel cssSelector, n *html.Node, pseudo string) bool {
	if sel.pseudoElement != pseudo {
		return false
	}
	return matchSelectorCompounds(sel, len(sel.compounds)-1, n)
}

func matchSelectorCompounds(sel cssSelector, idx int, n *html.Node) bool {
	if idx < 0 || n == nil || n.Type != html.ElementNode {
		return false
	}
	if !matchCompound(sel.compounds[idx], n) {
		return false
	}
	if idx == 0 {
		return true
	}
	switch sel.combinators[idx-1] {
	case '>':
		return matchSelectorCompounds(sel, idx-1, parentElement(n))
	case ' ':
		for p := parentElement(n); p != nil; p = parentElement(p) {
			if matchSelectorCompounds(sel, idx-1, p) {
				return true
			}
		}
	case '+':
		return matchSelectorCompounds(sel, idx-1, prevElementSibling(n))
	case '~':
		for s := prevElementSibling(n); s != nil; s = prevElementSibling(s) {
			if matchSelectorCompounds(sel, idx-1, s) {
				return true
			}
		}
	}
	return false
}
