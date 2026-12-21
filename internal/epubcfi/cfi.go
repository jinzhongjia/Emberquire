// Package epubcfi implements EPUB Canonical Fragment Identifiers 1.1:
// parsing, serialization, comparison, and mapping between CFI paths and
// x/net/html DOM trees.
package epubcfi

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// CFI is a parsed EPUB CFI point or simple range.
type CFI struct {
	Path  Path
	Range bool
	Start Path // range start local path (relative to Path)
	End   Path // range end local path (relative to Path)
}

// Path is a sequence of child steps followed optionally by an offset or an
// indirection (!).
type Path struct {
	Steps       []Step
	Offset      *Offset
	Indirection *Indirection
}

// Indirection is the part after '!': either a relative offset or another path
// in the referenced document.
type Indirection struct {
	Path   *Path
	Offset *Offset
}

// Step is one '/N' child selection with an optional assertion (normally an
// XML ID assertion for element steps).
type Step struct {
	Index     int
	Assertion *Assertion
}

// Assertion is the content of a bracketed [..] assertion. Text holds a single
// value for ID assertions or [pre, post] for text location assertions.
type Assertion struct {
	Text   []string
	Params []Param
}

// Param is one ';name=csv' assertion parameter.
type Param struct {
	Name   string
	Values []string
}

// Offset is a trailing location inside the final step: a character offset
// (:N), temporal offset (~seconds), or spatial offset (@x:y), optionally
// combined as ~t@x:y, with an optional trailing assertion.
type Offset struct {
	Char      *int
	Temporal  *float64
	Spatial   *Spatial
	Assertion *Assertion
}

// Spatial is a percentage spatial point (0..100 in both axes).
type Spatial struct {
	X, Y float64
}

func (s Spatial) String() string {
	return formatNumber(s.X) + ":" + formatNumber(s.Y)
}

func formatNumber(v float64) string {
	if v == 0 {
		return "0"
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// String renders the CFI in canonical form.
func (c *CFI) String() string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("epubcfi(")
	b.WriteString(c.Path.String())
	if c.Range {
		b.WriteByte(',')
		b.WriteString(c.Start.String())
		b.WriteByte(',')
		b.WriteString(c.End.String())
	}
	b.WriteByte(')')
	return b.String()
}

func (p Path) String() string {
	var b strings.Builder
	for _, step := range p.Steps {
		b.WriteByte('/')
		b.WriteString(strconv.Itoa(step.Index))
		if step.Assertion != nil {
			b.WriteByte('[')
			b.WriteString(step.Assertion.String())
			b.WriteByte(']')
		}
	}
	if p.Offset != nil && p.Indirection == nil {
		b.WriteString(p.Offset.String())
	}
	if p.Indirection != nil {
		b.WriteByte('!')
		if p.Indirection.Offset != nil {
			b.WriteString(p.Indirection.Offset.String())
		} else if p.Indirection.Path != nil {
			b.WriteString(p.Indirection.Path.String())
		}
	}
	return b.String()
}

func (o *Offset) String() string {
	if o == nil {
		return ""
	}
	var b strings.Builder
	if o.Char != nil {
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(*o.Char))
	} else {
		if o.Temporal != nil {
			b.WriteByte('~')
			b.WriteString(formatNumber(*o.Temporal))
		}
		if o.Spatial != nil {
			b.WriteByte('@')
			b.WriteString(o.Spatial.String())
		}
	}
	if o.Assertion != nil {
		b.WriteByte('[')
		b.WriteString(o.Assertion.String())
		b.WriteByte(']')
	}
	return b.String()
}

func (a *Assertion) String() string {
	if a == nil {
		return ""
	}
	var b strings.Builder
	if len(a.Text) == 1 {
		b.WriteString(escapeValue(a.Text[0]))
	} else if len(a.Text) >= 2 {
		b.WriteString(escapeValue(a.Text[0]))
		b.WriteByte(',')
		b.WriteString(escapeValue(a.Text[1]))
	}
	for _, param := range a.Params {
		b.WriteByte(';')
		b.WriteString(escapeValue(param.Name))
		b.WriteByte('=')
		for i, value := range param.Values {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(escapeValue(value))
		}
	}
	return b.String()
}

