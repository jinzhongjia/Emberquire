package epub

import (
	"bytes"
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
	for _, item := range p.Manifest {
		for _, property := range item.Properties {
			if property == "nav" {
				nav = item.Path
			}
		}
		if item.MediaType == "application/x-dtbncx+xml" && ncxID == "" {
			ncxID = item.Path
		}
	}
	if doc.Spine.TOC != "" {
		if name, ok := ids[doc.Spine.TOC]; ok {
			ncx = name
		}
	}
	if ncx == "" {
		ncx = ncxID
	}
	if nav != "" {
		toc, landmarks, pageList := p.parseNav(nav, index)
		p.TOC = toc
		p.Landmarks = landmarks
		p.PageList = pageList
	}
	if len(p.TOC) == 0 && ncx != "" {
		toc, landmarks, pageList := p.parseNCX(ncx, index)
		p.TOC = toc
		if len(p.Landmarks) == 0 {
			p.Landmarks = landmarks
		}
		if len(p.PageList) == 0 {
			p.PageList = pageList
		}
	}
	if len(p.Landmarks) == 0 && len(doc.Guide) > 0 {
		p.Landmarks = p.guideLandmarks(doc.Guide, index)
	}
	p.TOC = capEntries(p.TOC)
	p.Landmarks = capEntries(p.Landmarks)
	p.PageList = capEntries(p.PageList)
}

func capEntries(entries []TOCEntry) []TOCEntry {
	if len(entries) > maxTOCEntries {
		return entries[:maxTOCEntries]
	}
	return entries
}

func (p *Publication) resolveSpine(base, href string, index map[string]int) (int, string, bool) {
	ref, err := url.Parse(href)
	if err != nil || ref.IsAbs() || ref.Host != "" || strings.ContainsAny(ref.Path, "\\\x00") {
		return 0, "", false
	}
	name := path.Join(path.Dir(base), ref.Path)
	i, ok := index[name]
	if !ok {
		return 0, "", false
	}
	return i, ref.Fragment, true
}

func navKind(value string) string {
	for _, field := range strings.Fields(value) {
		switch field {
		case "toc", "landmarks", "page-list":
			return field
		}
	}
	return ""
}

type navLink struct {
	active bool
	target *[]TOCEntry
	entry  int
	label  strings.Builder
}

