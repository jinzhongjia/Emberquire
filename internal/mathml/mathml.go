// Package mathml parses presentation MathML from an HTML DOM into a small
// tree and produces readable linear text. It is used by the EPUB text
// indexer and the native reader: alttext and TeX/plain annotations win;
// otherwise fractions, scripts, roots, fences, limits and tables are
// linearized so unsupported constructs still read as text.
package mathml

import (
	"errors"
	"strings"

	"golang.org/x/net/html"
)

const (
	maxDepth = 64
	maxNodes = 4096
)

// Node is a presentation MathML node. Kind is one of "row", "table",
// "mi", "mn", "mo", "mtext", "ms", "mspace", "mfrac", "msup", "msub",
// "msubsup", "msqrt", "mroot", "mfenced", "mover", "munder",
// "munderover". Children hold operands in MathML order.
type Node struct {
	Kind     string
	Text     string
	Open     string
	Close    string
	Sep      string
	Children []*Node
}

var errTooDeep = errors.New("MathML nesting is too deep")
var errTooLarge = errors.New("MathML is too complex")

type parser struct {
	nodes int
}

func (p *parser) count() error {
	p.nodes++
	if p.nodes > maxNodes {
		return errTooLarge
	}
	return nil
}

// Attr returns the value of an HTML attribute matched by local name.
func Attr(n *html.Node, name string) (string, bool) {
	if n == nil || n.Type != html.ElementNode {
		return "", false
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) || strings.EqualFold(a.Namespace, "xml") && strings.EqualFold(a.Key, name) {
			return a.Val, true
		}
	}
	return "", false
}

// HasAltText reports whether the <math> root carries a non-empty alttext.
func HasAltText(n *html.Node) bool {
	if n == nil {
		return false
	}
	if v, ok := Attr(n, "alttext"); ok && strings.TrimSpace(v) != "" {
		return true
	}
	return false
}

// Annotation returns the preferred <annotation> content under n:
// application/x-tex first, then text/plain (including charset variants).
func Annotation(n *html.Node) (string, bool) {
	best := ""
	bestRank := 99
	var walk func(*html.Node, int)
	walk = func(node *html.Node, depth int) {
		if node == nil || depth > maxDepth {
			return
		}
		if node.Type == html.ElementNode && strings.EqualFold(node.Data, "annotation") {
			encoding := ""
			if v, ok := Attr(node, "encoding"); ok {
				encoding = strings.ToLower(strings.TrimSpace(v))
			}
			base := encoding
			if i := strings.IndexByte(base, ';'); i >= 0 {
				base = strings.TrimSpace(base[:i])
			}
			rank := 0
			switch {
			case base == "application/x-tex":
				rank = 0
			case base == "text/plain":
				rank = 1
			default:
				rank = 2
			}
			if rank < 2 {
				text := strings.TrimSpace(nodeText(node))
				if text != "" && rank < bestRank {
					best, bestRank = text, rank
				}
			}
			return
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c, depth+1)
		}
	}
	walk(n, 0)
	return best, bestRank < 2
}

