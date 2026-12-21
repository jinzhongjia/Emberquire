package render

import (
	"bytes"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"
)

var readableTags = strings.Fields("html head body title style link main article section header footer nav aside h1 h2 h3 h4 h5 h6 p div span br hr strong b em i u s small sub sup blockquote q pre code ol ul li dl dt dd table thead tbody tfoot tr td th caption colgroup col a img figure figcaption ruby rb rt rtc rp wbr abbr cite time")

func sanitize(data []byte, chapter string, session *Session) ([]byte, error) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(readableTags))
	for _, tag := range readableTags {
		allowed[tag] = true
	}
	var clean func(*html.Node)
	clean = func(parent *html.Node) {
		for node := parent.FirstChild; node != nil; {
			next := node.NextSibling
			if node.Type == html.CommentNode || node.Type == html.ElementNode && (!allowed[node.Data] || node.Namespace != "") {
				parent.RemoveChild(node)
				node = next
				continue
			}
			if node.Type == html.ElementNode {
				attrs := make([]html.Attribute, 0, len(node.Attr))
				for _, attr := range node.Attr {
					if attr.Namespace != "" {
						continue
					}
					switch attr.Key {
					case "id", "class", "lang", "dir", "title", "alt", "width", "height", "colspan", "rowspan", "style":
						attrs = append(attrs, attr)
					case "src":
						if node.Data == "img" {
							if value := session.resourceURL(chapter, attr.Val, true); value != "" {
								attrs = append(attrs, html.Attribute{Key: "src", Val: value})
							}
						}
					case "href":
						if node.Data == "a" && strings.HasPrefix(attr.Val, "#") {
							attrs = append(attrs, attr)
						}
						if node.Data == "link" {
							if value := session.resourceURL(chapter, attr.Val, false); value != "" {
								attrs = append(attrs, html.Attribute{Key: "href", Val: value}, html.Attribute{Key: "rel", Val: "stylesheet"})
							}
						}
					}
				}
				node.Attr = attrs
			}
			clean(node)
			node = next
		}
	}
	clean(doc)
	var head *html.Node
	var findHead func(*html.Node)
	findHead = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "head" {
			head = node
			return
		}
		for child := node.FirstChild; child != nil && head == nil; child = child.NextSibling {
			findHead(child)
		}
	}
	findHead(doc)
	if head != nil {
		meta := &html.Node{Type: html.ElementNode, Data: "meta", Attr: []html.Attribute{{Key: "charset", Val: "utf-8"}}}
		head.InsertBefore(meta, head.FirstChild)
		css := session.CSS
		if css == "" {
			css = ReaderCSS(1, "", "", 0, false)
		}
		style := &html.Node{Type: html.ElementNode, Data: "style"}
		style.AppendChild(&html.Node{Type: html.TextNode, Data: css})
		head.AppendChild(style)
		safety := &html.Node{Type: html.ElementNode, Data: "style"}
		safety.AppendChild(&html.Node{Type: html.TextNode, Data: safetyCSS})
		head.AppendChild(safety)
	}
	var out bytes.Buffer
	if err := html.Render(&out, doc); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (s *Session) resourceURL(chapter, raw string, image bool) string {
	if s.mobi != nil {
		if !image || !strings.HasPrefix(raw, "mobi-image:") {
			return ""
		}
		return (&url.URL{Scheme: "book", Host: s.Token, Path: "/image/" + strings.TrimPrefix(raw, "mobi-image:")}).String()
	}
	if s.epub == nil {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil || ref.IsAbs() || ref.Host != "" || ref.RawQuery != "" || strings.HasPrefix(ref.Path, "/") || strings.ContainsAny(ref.Path, "\\\x00") {
		return ""
	}
	name := path.Join(path.Dir(chapter), ref.Path)
	media := s.epub.MediaType(name)
	if image && !strings.HasPrefix(media, "image/") || !image && media != "text/css" {
		return ""
	}
	if !allowedMedia(media) {
		return ""
	}
	return (&url.URL{Scheme: "book", Host: s.Token, Path: "/" + name, Fragment: ref.Fragment}).String()
}
