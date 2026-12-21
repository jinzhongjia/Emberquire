package epub

import (
	"bytes"
	"strings"

	"emberquire/internal/mathml"
	"golang.org/x/net/html"
)

const maxChapterText = 1 << 20

// Text returns the readable text of a manifest resource, skipping
// scripts, styles and markup, for indexing and search. MathML contributes
// its alttext/annotation or linearized form, never raw MathML tokens.
func (p *Publication) Text(name string) (string, error) {
	data, err := p.read(name)
	if err != nil {
		return "", err
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	var out strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if out.Len() >= maxChapterText {
			return
		}
		switch node.Type {
		case html.ElementNode:
			switch node.Data {
			case "script", "style", "head", "noscript", "template", "audio", "video", "source":
				return
			case "math":
				if text := mathml.Linearize(node); text != "" {
					out.WriteString(text)
					out.WriteByte(' ')
				}
				return
			}
		case html.TextNode:
			out.WriteString(node.Data)
			out.WriteByte(' ')
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return strings.Join(strings.Fields(out.String()), " "), nil
}
