package epubcfi

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// PackageRef is one itemref within the OPF spine.
type PackageRef struct {
	Step  int
	ID    string
	IDRef string
}

// Package holds the CFI-relevant structure of an OPF package document:
// the child step of <spine> and each <itemref> within it.
type Package struct {
	SpineStep int
	Refs      []PackageRef
}

type xmlFrame struct {
	name  string
	count int
}

// ParsePackageXML parses an OPF package document far enough to compute CFI
// package paths (element step positions are counted per XML element children;
// comments and character data are ignored).
func ParsePackageXML(data []byte) (*Package, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	var stack []*xmlFrame
	var pkg *Package
	rootSeen := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse OPF package: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := t.Name.Local
			ordinal := 1
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.count++
				ordinal = parent.count
				if len(stack) == 1 && local == "spine" && pkg != nil {
					pkg.SpineStep = ordinal * 2
				}
				if len(stack) == 2 && stack[0].name == "package" && stack[1].name == "spine" && local == "itemref" && pkg != nil {
					var id, idref string
					for _, attr := range t.Attr {
						switch attr.Name.Local {
						case "id":
							id = attr.Value
						case "idref":
							idref = attr.Value
						}
					}
					pkg.Refs = append(pkg.Refs, PackageRef{Step: ordinal * 2, ID: id, IDRef: idref})
				}
			} else {
				if !rootSeen && local == "package" {
					rootSeen = true
					pkg = &Package{}
				} else {
					return nil, fmt.Errorf("expected package root, got %q", local)
				}
			}
			stack = append(stack, &xmlFrame{name: local})
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if pkg == nil {
		return nil, fmt.Errorf("missing package element")
	}
	if pkg.SpineStep <= 0 {
		return nil, fmt.Errorf("missing spine element")
	}
	if len(pkg.Refs) == 0 {
		return nil, fmt.Errorf("spine has no itemref")
	}
	return pkg, nil
}

// SpinePath returns the package-side path (/<spine>/<itemref>) for spine
// index, including an ID assertion when the itemref has an id.
func (p *Package) SpinePath(index int) (Path, error) {
	if p == nil || index < 0 || index >= len(p.Refs) {
		return Path{}, fmt.Errorf("spine index %d out of range", index)
	}
	ref := p.Refs[index]
	steps := []Step{{Index: p.SpineStep}}
	item := Step{Index: ref.Step}
	if ref.ID != "" {
		item.Assertion = &Assertion{Text: []string{ref.ID}}
	}
	steps = append(steps, item)
	return Path{Steps: steps}, nil
}

// SpinePrefix constructs a package path from explicit step values.
func SpinePrefix(spineStep, itemStep int, itemID string) Path {
	steps := []Step{{Index: spineStep}}
	item := Step{Index: itemStep}
	if itemID != "" {
		item.Assertion = &Assertion{Text: []string{itemID}}
	}
	steps = append(steps, item)
	return Path{Steps: steps}
}

// Fragment combines a package spine prefix with an optional content path.
func Fragment(prefix Path, content *Path) *CFI {
	p := prefix.Clone()
	if content != nil {
		c := content.Clone()
		p.Indirection = &Indirection{Path: &c}
	}
	return &CFI{Path: p}
}

func rootElement(doc *html.Node) *html.Node {
	if doc == nil {
		return nil
	}
	if doc.Type == html.ElementNode {
		return doc
	}
	for n := doc.FirstChild; n != nil; n = n.NextSibling {
		if found := rootElement(n); found != nil {
			return found
		}
	}
	return nil
}

func elementChildren(parent *html.Node) []*html.Node {
	if parent == nil {
		return nil
	}
	var out []*html.Node
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			out = append(out, c)
		}
	}
	return out
}

func elementIndexIn(parent, child *html.Node) int {
	idx := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			idx++
			if c == child {
				return idx
			}
		}
	}
	return 0
}

func nodeID(n *html.Node) string {
	if n == nil || n.Type != html.ElementNode {
		return ""
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, "id") || strings.EqualFold(a.Key, "xml:id") {
			return a.Val
		}
	}
	return ""
}