const specialChars = "^[](),;="

func escapeValue(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 && strings.ContainsRune(specialChars, r) {
			b.WriteByte('^')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// AssertionID returns the first assertion text value (an element ID for step
// assertions) or "".
func (a *Assertion) AssertionID() string {
	if a == nil || len(a.Text) == 0 {
		return ""
	}
	return a.Text[0]
}

// SideBias returns the value of the 's' parameter ("a" or "b"), if present.
func (a *Assertion) SideBias() string {
	if a == nil {
		return ""
	}
	for _, param := range a.Params {
		if param.Name == "s" && len(param.Values) > 0 {
			return param.Values[0]
		}
	}
	return ""
}

func (s Step) ID() string {
	if s.Assertion == nil {
		return ""
	}
	return s.Assertion.AssertionID()
}

// Clone returns a deep copy of the CFI.
func (c *CFI) Clone() *CFI {
	if c == nil {
		return nil
	}
	out := &CFI{Path: c.Path.Clone(), Range: c.Range, Start: c.Start.Clone(), End: c.End.Clone()}
	return out
}

func (p Path) Clone() Path {
	out := Path{Steps: make([]Step, len(p.Steps))}
	for i, step := range p.Steps {
		out.Steps[i] = step.clone()
	}
	if p.Offset != nil {
		out.Offset = p.Offset.clone()
	}
	if p.Indirection != nil {
		out.Indirection = &Indirection{}
		if p.Indirection.Path != nil {
			cp := p.Indirection.Path.Clone()
			out.Indirection.Path = &cp
		}
		if p.Indirection.Offset != nil {
			out.Indirection.Offset = p.Indirection.Offset.clone()
		}
	}
	return out
}

func (s Step) clone() Step {
	out := Step{Index: s.Index}
	if s.Assertion != nil {
		out.Assertion = s.Assertion.clone()
	}
	return out
}

func (a *Assertion) clone() *Assertion {
	out := &Assertion{Text: append([]string(nil), a.Text...), Params: make([]Param, len(a.Params))}
	for i, p := range a.Params {
		out.Params[i] = Param{Name: p.Name, Values: append([]string(nil), p.Values...)}
	}
	return out
}

func (o *Offset) clone() *Offset {
	if o == nil {
		return nil
	}
	out := &Offset{}
	if o.Char != nil {
		v := *o.Char
		out.Char = &v
	}
	if o.Temporal != nil {
		v := *o.Temporal
		out.Temporal = &v
	}
	if o.Spatial != nil {
		v := *o.Spatial
		out.Spatial = &v
	}
	if o.Assertion != nil {
		out.Assertion = o.Assertion.clone()
	}
	return out
}

// Parse parses an "epubcfi(...)" string, including simple ranges.
func Parse(input string) (*CFI, error) {
	if !strings.HasPrefix(input, "epubcfi(") || !strings.HasSuffix(input, ")") {
		return nil, parseErr(input, 0, "missing epubcfi(...) wrapper")
	}
	inner := input[len("epubcfi(") : len(input)-1]
	p := &parser{s: inner}
	if len(inner) == 0 {
		return nil, parseErr(inner, 0, "empty CFI")
	}
	path, err := p.parsePath(true)
	if err != nil {
		return nil, err
	}
	cfi := &CFI{Path: path}
	if p.peek() == ',' {
		p.pos++
		cfi.Range = true
		start, err := p.parseLocalPath()
		if err != nil {
			return nil, err
		}
		cfi.Start = start
		if p.peek() != ',' {
			return nil, parseErr(inner, p.pos, "expected ',' in range")
		}
		p.pos++
		end, err := p.parseLocalPath()
		if err != nil {
			return nil, err
		}
		if end.Empty() {
			return nil, parseErr(inner, p.pos, "empty range end")
		}
		cfi.End = end
	}
	if p.pos != len(p.s) {
		return nil, parseErr(inner, p.pos, "unexpected trailing characters")
	}
	return cfi, nil
}

// MustParse parses s and panics on error.
func MustParse(s string) *CFI {
	c, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return c
}

func (p Path) Empty() bool {
	return len(p.Steps) == 0 && p.Offset == nil && p.Indirection == nil
}

type parseError struct {
	input string
	pos   int
	msg   string
}

func (e *parseError) Error() string {
	return fmt.Sprintf("epubcfi: %s at offset %d in %q", e.msg, e.pos, e.input)
}

func parseErr(input string, pos int, msg string) error {
	return &parseError{input: input, pos: pos, msg: msg}
}

type parser struct {
	s   string
	pos int
}

func (p *parser) peek() byte {
	if p.pos >= len(p.s) {
		return 0
	}
	return p.s[p.pos]
}

func (p *parser) parsePath(requireStep bool) (Path, error) {
	var out Path
	for p.peek() == '/' {
		step, err := p.parseStep()
		if err != nil {
			return Path{}, err
		}
		out.Steps = append(out.Steps, step)
	}
	if p.peek() == '!' {
		p.pos++
		if p.peek() == ':' || p.peek() == '~' || p.peek() == '@' {
			off, err := p.parseOffset()
			if err != nil {
				return Path{}, err
			}
			out.Indirection = &Indirection{Offset: off}
			return out, nil
		}
		if p.peek() != '/' {
			return Path{}, parseErr(p.s, p.pos, "expected offset or path after '!'")
		}
		nested, err := p.parsePath(true)
		if err != nil {
			return Path{}, err
		}
		out.Indirection = &Indirection{Path: &nested}
		return out, nil
	}
	if p.peek() == ':' || p.peek() == '~' || p.peek() == '@' {
		off, err := p.parseOffset()
		if err != nil {
			return Path{}, err
		}
		out.Offset = off
	}
	if requireStep && len(out.Steps) == 0 {
		return Path{}, parseErr(p.s, p.pos, "path requires at least one step")
	}
	return out, nil
}

func (p *parser) parseLocalPath() (Path, error) {
	if p.peek() == ',' || p.peek() == 0 {
		return Path{}, nil
	}
	return p.parsePath(false)
}

func (p *parser) parseStep() (Step, error) {
	if p.peek() != '/' {
		return Step{}, parseErr(p.s, p.pos, "expected '/'")
	}
	p.pos++
	idx, err := p.parseInteger()
	if err != nil {
		return Step{}, err
	}
	step := Step{Index: idx}
	if p.peek() == '[' {
		a, err := p.parseAssertion()
		if err != nil {
			return Step{}, err
		}
		step.Assertion = a
	}
	return step, nil
}

func (p *parser) parseInteger() (int, error) {
	start := p.pos
	for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
		p.pos++
	}
	raw := p.s[start:p.pos]
	if raw == "" {
		return 0, parseErr(p.s, start, "expected integer")
	}
	if len(raw) > 1 && raw[0] == '0' {
		return 0, parseErr(p.s, start, "leading zeros are not allowed")
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, parseErr(p.s, start, "invalid integer")
	}
	return v, nil
}

func (p *parser) parseNumber() (float64, error) {
	start := p.pos
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if (c >= '0' && c <= '9') || c == '.' {
			p.pos++
			continue
		}
		break
	}
	raw := p.s[start:p.pos]
	if raw == "" {
		return 0, parseErr(p.s, start, "expected number")
	}
	dot := strings.IndexByte(raw, '.')
	intPart, fracPart := raw, ""
	if dot >= 0 {
		if strings.Count(raw, ".") != 1 {
			return 0, parseErr(p.s, start, "invalid number")
		}
		intPart, fracPart = raw[:dot], raw[dot+1:]
		if fracPart == "" || fracPart[len(fracPart)-1] == '0' {
			return 0, parseErr(p.s, start, "trailing zeros in number")
		}
	}
	if intPart == "" {
		return 0, parseErr(p.s, start, "number requires leading digit")
	}
	if len(intPart) > 1 && intPart[0] == '0' {
		return 0, parseErr(p.s, start, "leading zeros are not allowed")
	}
	for _, part := range []string{intPart, fracPart} {
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return 0, parseErr(p.s, start, "invalid number")
			}
		}
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, parseErr(p.s, start, "invalid number")
	}
	return v, nil
}

