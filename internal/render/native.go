package render

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

// NativeBlock is one semantic unit of a natively rendered page. Kind is
// one of "heading", "paragraph", "quote", "list", "code" or "divider";
// Level is the heading level (1-6) for headings.
type NativeBlock struct {
	Kind  string
	Text  string
	Level int
}

// NativePage is what the native reader draws for one chapter or page.
// Image is set for bitmap formats (PDF, CBZ, CBR); Blocks is set for text
// formats. Callers own the returned image.
type NativePage struct {
	Title  string
	Blocks []NativeBlock
	Image  image.Image
}

// NativePage returns the native representation of the section or page at
// index. It never returns HTML to the UI: parsed text is broken into
// semantic blocks here and bitmap formats are decoded in-process.
func (s *Session) NativePage(index int) (*NativePage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return nil, errors.New("reading session is closed")
	}
	if index < 0 || index >= s.Count {
		return nil, errors.New("page outside document")
	}
	page := &NativePage{Title: s.nativeTitle(index)}
	switch {
	case s.pdf != nil:
		img, err := s.pdf.RenderSize(index, int(1400*s.zoom), int(1800*s.zoom))
		if err != nil {
			return nil, err
		}
		page.Image = img
	case s.cbz != nil:
		data, _, err := s.cbz.Page(index)
		if err != nil {
			return nil, err
		}
		img, err := decodeNativeImage(data)
		if err != nil {
			return nil, err
		}
		page.Image = img
	case s.cbr != nil:
		s.cbrMu.Lock()
		data, _, err := s.pager.Page(index)
		s.cbrMu.Unlock()
		if err != nil {
			return nil, err
		}
		img, err := decodeNativeImage(data)
		if err != nil {
			return nil, err
		}
		page.Image = img
	case s.text != nil:
		data, err := s.text.HTML(index)
		if err != nil {
			return nil, err
		}
		page.Blocks = extractBlocks(data)
	case s.mobi != nil:
		page.Blocks = extractBlocks([]byte(s.mobi.Sections[index].HTML))
	case s.epub != nil:
		name := s.epub.Spine[index]
		data, media, err := s.epub.Resource(name)
		if err != nil {
			return nil, err
		}
		if media != "application/xhtml+xml" && media != "text/html" {
			return nil, fmt.Errorf("unsupported EPUB page type %q", media)
		}
		page.Blocks = extractBlocks(data)
	default:
		return nil, errors.New("unsupported native format")
	}
	if page.Image == nil && len(page.Blocks) == 0 {
		page.Blocks = []NativeBlock{{Kind: "paragraph", Text: "此页没有可显示的内容。"}}
	}
	return page, nil
}

func (s *Session) nativeTitle(index int) string {
	for _, entry := range s.TOC {
		if entry.Index == index && strings.TrimSpace(entry.Label) != "" {
			return strings.TrimSpace(entry.Label)
		}
	}
	switch {
	case s.pdf != nil || s.cbz != nil || s.cbr != nil:
		return fmt.Sprintf("第 %d 页", index+1)
	case s.text != nil && index < len(s.text.Sections):
		return s.text.Sections[index].Title
	case s.mobi != nil && index < len(s.mobi.Sections):
		return s.mobi.Sections[index].Title
	default:
		return fmt.Sprintf("第 %d 节", index+1)
	}
}

func decodeNativeImage(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode page image: %w", err)
	}
	return img, nil
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func rawText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch node.Data {
			case "script", "style", "noscript", "template", "head":
				return
			case "br":
				b.WriteByte('\n')
				return
			}
		}
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// extractBlocks turns sanitized book HTML into native paragraphs and
// headings. It never keeps markup or attributes, only visible text.
func extractBlocks(data []byte) []NativeBlock {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	var blocks []NativeBlock
	var buf strings.Builder
	flush := func() {
		text := collapseSpace(buf.String())
		buf.Reset()
		if text != "" {
			blocks = append(blocks, NativeBlock{Kind: "paragraph", Text: text})
		}
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "template", "head", "title", "nav", "svg", "iframe", "object":
				return
			case "h1", "h2", "h3", "h4", "h5", "h6":
				flush()
				if text := collapseSpace(rawText(n)); text != "" {
					level := int(n.Data[1] - '0')
					blocks = append(blocks, NativeBlock{Kind: "heading", Text: text, Level: level})
				}
				return
			case "p":
				flush()
				if text := collapseSpace(rawText(n)); text != "" {
					blocks = append(blocks, NativeBlock{Kind: "paragraph", Text: text})
				}
				return
			case "blockquote":
				flush()
				if text := collapseSpace(rawText(n)); text != "" {
					blocks = append(blocks, NativeBlock{Kind: "quote", Text: text})
				}
				return
			case "li":
				flush()
				if text := collapseSpace(rawText(n)); text != "" {
					blocks = append(blocks, NativeBlock{Kind: "list", Text: text})
				}
				return
			case "pre":
				flush()
				if text := strings.TrimSpace(rawText(n)); text != "" {
					blocks = append(blocks, NativeBlock{Kind: "code", Text: text})
				}
				return
			case "hr":
				flush()
				blocks = append(blocks, NativeBlock{Kind: "divider"})
				return
			case "br":
				buf.WriteByte(' ')
				return
			case "img":
				return
			}
		}
		if n.Type == html.TextNode {
			buf.WriteString(n.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	flush()
	return blocks
}
