package render

import (
	"strings"

	"golang.org/x/net/html"
)

type rubyBaseItem struct {
	text  string
	notes []string
	span  NativeSpan
	srcs  []spanSource
}

// parseRubySpans converts a <ruby> element into NativeSpans carrying one or
// more annotations per base. <rp> fallback parentheses are never emitted;
// <rtc> groups annotations across the preceding <rb>/base items.
func parseRubySpans(n *html.Node, base NativeSpan) []NativeSpan {
	return parseRubySpansTracked(n, base, false)
}

func parseRubySpansTracked(n *html.Node, base NativeSpan, track bool) []NativeSpan {
	var items []rubyBaseItem
	addBase := func(text string) *rubyBaseItem {
		text = strings.TrimSpace(collapseSpace(text))
		if text == "" {
			return nil
		}
		items = append(items, rubyBaseItem{text: text, span: base})
		return &items[len(items)-1]
	}
	addBaseTracked := func(text string, srcs []spanSource) *rubyBaseItem {
		text = strings.TrimSpace(text)
		if text == "" {
			return nil
		}
		items = append(items, rubyBaseItem{text: text, span: base, srcs: srcs})
		return &items[len(items)-1]
	}
	addNote := func(note string) {
		note = strings.TrimSpace(collapseSpace(note))
		if note == "" || len(items) == 0 {
			return
		}
		items[len(items)-1].notes = append(items[len(items)-1].notes, note)
	}
	rubyOrigins := func(node *html.Node) (string, []spanSource) {
		raw, origins := collectOrigins(node, func(el *html.Node) bool {
			if el.Type != html.ElementNode {
				return false
			}
			switch strings.ToLower(el.Data) {
			case "rp", "rt", "script", "style":
				return true
			}
			return false
		}, linearMathOrigins)
		text, origins := normalizeOriginsCollapse(raw, origins)
		return text, sourceFromOrigins(origins)
	}
	textOrigins := func(node *html.Node) (string, []spanSource) {
		raw, origins := collectOrigins(node, func(el *html.Node) bool {
			if el.Type != html.ElementNode {
				return false
			}
			switch strings.ToLower(el.Data) {
			case "rp", "rt", "script", "style":
				return true
			}
			return false
		}, linearMathOrigins)
		text, origins := normalizeOriginsCollapse(raw, origins)
		return text, sourceFromOrigins(origins)
	}
	var walk func(*html.Node)
	walk = func(parent *html.Node) {
		for c := parent.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				if track {
					text, srcs := textOrigins(c)
					addBaseTracked(text, srcs)
				} else {
					addBase(c.Data)
				}
			case html.ElementNode:
				switch strings.ToLower(c.Data) {
				case "rp":
					// Ruby parenthesis fallback is hidden by design.
				case "rt":
					addNote(rubyText(c))
				case "rtc":
					var notes []string
					for r := c.FirstChild; r != nil; r = r.NextSibling {
						if r.Type == html.ElementNode && strings.EqualFold(r.Data, "rt") {
							if note := strings.TrimSpace(collapseSpace(rubyText(r))); note != "" {
								notes = append(notes, note)
							}
						} else if r.Type == html.ElementNode && strings.EqualFold(r.Data, "rtc") {
							// Nested rtc: treat as another group of annotations.
							for rr := r.FirstChild; rr != nil; rr = rr.NextSibling {
								if rr.Type == html.ElementNode && strings.EqualFold(rr.Data, "rt") {
									if note := strings.TrimSpace(collapseSpace(rubyText(rr))); note != "" {
										notes = append(notes, note)
									}
								}
							}
						}
					}
					if len(notes) > 0 && len(items) > 0 {
						start := len(items) - len(notes)
						if start < 0 {
							start = 0
						}
						for i, note := range notes {
							idx := start + i
							if idx >= len(items) {
								idx = len(items) - 1
							}
							items[idx].notes = append(items[idx].notes, note)
						}
					}
				case "rb":
					if nested := directRubySpansTracked(c, base, track); len(nested) > 0 {
						for _, sp := range nested {
							var item *rubyBaseItem
							if track {
								item = addBaseTracked(sp.Text, sp.srcs)
							} else {
								item = addBase(sp.Text)
							}
							if item != nil {
								item.span = sp
								item.notes = append(item.notes, sp.Ruby...)
							}
						}
					} else if track {
						text, srcs := rubyOrigins(c)
						if item := addBaseTracked(text, srcs); item != nil {
							item.span = rubyFormattedSpan(c, base)
						}
					} else if item := addBase(rubyText(c)); item != nil {
						item.span = rubyFormattedSpan(c, base)
					}
				case "ruby":
					for _, sp := range parseRubySpansTracked(c, base, track) {
						var item *rubyBaseItem
						if track {
							item = addBaseTracked(sp.Text, sp.srcs)
						} else {
							item = addBase(sp.Text)
						}
						if item != nil {
							item.span = sp
							item.notes = append(item.notes, sp.Ruby...)
						}
					}
				default:
					if track {
						text, srcs := rubyOrigins(c)
						if item := addBaseTracked(text, srcs); item != nil {
							item.span = rubyFormattedSpan(c, base)
						}
					} else if item := addBase(rubyText(c)); item != nil {
						item.span = rubyFormattedSpan(c, base)
					}
				}
			}
		}
	}
	walk(n)
	var out []NativeSpan
	for _, item := range items {
		sp := item.span
		sp.Text = item.text
		if len(item.notes) > 0 {
			sp.Ruby = append([]string(nil), item.notes...)
		} else {
			sp.Ruby = nil
		}
		if track {
			sp.srcs = item.srcs
		}
		out = append(out, sp)
	}
	return out
}

func rubyFormattedSpan(n *html.Node, base NativeSpan) NativeSpan {
	sp := base
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch strings.ToLower(node.Data) {
			case "strong", "b":
				sp.Bold = true
			case "em", "i", "cite", "var", "dfn":
				sp.Italic = true
			case "code", "kbd", "samp", "tt":
				sp.Code = true
			case "u", "ins":
				sp.Underline = true
			case "s", "del", "strike":
				sp.Strikethrough = true
			case "sup":
				sp.Sup = true
			case "sub":
				sp.Sub = true
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return sp
}

func directRubySpans(n *html.Node, base NativeSpan) []NativeSpan {
	return directRubySpansTracked(n, base, false)
}

func directRubySpansTracked(n *html.Node, base NativeSpan, track bool) []NativeSpan {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, "ruby") {
			return parseRubySpansTracked(c, base, track)
		}
	}
	return nil
}

// rubyText extracts annotation text from <rt> content, skipping any nested
// <rp> or <rt> fallback.
func rubyText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
			return
		}
		if node.Type == html.ElementNode {
			switch strings.ToLower(node.Data) {
			case "rp", "rt", "script", "style":
				return
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, "rp") {
			continue
		}
		walk(c)
	}
	return b.String()
}