func (p *parser) parseOffset() (*Offset, error) {
	off := &Offset{}
	switch p.peek() {
	case ':':
		p.pos++
		v, err := p.parseInteger()
		if err != nil {
			return nil, err
		}
		off.Char = &v
	case '~':
		p.pos++
		v, err := p.parseNumber()
		if err != nil {
			return nil, err
		}
		off.Temporal = &v
		if p.peek() == '@' {
			sp, err := p.parseSpatial()
			if err != nil {
				return nil, err
			}
			off.Spatial = sp
		}
	case '@':
		sp, err := p.parseSpatial()
		if err != nil {
			return nil, err
		}
		off.Spatial = sp
	default:
		return nil, parseErr(p.s, p.pos, "expected offset")
	}
	if p.peek() == '[' {
		a, err := p.parseAssertion()
		if err != nil {
			return nil, err
		}
		off.Assertion = a
	}
	return off, nil
}

func (p *parser) parseSpatial() (*Spatial, error) {
	if p.peek() != '@' {
		return nil, parseErr(p.s, p.pos, "expected '@'")
	}
	p.pos++
	x, err := p.parseNumber()
	if err != nil {
		return nil, err
	}
	if p.peek() != ':' {
		return nil, parseErr(p.s, p.pos, "expected ':' in spatial offset")
	}
	p.pos++
	y, err := p.parseNumber()
	if err != nil {
		return nil, err
	}
	if x < 0 || x > 100 || y < 0 || y > 100 {
		return nil, parseErr(p.s, p.pos, "spatial offset out of 0..100")
	}
	return &Spatial{X: x, Y: y}, nil
}