// Linearize returns readable text for a <math> element. Precedence:
// alttext attribute, application/x-tex or text/plain <annotation>, then
// linearization of the presentation MathML. The result excludes
// annotation fallback duplicates.
func Linearize(n *html.Node) string {
	if n == nil {
		return ""
	}
	if v, ok := Attr(n, "alttext"); ok {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	if v, ok := Annotation(n); ok {
		return v
	}
	if tree := Parse(n); tree != nil {
		if text := strings.TrimSpace(LinearizeNode(tree)); text != "" {
			return text
		}
	}
	return strings.Join(strings.Fields(nodeTextWithoutAnnotations(n)), " ")
}

// Parse converts the presentation MathML under n into a tree. Annotations
// and annotation-xml are skipped. It returns nil when there is no
// presentational content (for example a semantics element holding only a
// TeX annotation) or when the input exceeds the defensiveness limits.
func Parse(n *html.Node) *Node {
	if n == nil || n.Type != html.ElementNode {
		return nil
	}
	p := &parser{}
	root, err := p.parseElement(n, 0)
	if err != nil || root == nil {
		return nil
	}
	if len(root.Children) == 0 && root.Text == "" && root.Kind != "mspace" {
		return nil
	}
	return root
}

func (p *parser) parseElement(n *html.Node, depth int) (*Node, error) {
	if n == nil || n.Type != html.ElementNode {
		return nil, nil
	}
	if depth > maxDepth {
		return nil, errTooDeep
	}
	if err := p.count(); err != nil {
		return nil, err
	}
	name := strings.ToLower(n.Data)
	switch name {
	case "annotation", "annotation-xml":
		return nil, nil
	case "math", "mrow", "mstyle", "mpadded", "menclose", "merror", "mphantom", "maction", "mfenced":
		if name == "mfenced" {
			open, hasOpen := Attr(n, "open")
			if !hasOpen {
				open = "("
			}
			closeChar, hasClose := Attr(n, "close")
			if !hasClose {
				closeChar = ")"
			}
			sep, hasSep := Attr(n, "separators")
			if !hasSep {
				sep = ","
			}
			node := &Node{Kind: "fenced", Open: open, Close: closeChar, Sep: sep}
			children, err := p.parseChildren(n, depth)
			if err != nil {
				return nil, err
			}
			node.Children = children
			return node, nil
		}
		if name == "maction" {
			// Only the first child is the expression; the rest are actions.
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && !isAnnotation(c) {
					child, err := p.parseElement(c, depth+1)
					if err != nil {
						return nil, err
					}
					if child != nil {
						return child, nil
					}
				}
			}
			return &Node{Kind: "row"}, nil
		}
		children, err := p.parseChildren(n, depth)
		if err != nil {
			return nil, err
		}
		return &Node{Kind: "row", Children: children}, nil
	case "mi", "mn", "mo", "mtext", "ms":
		if err := p.count(); err != nil {
			return nil, err
		}
		text := nodeText(n)
		if name != "ms" {
			text = strings.Join(strings.Fields(text), " ")
		} else {
			text = strings.TrimSpace(text)
		}
		return &Node{Kind: name, Text: text}, nil
	case "mspace":
		if err := p.count(); err != nil {
			return nil, err
		}
		return &Node{Kind: "mspace", Text: " "}, nil
	case "mfrac", "msup", "msub", "msubsup", "msqrt", "mroot", "mover", "munder", "munderover":
		children, err := p.parseChildren(n, depth)
		if err != nil {
			return nil, err
		}
		// Ensure arity so malformed input still linearizes predictably.
		kind := name
		switch kind {
		case "mfrac":
			kind = "frac"
		case "msup":
			kind = "sup"
		case "msub":
			kind = "sub"
		case "msubsup":
			kind = "subsup"
		case "msqrt":
			kind = "sqrt"
		case "mroot":
			kind = "root"
		case "mover":
			kind = "over"
		case "munder":
			kind = "under"
		case "munderover":
			kind = "underover"
		}
		if (kind == "frac" || kind == "sup" || kind == "sub" || kind == "root" ||
			kind == "over" || kind == "under") && len(children) < 2 {
			return &Node{Kind: "row", Children: children}, nil
		}
		if (kind == "subsup" || kind == "underover") && len(children) < 3 {
			if len(children) == 2 {
				// Treat as the two-argument form to keep readable output.
				if kind == "subsup" {
					return &Node{Kind: "sub", Children: children}, nil
				}
				return &Node{Kind: "under", Children: children}, nil
			}
			return &Node{Kind: "row", Children: children}, nil
		}
		return &Node{Kind: kind, Children: children}, nil
	case "mtable":
		table := &Node{Kind: "table"}
		// Rows are direct mtr children (or wrapped in mrow).
		var rows []*Node
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || isAnnotation(c) {
				continue
			}
			if err := p.count(); err != nil {
				return nil, err
			}
			cl := strings.ToLower(c.Data)
			if cl != "mtr" && cl != "mlabeledtr" {
				continue
			}
			row := &Node{Kind: "row"}
			for cell := c.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type != html.ElementNode || isAnnotation(cell) {
					continue
				}
				if err := p.count(); err != nil {
					return nil, err
				}
				if strings.ToLower(cell.Data) != "mtd" {
					continue
				}
				children, err := p.parseChildren(cell, depth+2)
				if err != nil {
					return nil, err
				}
				row.Children = append(row.Children, &Node{Kind: "row", Children: children})
			}
			rows = append(rows, row)
		}
		table.Children = rows
		return table, nil
	case "mtr":
		row, err := p.parseChildren(n, depth)
		if err != nil {
			return nil, err
		}
		return &Node{Kind: "row", Children: row}, nil
	case "mtd":
		row, err := p.parseChildren(n, depth)
		if err != nil {
			return nil, err
		}
		return &Node{Kind: "row", Children: row}, nil
	case "semantics":
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || isAnnotation(c) {
				continue
			}
			return p.parseElement(c, depth+1)
		}
		return &Node{Kind: "row"}, nil
	default:
		children, err := p.parseChildren(n, depth)
		if err != nil {
			return nil, err
		}
		return &Node{Kind: "row", Children: children}, nil
	}
}