func stepForElement(parent, child *html.Node) Step {
	idx := elementIndexIn(parent, child)
	step := Step{Index: idx * 2}
	if id := nodeID(child); id != "" {
		step.Assertion = &Assertion{Text: []string{id}}
	}
	return step
}

func isAncestor(parent, node *html.Node) bool {
	if parent == nil || node == nil {
		return false
	}
	for n := node; n != nil; n = n.Parent {
		if n == parent {
			return true
		}
	}
	return false
}

func elementPath(doc, target *html.Node) (Path, error) {
	root := rootElement(doc)
	if root == nil {
		return Path{}, fmt.Errorf("document has no root element")
	}
	if target == nil || !isAncestor(root, target) {
		return Path{}, fmt.Errorf("node is not in document")
	}
	var rev []Step
	for n := target; n != nil && n != root; n = n.Parent {
		parent := n.Parent
		if parent == nil || parent.Type == html.DocumentNode {
			return Path{}, fmt.Errorf("node is outside root element")
		}
		step := stepForElement(parent, n)
		if step.Index <= 0 {
			return Path{}, fmt.Errorf("failed to index element")
		}
		rev = append(rev, step)
	}
	out := Path{Steps: make([]Step, len(rev))}
	for i := range rev {
		out.Steps[i] = rev[len(rev)-1-i]
	}
	return out, nil
}

type textSpan struct {
	node       *html.Node
	text       string
	utf16Start int
}

type textChunk struct {
	step  int
	text  string
	spans []textSpan
}

// textChunks lists the odd text chunks of parent (n+1 chunks for n element
// children) and their constituent text nodes, concatenating adjacent text
// nodes while ignoring comments and other non text/element nodes.
func textChunks(parent *html.Node) []textChunk {
	if parent == nil {
		return nil
	}
	// Count element children first.
	elems := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			elems++
		}
	}
	chunks := make([]textChunk, elems+1)
	for i := range chunks {
		chunks[i].step = 2*i + 1
	}
	cur := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.ElementNode:
			cur++
		case html.TextNode:
			if cur >= len(chunks) {
				cur = len(chunks) - 1
			}
			ch := &chunks[cur]
			start := UTF16Len(ch.text)
			ch.spans = append(ch.spans, textSpan{node: c, text: c.Data, utf16Start: start})
			ch.text += c.Data
		}
	}
	return chunks
}

// NodePath builds a content-document-relative Path pointing at target. For a
// text node offset is a UTF-16 offset within that node; for an element node
// offset is an optional character offset applied to that element (e.g. img
// alt text), zero meaning no offset.
func NodePath(doc, target *html.Node, offset int) (Path, error) {
	if target == nil {
		return Path{}, fmt.Errorf("nil target node")
	}
	if offset < 0 {
		return Path{}, fmt.Errorf("negative character offset")
	}
	switch target.Type {
	case html.ElementNode:
		p, err := elementPath(doc, target)
		if err != nil {
			return Path{}, err
		}
		if offset > 0 {
			v := offset
			p.Offset = &Offset{Char: &v}
		}
		return p, nil
	case html.TextNode:
		if target.Parent == nil {
			return Path{}, fmt.Errorf("text node has no parent")
		}
		parentPath, err := elementPath(doc, target.Parent)
		if err != nil {
			return Path{}, err
		}
		chunks := textChunks(target.Parent)
		found := false
		for _, ch := range chunks {
			for _, sp := range ch.spans {
				if sp.node != target {
					continue
				}
				if offset > UTF16Len(sp.text) {
					return Path{}, fmt.Errorf("character offset exceeds text length")
				}
				found = true
				parentPath.Steps = append(parentPath.Steps, Step{Index: ch.step})
				v := sp.utf16Start + offset
				parentPath.Offset = &Offset{Char: &v}
				return parentPath, nil
			}
		}
		if !found {
			return Path{}, fmt.Errorf("text node not found in parent")
		}
	}
	return Path{}, fmt.Errorf("unsupported target node type %d", target.Type)
}