func (p *parser) parseAssertion() (*Assertion, error) {
	if p.peek() != '[' {
		return nil, parseErr(p.s, p.pos, "expected '['")
	}
	start := p.pos
	p.pos++
	rawStart := p.pos
	escaped := false
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if escaped {
			escaped = false
			p.pos++
			continue
		}
		if c == '^' {
			escaped = true
			p.pos++
			continue
		}
		if c == ']' {
			raw := p.s[rawStart:p.pos]
			p.pos++
			return parseAssertionRaw(raw)
		}
		if c == '[' {
			return nil, parseErr(p.s, p.pos, "unescaped '[' in assertion")
		}
		if c == ';' || c == ',' || c == '=' {
			// valid delimiters, handled below
		}
		p.pos++
	}
	return nil, parseErr(p.s, start, "unterminated assertion")
}

func parseAssertionRaw(raw string) (*Assertion, error) {
	parts := splitUnescaped(raw, ';')
	textPart := parts[0]
	paramParts := parts[1:]
	if textPart == "" && len(paramParts) == 0 {
		return nil, parseErr(raw, 0, "empty assertion")
	}
	out := &Assertion{}
	if textPart != "" {
		fields := splitUnescaped(textPart, ',')
		if len(fields) > 2 {
			return nil, parseErr(raw, 0, "too many assertion text values")
		}
		for _, field := range fields {
			value, err := unescapeValue(field)
			if err != nil {
				return nil, err
			}
			out.Text = append(out.Text, value)
		}
	}
	for _, rawParam := range paramParts {
		eq := indexUnescaped(rawParam, '=')
		if eq < 0 {
			return nil, parseErr(rawParam, 0, "parameter missing '='")
		}
		name, err := unescapeValue(rawParam[:eq])
		if err != nil {
			return nil, err
		}
		if name == "" {
			return nil, parseErr(rawParam, 0, "empty parameter name")
		}
		param := Param{Name: name}
		values := splitUnescaped(rawParam[eq+1:], ',')
		for _, rv := range values {
			value, err := unescapeValue(rv)
			if err != nil {
				return nil, err
			}
			param.Values = append(param.Values, value)
		}
		if len(param.Values) == 0 {
			param.Values = []string{""}
		}
		out.Params = append(out.Params, param)
	}
	return out, nil
}