func (p *parser) parseChildren(n *html.Node, depth int) ([]*Node, error) {
	var out []*Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || isAnnotation(c) {
			continue
		}
		node, err := p.parseElement(c, depth+1)
		if err != nil {
			return nil, err
		}
		if node != nil {
			out = append(out, node)
		}
	}
	return out, nil
}

func isAnnotation(n *html.Node) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	name := strings.ToLower(n.Data)
	return name == "annotation" || name == "annotation-xml"
}

// LinearizeNode renders a parsed tree as readable linear text.
func LinearizeNode(n *Node) string {
	if n == nil {
		return ""
	}
	lin := LinearizeNode
	child := func(i int) string {
		if i < 0 || i >= len(n.Children) {
			return ""
		}
		return lin(n.Children[i])
	}
	join := func(children []*Node) string {
		var b strings.Builder
		for _, c := range children {
			b.WriteString(lin(c))
		}
		return b.String()
	}
	switch n.Kind {
	case "mi", "mn", "mo", "mtext":
		return n.Text
	case "ms":
		return `"` + n.Text + `"`
	case "mspace":
		return " "
	case "frac":
		return "(" + child(0) + ")/(" + child(1) + ")"
	case "sup":
		return child(0) + "^" + child(1)
	case "sub":
		return child(0) + "_" + child(1)
	case "subsup":
		return child(0) + "_" + child(1) + "^" + child(2)
	case "sqrt":
		return "√(" + join(n.Children) + ")"
	case "root":
		base, index := child(0), child(1)
		return "√[" + index + "](" + base + ")"
	case "fenced":
		sep := n.Sep
		if sep == "" {
			sep = ","
		}
		parts := make([]string, 0, len(n.Children))
		for _, c := range n.Children {
			parts = append(parts, lin(c))
		}
		return n.Open + strings.Join(parts, sep) + n.Close
	case "under":
		return child(0) + "_(" + child(1) + ")"
	case "over":
		return child(0) + "^(" + child(1) + ")"
	case "underover":
		return child(0) + "_(" + child(1) + ")^(" + child(2) + ")"
	case "table":
		rows := make([]string, 0, len(n.Children))
		for _, row := range n.Children {
			cells := make([]string, 0, len(row.Children))
			for _, cell := range row.Children {
				cells = append(cells, lin(cell))
			}
			rows = append(rows, strings.Join(cells, " | "))
		}
		return strings.Join(rows, "\n")
	default:
		return join(n.Children)
	}
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node, int)
	walk = func(node *html.Node, depth int) {
		if node == nil || depth > maxDepth {
			return
		}
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c, depth+1)
		}
	}
	walk(n, 0)
	return b.String()
}

func nodeTextWithoutAnnotations(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	stack := []*html.Node{n}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node == nil {
			continue
		}
		if node.Type == html.ElementNode {
			switch strings.ToLower(node.Data) {
			case "annotation", "annotation-xml", "script", "style":
				continue
			}
		}
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
			b.WriteByte(' ')
		}
		var children []*html.Node
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			children = append(children, c)
		}
		for i := len(children) - 1; i >= 0; i-- {
			stack = append(stack, children[i])
		}
	}
	return b.String()
}