func (p *Publication) parseNav(nav string, index map[string]int) (toc, landmarks, pageList []TOCEntry) {
	data, err := p.read(nav)
	if err != nil {
		return nil, nil, nil
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var inNav bool
	var kind string
	var depth int
	var xmlDepth int
	var tokens int
	var link navLink
	finishLink := func() {
		if !link.active {
			return
		}
		(*link.target)[link.entry].Label = strings.TrimSpace(link.label.String())
		link = navLink{}
	}
	stop := false
	for !stop {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		tokens++
		if tokens > maxXMLTokens {
			break
		}
		switch t := token.(type) {
		case xml.StartElement:
			xmlDepth++
			if xmlDepth > maxXMLDepth {
				stop = true
				break
			}
			switch t.Name.Local {
			case "nav":
				finishLink()
				kind = navKind(attrValue(t, "type"))
				inNav = kind != ""
				depth = 0
			case "ol", "ul":
				if inNav {
					depth++
				}
			case "a":
				if inNav && !link.active {
					href := attrValue(t, "href")
					if i, fragment, ok := p.resolveSpine(nav, href, index); ok {
						var target *[]TOCEntry
						switch kind {
						case "toc":
							target = &toc
						case "landmarks":
							target = &landmarks
						case "page-list":
							target = &pageList
						}
						if target != nil {
							*target = append(*target, TOCEntry{
								Index:    i,
								Depth:    max(0, depth-1),
								Fragment: fragment,
								Type:     strings.TrimSpace(attrValue(t, "type")),
							})
							link = navLink{active: true, target: target, entry: len(*target) - 1}
						}
					}
				}
			}
		case xml.CharData:
			if link.active {
				link.label.Write(t)
			}
		case xml.EndElement:
			xmlDepth--
			switch t.Name.Local {
			case "a":
				finishLink()
			case "ol", "ul":
				if inNav {
					depth--
				}
			case "nav":
				finishLink()
				inNav = false
				kind = ""
				depth = 0
			}
		}
		if len(toc) > maxTOCEntries || len(landmarks) > maxTOCEntries || len(pageList) > maxTOCEntries {
			break
		}
	}
	return finishTOC(toc), finishTOC(landmarks), finishTOC(pageList)
}

func finishTOC(entries []TOCEntry) []TOCEntry {
	out := entries[:0]
	for _, entry := range entries {
		if entry.Label != "" {
			out = append(out, entry)
		}
	}
	return capEntries(out)
}

type ncxDocument struct {
	Points      []ncxPoint      `xml:"navMap>navPoint"`
	PageTargets []ncxPageTarget `xml:"pageList>pageTarget"`
	NavTargets  []ncxNavTarget  `xml:"navList>navTarget"`
}

type ncxPoint struct {
	Label   string `xml:"navLabel>text"`
	Content struct {
		Source string `xml:"src,attr"`
	} `xml:"content"`
	Points []ncxPoint `xml:"navPoint"`
}

type ncxPageTarget struct {
	Label   string `xml:"navLabel>text"`
	Type    string `xml:"type,attr"`
	Content struct {
		Source string `xml:"src,attr"`
	} `xml:"content"`
}

type ncxNavTarget struct {
	Label   string `xml:"navLabel>text"`
	Class   string `xml:"class,attr"`
	Content struct {
		Source string `xml:"src,attr"`
	} `xml:"content"`
}

func (p *Publication) parseNCX(ncx string, index map[string]int) (toc, landmarks, pageList []TOCEntry) {
	data, err := p.read(ncx)
	if err != nil {
		return nil, nil, nil
	}
	var doc ncxDocument
	if err := decodeXML(data, &doc); err != nil {
		return nil, nil, nil
	}
	var walk func(points []ncxPoint, depth int)
	walk = func(points []ncxPoint, depth int) {
		for _, point := range points {
			if len(toc) >= maxTOCEntries {
				return
			}
			if i, fragment, ok := p.resolveSpine(ncx, point.Content.Source, index); ok {
				if text := strings.TrimSpace(point.Label); text != "" {
					toc = append(toc, TOCEntry{Label: text, Index: i, Depth: depth, Fragment: fragment})
				}
			}
			walk(point.Points, depth+1)
		}
	}
	walk(doc.Points, 0)
	for _, target := range doc.PageTargets {
		if len(pageList) >= maxTOCEntries {
			break
		}
		if i, fragment, ok := p.resolveSpine(ncx, target.Content.Source, index); ok {
			if text := strings.TrimSpace(target.Label); text != "" {
				pageList = append(pageList, TOCEntry{
					Label:    text,
					Index:    i,
					Fragment: fragment,
					Type:     strings.TrimSpace(target.Type),
				})
			}
		}
	}
	for _, target := range doc.NavTargets {
		if len(landmarks) >= maxTOCEntries {
			break
		}
		if i, fragment, ok := p.resolveSpine(ncx, target.Content.Source, index); ok {
			if text := strings.TrimSpace(target.Label); text != "" {
				landmarks = append(landmarks, TOCEntry{
					Label:    text,
					Index:    i,
					Fragment: fragment,
					Type:     strings.TrimSpace(target.Class),
				})
			}
		}
	}
	return toc, landmarks, pageList
}

func (p *Publication) guideLandmarks(guide []rawGuideRef, index map[string]int) []TOCEntry {
	var entries []TOCEntry
	for _, ref := range guide {
		if len(entries) >= maxTOCEntries {
			break
		}
		i, fragment, ok := p.resolveSpine(p.root, ref.Href, index)
		if !ok {
			continue
		}
		typ := strings.TrimSpace(ref.Type)
		label := strings.TrimSpace(ref.Title)
		if label == "" {
			label = typ
		}
		if label == "" {
			continue
		}
		entries = append(entries, TOCEntry{Label: label, Index: i, Fragment: fragment, Type: typ})
	}
	return entries
}