func splitUnescaped(raw string, sep byte) []string {
	var parts []string
	start := 0
	escaped := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '^' {
			escaped = true
			continue
		}
		if c == sep {
			parts = append(parts, raw[start:i])
			start = i + 1
		}
	}
	parts = append(parts, raw[start:])
	return parts
}

func indexUnescaped(raw string, sep byte) int {
	escaped := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '^' {
			escaped = true
			continue
		}
		if c == sep {
			return i
		}
	}
	return -1
}

func unescapeValue(raw string) (string, error) {
	var b strings.Builder
	escaped := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if escaped {
			if c >= 128 || !strings.ContainsRune(specialChars, rune(c)) {
				return "", parseErr(raw, i, "invalid escape sequence")
			}
			b.WriteByte(c)
			escaped = false
			continue
		}
		if c == '^' {
			escaped = true
			continue
		}
		if c < 128 && strings.ContainsRune(specialChars, rune(c)) {
			return "", parseErr(raw, i, "unescaped special character")
		}
		b.WriteByte(c)
	}
	if escaped {
		return "", parseErr(raw, len(raw), "trailing escape character")
	}
	return b.String(), nil
}

// StartLocation returns the point path at the start of a point or range CFI
// (for a range this is parent concatenated with the start subpath).
func (c *CFI) StartLocation() Path {
	if c == nil {
		return Path{}
	}
	if !c.Range {
		return c.Path.Clone()
	}
	return Concat(c.Path, c.Start)
}

// EndLocation returns the point path at the end of a range (or the point path
// for a non-range CFI).
func (c *CFI) EndLocation() Path {
	if c == nil {
		return Path{}
	}
	if !c.Range {
		return c.Path.Clone()
	}
	return Concat(c.Path, c.End)
}

// Concat appends a relative local path to the tail of parent.
func Concat(parent, local Path) Path {
	out := parent.Clone()
	if local.Empty() {
		return out
	}
	tail := &out
	for tail.Indirection != nil {
		if tail.Indirection.Path == nil {
			break
		}
		tail = tail.Indirection.Path
	}
	// If parent ended in an indirection with an offset, local cannot extend it.
	if tail.Indirection != nil && tail.Indirection.Offset != nil {
		return out
	}
	tail.Steps = append(tail.Steps, local.Steps...)
	if local.Offset != nil {
		tail.Offset = local.Offset.clone()
	}
	if local.Indirection != nil {
		tail.Indirection = &Indirection{}
		if local.Indirection.Path != nil {
			cp := local.Indirection.Path.Clone()
			tail.Indirection.Path = &cp
		}
		if local.Indirection.Offset != nil {
			tail.Indirection.Offset = local.Indirection.Offset.clone()
		}
	}
	return out
}

// Compare orders two CFIs according to the EPUB CFI sorting rules (assertions
// stripped, parent-prefix order, character offsets, steps, temporal/spatial
// offsets and indirection ranked in that order). Ranges compare start then end.
func Compare(a, b *CFI) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	if a.Range || b.Range {
		sa, sb := a.StartLocation(), b.StartLocation()
		if c := comparePath(sa, sb); c != 0 {
			return c
		}
		if a.Range && b.Range {
			return comparePath(a.EndLocation(), b.EndLocation())
		}
		if a.Range {
			return 1
		}
		return -1
	}
	return comparePath(a.Path, b.Path)
}

