package epub

import (
	"encoding/xml"
	"net/url"
	"path"
	"strings"
)

const maxTOCEntries = 2000

func (p *Publication) buildTOC(doc *packageDocument, ids map[string]string) {
	if len(p.Spine) == 0 {
		return
	}
	index := make(map[string]int, len(p.Spine))
	for i, name := range p.Spine {
		index[name] = i
	}
	var nav, ncx, ncxID string
	for _, item := range doc.Manifest {
		for _, property := range strings.Fields(item.Properties) {
			if property == "nav" {
				nav = ids[item.ID]
			}
		}
		if item.MediaType == "application/x-dtbncx+xml" {
			ncxID = item.ID
		}
	}
	if doc.Spine.TOC != "" {
		if name, ok := ids[doc.Spine.TOC]; ok {
			ncx = name
		}
	}
	if ncx == "" {
		ncx = ids[ncxID]
	}
	switch {
	case nav != "":
		p.TOC = p.navTOC(nav, index)
	case ncx != "":
		p.TOC = p.ncxTOC(ncx, index)
	}
	if len(p.TOC) > maxTOCEntries {
		p.TOC = p.TOC[:maxTOCEntries]
	}
}

func (p *Publication) resolveSpine(base, href string, index map[string]int) (int, bool) {
	ref, err := url.Parse(href)
	if err != nil || ref.IsAbs() || ref.Host != "" {
		return 0, false
	}
	name := path.Join(path.Dir(base), ref.Path)
	i, ok := index[name]
	return i, ok
}

func (p *Publication) navTOC(nav string, index map[string]int) []TOCEntry {
	data, err := p.read(nav)
	if err != nil {
		return nil
	}
	var entries []TOCEntry
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	var inNav, inLink bool
	var depth int
	var label strings.Builder
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "nav":
				for _, attr := range t.Attr {
					if attr.Name.Local == "type" && strings.Contains(attr.Value, "toc") {
						inNav = true
					}
				}
			case "ol", "ul":
				if inNav {
					depth++
				}
			case "a":
				if inNav {
					var href string
					for _, attr := range t.Attr {
						if attr.Name.Local == "href" {
							href = attr.Value
						}
					}
					if i, ok := p.resolveSpine(nav, href, index); ok {
						inLink = true
						label.Reset()
						entries = append(entries, TOCEntry{Index: i, Depth: max(0, depth-1)})
					}
				}
			}
		case xml.CharData:
			if inLink {
				label.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "nav":
				if inNav {
					return finishTOC(entries)
				}
			case "ol", "ul":
				if inNav {
					depth--
				}
			case "a":
				if inLink {
					if text := strings.TrimSpace(label.String()); text != "" {
						entries[len(entries)-1].Label = text
					}
					inLink = false
				}
			}
		}
		if len(entries) > maxTOCEntries {
			break
		}
	}
	return finishTOC(entries)
}

func finishTOC(entries []TOCEntry) []TOCEntry {
	out := entries[:0]
	for _, entry := range entries {
		if entry.Label != "" {
			out = append(out, entry)
		}
	}
	return out
}

type ncxDocument struct {
	Points []ncxPoint `xml:"navMap>navPoint"`
}

type ncxPoint struct {
	Label   string `xml:"navLabel>text"`
	Content struct {
		Source string `xml:"src,attr"`
	} `xml:"content"`
	Points []ncxPoint `xml:"navPoint"`
}

func (p *Publication) ncxTOC(ncx string, index map[string]int) []TOCEntry {
	data, err := p.read(ncx)
	if err != nil {
		return nil
	}
	var doc ncxDocument
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	var entries []TOCEntry
	var walk func(points []ncxPoint, depth int)
	walk = func(points []ncxPoint, depth int) {
		for _, point := range points {
			if len(entries) >= maxTOCEntries {
				return
			}
			if i, ok := p.resolveSpine(ncx, point.Content.Source, index); ok {
				if text := strings.TrimSpace(point.Label); text != "" {
					entries = append(entries, TOCEntry{Label: text, Index: i, Depth: depth})
				}
			}
			walk(point.Points, depth+1)
		}
	}
	walk(doc.Points, 0)
	return entries
}