// Location is the result of resolving a CFI content path in a DOM document.
type Location struct {
	Node        *html.Node // element or text node
	Offset      int        // UTF-16 offset within Node for text targets; element offset otherwise
	Text        string     // full text chunk when IsText
	ChunkOffset int        // UTF-16 offset within the text chunk
	IsText      bool
	Virtual     bool
	Temporal    *float64
	Spatial     *Spatial
}

func copyOffset(o *Offset) *Offset {
	if o == nil {
		return nil
	}
	return o.clone()
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// ResolvePoint resolves a content-document-relative path into a DOM node and
// offset. It returns the corrected path (using ID assertions to relocate
// elements after document edits) and an error if the target cannot be found.
func ResolvePoint(doc *html.Node, path Path) (Location, Path, error) {
	root := rootElement(doc)
	if root == nil {
		return Location{}, Path{}, fmt.Errorf("document has no root element")
	}
	if path.Indirection != nil {
		return Location{}, Path{}, fmt.Errorf("content path cannot contain indirection")
	}
	cur := root
	corrected := Path{}
	isText := false
	var chunk *textChunk
	for i, step := range path.Steps {
		if step.Index < 0 {
			return Location{}, Path{}, fmt.Errorf("negative step index")
		}
		if isText {
			return Location{}, Path{}, fmt.Errorf("steps after text chunk")
		}
		if step.Index%2 == 0 {
			if step.Index == 0 {
				corrected.Steps = append(corrected.Steps, step.clone())
				if i != len(path.Steps)-1 {
					return Location{}, Path{}, fmt.Errorf("cannot descend from virtual step 0")
				}
				return Location{Node: cur, Virtual: true}, corrected, nil
			}
			elems := elementChildren(cur)
			lastEven := len(elems) * 2
			if step.Index == lastEven+2 {
				corrected.Steps = append(corrected.Steps, step.clone())
				if i != len(path.Steps)-1 {
					return Location{}, Path{}, fmt.Errorf("cannot descend from virtual final step")
				}
				return Location{Node: cur, Virtual: true}, corrected, nil
			}
			var candidate *html.Node
			if n := step.Index / 2; n >= 1 && n <= len(elems) {
				candidate = elems[n-1]
			}
			wantID := step.ID()
			if wantID != "" {
				if candidate != nil && nodeID(candidate) == wantID {
					cur = candidate
					corrected.Steps = append(corrected.Steps, step.clone())
					continue
				}
				found := findElementByID(root, wantID)
				if found == nil {
					return Location{}, Path{}, fmt.Errorf("ID assertion %q not found", wantID)
				}
				cur = found
				fp, err := elementPath(doc, found)
				if err != nil {
					return Location{}, Path{}, err
				}
				corrected = fp
				continue
			}
			if candidate == nil {
				return Location{}, Path{}, fmt.Errorf("element step /%d out of range", step.Index)
			}
			cur = candidate
			corrected.Steps = append(corrected.Steps, step.clone())
			continue
		}
		chunks := textChunks(cur)
		chunkIdx := (step.Index - 1) / 2
		if chunkIdx < 0 || chunkIdx >= len(chunks) {
			return Location{}, Path{}, fmt.Errorf("text step /%d out of range", step.Index)
		}
		ch := chunks[chunkIdx]
		chunk = &ch
		isText = true
		corrected.Steps = append(corrected.Steps, step.clone())
	}

	off := path.Offset
	if isText && chunk == nil {
		return Location{}, Path{}, fmt.Errorf("missing text chunk")
	}
	if isText {
		charOffset := 0
		if off != nil {
			if off.Char == nil || off.Temporal != nil || off.Spatial != nil {
				return Location{}, Path{}, fmt.Errorf("text step requires character offset")
			}
			charOffset = *off.Char
		}
		if charOffset < 0 || charOffset > UTF16Len(chunk.text) {
			return Location{}, Path{}, fmt.Errorf("character offset out of range")
		}
		if off != nil && off.Assertion != nil && len(off.Assertion.Text) > 0 {
			pre := off.Assertion.Text[0]
			post := ""
			if len(off.Assertion.Text) > 1 {
				post = off.Assertion.Text[1]
			}
			if !textAssertionMatches(chunk.text, charOffset, pre, post) {
				if adjusted, ok := findTextAssertion(chunk.text, pre, post); ok {
					charOffset = adjusted
					corrected.Offset = &Offset{Char: &charOffset, Assertion: off.Assertion.clone()}
				} else {
					return Location{}, Path{}, fmt.Errorf("text location assertion mismatch")
				}
			} else {
				cp := copyOffset(off)
				cp.Char = &charOffset
				corrected.Offset = cp
			}
		} else if off != nil {
			cp := copyOffset(off)
			cp.Char = &charOffset
			corrected.Offset = cp
		} else {
			v := charOffset
			corrected.Offset = &Offset{Char: &v}
		}
		node, local := textNodeAtChunkOffset(*chunk, charOffset)
		if node == nil {
			return Location{}, Path{}, fmt.Errorf("character offset out of range")
		}
		return Location{Node: node, Offset: local, Text: chunk.text, ChunkOffset: charOffset, IsText: true}, corrected, nil
	}

	loc := Location{Node: cur}
	if off != nil {
		if off.Char != nil {
			if cur.Type == html.ElementNode && strings.EqualFold(cur.Data, "img") {
				alt := ""
				for _, a := range cur.Attr {
					if strings.EqualFold(a.Key, "alt") {
						alt = a.Val
						break
					}
				}
				if *off.Char > UTF16Len(alt) {
					return Location{}, Path{}, fmt.Errorf("img alt offset out of range")
				}
			}
			loc.Offset = *off.Char
		}
		if off.Temporal != nil {
			v := *off.Temporal
			loc.Temporal = &v
		}
		if off.Spatial != nil {
			v := *off.Spatial
			loc.Spatial = &v
		}
		corrected.Offset = copyOffset(off)
	}
	return loc, corrected, nil
}

func textNodeAtChunkOffset(ch textChunk, offset int) (*html.Node, int) {
	if len(ch.spans) == 0 {
		return nil, 0
	}
	for i, sp := range ch.spans {
		start := sp.utf16Start
		end := start + UTF16Len(sp.text)
		if offset < end || (offset == end && i == len(ch.spans)-1) {
			local := offset - start
			if local < 0 {
				local = 0
			}
			if local > UTF16Len(sp.text) {
				local = UTF16Len(sp.text)
			}
			return sp.node, local
		}
	}
	last := ch.spans[len(ch.spans)-1]
	return last.node, UTF16Len(last.text)
}

func findElementByID(root *html.Node, id string) *html.Node {
	if root == nil || id == "" {
		return nil
	}
	if root.Type == html.ElementNode && nodeID(root) == id {
		return root
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if found := findElementByID(c, id); found != nil {
			return found
		}
	}
	return nil
}

func textAssertionMatches(text string, charOffset int, pre, post string) bool {
	bo, ok := byteOffsetAtUTF16(text, charOffset)
	if !ok {
		return false
	}
	if pre != "" {
		if !strings.HasSuffix(collapseSpace(text[:bo]), collapseSpace(pre)) {
			return false
		}
	}
	if post != "" {
		if !strings.HasPrefix(collapseSpace(text[bo:]), collapseSpace(post)) {
			return false
		}
	}
	return true
}

func findTextAssertion(text, pre, post string) (int, bool) {
	needle := pre + post
	if needle == "" {
		return 0, true
	}
	idx := strings.Index(text, needle)
	if idx < 0 {
		return 0, false
	}
	prefix := text[:idx+len(pre)]
	return UTF16Len(prefix), true
}

// NodePathForRow is a helper used by tests/tools to get element path of n in
// doc. It is the same as NodePath(doc, n, 0).
func NodePathForElement(doc, n *html.Node) (Path, error) {
	return NodePath(doc, n, 0)
}

func utf16RuneLen(r rune) int {
	if r > 0xFFFF {
		return 2
	}
	return 1
}

var _ = utf8.RuneLen