type tokenKind int

const (
	tokChar tokenKind = iota
	tokStep
	tokTemporal
	tokSpatial
	tokIndirect
)

type cmpToken struct {
	kind tokenKind
	val  float64
	val2 float64
}

func pathTokens(p Path) []cmpToken {
	var out []cmpToken
	var walk func(Path)
	walk = func(cur Path) {
		for _, step := range cur.Steps {
			out = append(out, cmpToken{kind: tokStep, val: float64(step.Index)})
		}
		if cur.Offset != nil {
			appendOffsetTokens(&out, cur.Offset)
		}
		if cur.Indirection != nil {
			out = append(out, cmpToken{kind: tokIndirect})
			if cur.Indirection.Offset != nil {
				appendOffsetTokens(&out, cur.Indirection.Offset)
			} else if cur.Indirection.Path != nil {
				walk(*cur.Indirection.Path)
			}
		}
	}
	walk(p)
	return out
}

func appendOffsetTokens(out *[]cmpToken, off *Offset) {
	if off == nil {
		return
	}
	if off.Char != nil {
		*out = append(*out, cmpToken{kind: tokChar, val: float64(*off.Char)})
	}
	if off.Temporal != nil {
		*out = append(*out, cmpToken{kind: tokTemporal, val: *off.Temporal})
	}
	if off.Spatial != nil {
		// y position is more important than x.
		*out = append(*out, cmpToken{kind: tokSpatial, val: off.Spatial.Y, val2: off.Spatial.X})
	}
}

func comparePath(a, b Path) int {
	ta, tb := pathTokens(a), pathTokens(b)
	n := len(ta)
	if len(tb) < n {
		n = len(tb)
	}
	for i := 0; i < n; i++ {
		if ta[i].kind != tb[i].kind {
			if ta[i].kind < tb[i].kind {
				return -1
			}
			return 1
		}
		if ta[i].val != tb[i].val {
			if ta[i].val < tb[i].val {
				return -1
			}
			return 1
		}
		if ta[i].val2 != tb[i].val2 {
			if ta[i].val2 < tb[i].val2 {
				return -1
			}
			return 1
		}
	}
	if len(ta) < len(tb) {
		return -1
	}
	if len(ta) > len(tb) {
		return 1
	}
	return 0
}

// UTF16Len returns the number of UTF-16 code units in s.
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// RuneIndexAtUTF16 converts a UTF-16 code unit offset in s to a rune offset.
// An offset in the middle of a surrogate pair maps to the rune containing it.
func RuneIndexAtUTF16(s string, u16 int) (int, bool) {
	if u16 < 0 {
		return 0, false
	}
	if u16 == 0 {
		return 0, true
	}
	units := 0
	runes := 0
	for _, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if u16 < units+w {
			return runes, true
		}
		if u16 == units+w {
			return runes + 1, true
		}
		units += w
		runes++
	}
	if u16 == units {
		return runes, true
	}
	return runes, false
}

// UTF16OffsetAtRune converts a rune offset in s to a UTF-16 code unit offset.
func UTF16OffsetAtRune(s string, runes int) int {
	if runes <= 0 {
		return 0
	}
	n := 0
	idx := 0
	for _, r := range s {
		if idx >= runes {
			return n
		}
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
		idx++
	}
	return n
}

// utf16Slice returns byte offsets for a UTF-16 code unit offset in s.
func byteOffsetAtUTF16(s string, u16 int) (int, bool) {
	if u16 < 0 {
		return 0, false
	}
	if u16 == 0 {
		return 0, true
	}
	units := 0
	for i, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if u16 < units+w {
			return i, true // middle of surrogate pair rounds to rune start
		}
		if u16 == units+w {
			return i + utf8.RuneLen(r), true
		}
		units += w
	}
	if u16 == units {
		return len(s), true
	}
	return len(s), false
}
