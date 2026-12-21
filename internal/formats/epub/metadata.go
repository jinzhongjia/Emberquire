package epub

import (
	"sort"
	"strconv"
	"strings"
)

// Metadata is the bibliographic metadata extracted from the package document.
type Metadata struct {
	Title       string
	Titles      []TitleEntry
	Author      string
	Authors     []string
	Creators    []CreatorEntry
	Language    string
	Languages   []string
	Identifier  string
	Identifiers []IdentifierEntry
	Publisher   string
	Description string
	Subjects    []string
	Date        string
	Modified    string
	Series      string
	SeriesIndex string
	// MediaActiveClass is the media:active-class hint from the package
	// document (used for media-overlay highlight styling).
	MediaActiveClass string
	Accessibility    AccessibilityMetadata
}

// AccessibilityMetadata is the EPUB accessibility metadata carried by
// schema:accessMode, schema:accessModeSufficient, schema:accessibilityFeature,
// schema:accessibilityHazard, schema:accessibilitySummary,
// dcterms:conformsTo and the a11y:* certification properties.
type AccessibilityMetadata struct {
	AccessModes           []string
	AccessModeSufficient  []string
	AccessibilityFeatures []string
	AccessibilityHazards  []string
	AccessibilitySummary  string
	ConformsTo            []string
	CertifiedBy           []string
	CertifierCredential   []string
	CertifierReport       []string
	AccessibilityAPI      []string
	AccessibilityControl  []string
}

type metadataCollector struct {
	accessModes      []string
	sufficient       []string
	features         []string
	hazards          []string
	summaries        []string
	conformsTo       []string
	certifiedBy      []string
	credentials      []string
	reports          []string
	accessibilityAPI []string
	controls         []string
}

func (c *metadataCollector) addProperty(property, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	local := strings.ToLower(strings.TrimSpace(property))
	switch local {
	case "schema:accessmode", "accessmode":
		c.accessModes = appendUniqueFold(c.accessModes, value)
	case "schema:accessmodesufficient", "accessmodesufficient":
		c.sufficient = appendUniqueFold(c.sufficient, value)
	case "schema:accessibilityfeature", "accessibilityfeature":
		c.features = appendUniqueFold(c.features, value)
	case "schema:accessibilityhazard", "accessibilityhazard":
		c.hazards = appendUniqueFold(c.hazards, value)
	case "schema:accessibilitysummary", "accessibilitysummary":
		c.summaries = append(c.summaries, value)
	case "dcterms:conformsto", "conformsto", "schema:conformsto":
		c.conformsTo = appendUniqueFold(c.conformsTo, value)
	case "a11y:certifiedby", "certifiedby":
		c.certifiedBy = append(c.certifiedBy, value)
	case "a11y:certifiercredential", "certifiercredential":
		c.credentials = append(c.credentials, value)
	case "a11y:certifierreport", "certifierreport":
		c.reports = append(c.reports, value)
	case "schema:accessibilityapi", "accessibilityapi":
		c.accessibilityAPI = appendUniqueFold(c.accessibilityAPI, value)
	case "schema:accessibilitycontrol", "accessibilitycontrol":
		c.controls = appendUniqueFold(c.controls, value)
	}
}

func (c *metadataCollector) result() AccessibilityMetadata {
	return AccessibilityMetadata{
		AccessModes:           c.accessModes,
		AccessModeSufficient:  c.sufficient,
		AccessibilityFeatures: c.features,
		AccessibilityHazards:  c.hazards,
		AccessibilitySummary:  strings.Join(c.summaries, "\n"),
		ConformsTo:            c.conformsTo,
		CertifiedBy:           c.certifiedBy,
		CertifierCredential:   c.credentials,
		CertifierReport:       c.reports,
		AccessibilityAPI:      c.accessibilityAPI,
		AccessibilityControl:  c.controls,
	}
}

func appendUniqueFold(list []string, value string) []string {
	for _, existing := range list {
		if strings.EqualFold(existing, value) {
			return list
		}
	}
	return append(list, value)
}

func splitList(value string) []string {
	value = strings.ReplaceAll(value, "，", ",")
	parts := strings.Split(value, ",")
	var out []string
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return []string{strings.TrimSpace(value)}
	}
	return out
}

// TitleEntry is one dc:title with its EPUB3 refinement metadata.
type TitleEntry struct {
	Value      string
	Type       string
	FileAs     string
	DisplaySeq int
}

// CreatorEntry is one dc:creator with its EPUB3 refinement metadata.
type CreatorEntry struct {
	Name       string
	Role       string
	FileAs     string
	DisplaySeq int
}

// IdentifierEntry is one dc:identifier.
type IdentifierEntry struct {
	ID     string
	Scheme string
	Value  string
}

type collectionMeta struct {
	name  string
	typ   string
	index string
}

func parseDisplaySeq(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func buildMetadata(doc *packageDocument) Metadata {
	md := Metadata{}
	titleByID := make(map[string]int)
	for _, raw := range doc.Metadata.Titles {
		value := strings.TrimSpace(raw.Value)
		if value == "" {
			continue
		}
		entry := TitleEntry{Value: value}
		if raw.ID != "" {
			titleByID[raw.ID] = len(md.Titles)
		}
		md.Titles = append(md.Titles, entry)
	}
	creatorByID := make(map[string]int)
	for _, raw := range doc.Metadata.Creators {
		name := strings.TrimSpace(raw.Value)
		if name == "" {
			continue
		}
		entry := CreatorEntry{Name: name}
		if raw.ID != "" {
			creatorByID[raw.ID] = len(md.Creators)
		}
		md.Creators = append(md.Creators, entry)
	}
	var collections []collectionMeta
	collectionByID := make(map[string]int)
	for _, meta := range doc.Metadata.Metas {
		if strings.TrimSpace(meta.Property) != "belongs-to-collection" {
			continue
		}
		name := strings.TrimSpace(meta.Value)
		if name == "" {
			continue
		}
		collection := collectionMeta{name: name}
		if meta.ID != "" {
			collectionByID[meta.ID] = len(collections)
		}
		collections = append(collections, collection)
	}
	for _, meta := range doc.Metadata.Metas {
		property := strings.TrimSpace(meta.Property)
		if meta.Refines == "" || property == "" {
			continue
		}
		id := strings.TrimPrefix(strings.TrimSpace(meta.Refines), "#")
		value := strings.TrimSpace(meta.Value)
		if index, ok := titleByID[id]; ok {
			switch property {
			case "title-type":
				md.Titles[index].Type = value
			case "file-as":
				md.Titles[index].FileAs = value
			case "display-seq":
				md.Titles[index].DisplaySeq = parseDisplaySeq(value)
			}
		}
		if index, ok := creatorByID[id]; ok {
			switch property {
			case "role":
				md.Creators[index].Role = value
			case "file-as":
				md.Creators[index].FileAs = value
			case "display-seq":
				md.Creators[index].DisplaySeq = parseDisplaySeq(value)
			}
		}
		if index, ok := collectionByID[id]; ok {
			switch property {
			case "collection-type":
				collections[index].typ = value
			case "group-position":
				collections[index].index = value
			}
		}
	}
	md.Title = chooseMainTitle(md.Titles)
	md.Authors = chooseAuthors(md.Creators)
	md.Author = strings.Join(md.Authors, ", ")

	for _, raw := range doc.Metadata.Languages {
		if value := strings.TrimSpace(raw); value != "" {
			md.Languages = append(md.Languages, value)
		}
	}
	if len(md.Languages) > 0 {
		md.Language = md.Languages[0]
	}
	for _, raw := range doc.Metadata.Identifiers {
		value := strings.TrimSpace(raw.Value)
		if value == "" {
			continue
		}
		md.Identifiers = append(md.Identifiers, IdentifierEntry{
			ID:     strings.TrimSpace(raw.ID),
			Scheme: strings.TrimSpace(raw.Scheme),
			Value:  value,
		})
	}
	uniqueID := strings.TrimSpace(doc.UniqueIdentifier)
	for _, identifier := range md.Identifiers {
		if uniqueID != "" && identifier.ID == uniqueID {
			md.Identifier = identifier.Value
			break
		}
	}
	if md.Identifier == "" && len(md.Identifiers) > 0 {
		md.Identifier = md.Identifiers[0].Value
	}
	for _, raw := range doc.Metadata.Publishers {
		if value := strings.TrimSpace(raw); value != "" {
			md.Publisher = value
			break
		}
	}
	for _, raw := range doc.Metadata.Descriptions {
		if value := strings.TrimSpace(raw); value != "" {
			md.Description = value
			break
		}
	}
	for _, raw := range doc.Metadata.Subjects {
		if value := strings.TrimSpace(raw); value != "" {
			md.Subjects = append(md.Subjects, value)
		}
	}
	for _, raw := range doc.Metadata.Dates {
		if value := strings.TrimSpace(raw.Value); value != "" {
			md.Date = value
			break
		}
	}
	for _, meta := range doc.Metadata.Metas {
		if strings.TrimSpace(meta.Property) == "dcterms:modified" {
			if value := strings.TrimSpace(meta.Value); value != "" {
				md.Modified = value
				break
			}
		}
	}

	var chosen *collectionMeta
	for i := range collections {
		if collections[i].typ == "" || strings.EqualFold(collections[i].typ, "series") {
			chosen = &collections[i]
			break
		}
	}
	if chosen == nil && len(collections) > 0 {
		chosen = &collections[0]
	}
	if chosen != nil {
		md.Series = chosen.name
		md.SeriesIndex = chosen.index
	}
	for _, meta := range doc.Metadata.Metas {
		name := strings.TrimSpace(meta.Name)
		content := strings.TrimSpace(meta.Content)
		switch name {
		case "calibre:series":
			if md.Series == "" {
				md.Series = content
			}
		case "calibre:series_index":
			if md.SeriesIndex == "" {
				md.SeriesIndex = content
			}
		}
	}
	var acc metadataCollector
	for _, meta := range doc.Metadata.Metas {
		if strings.TrimSpace(meta.Refines) != "" {
			continue
		}
		property := strings.TrimSpace(meta.Property)
		value := strings.TrimSpace(meta.Value)
		if property == "" {
			property = strings.TrimSpace(meta.Name)
			if value == "" {
				value = strings.TrimSpace(meta.Content)
			}
		} else if value == "" {
			value = strings.TrimSpace(meta.Content)
		}
		switch strings.ToLower(property) {
		case "media:active-class":
			if md.MediaActiveClass == "" {
				md.MediaActiveClass = value
			}
		case "media:playback-active-class":
			// Accepted as valid metadata; playback highlighting uses
			// media:active-class and the theme accent.
		default:
			acc.addProperty(property, value)
		}
	}
	md.Accessibility = acc.result()
	return md
}

func chooseMainTitle(titles []TitleEntry) string {
	best := -1
	for i, title := range titles {
		if !strings.EqualFold(title.Type, "main") {
			continue
		}
		if best < 0 || seqLess(title.DisplaySeq, titles[best].DisplaySeq) {
			best = i
		}
	}
	if best >= 0 {
		return titles[best].Value
	}
	for i, title := range titles {
		if title.DisplaySeq <= 0 {
			continue
		}
		if best < 0 || titles[best].DisplaySeq == 0 || title.DisplaySeq < titles[best].DisplaySeq {
			best = i
		}
	}
	if best >= 0 {
		return titles[best].Value
	}
	if len(titles) > 0 {
		return titles[0].Value
	}
	return ""
}

func chooseAuthors(creators []CreatorEntry) []string {
	hasAuthorRole := false
	for _, creator := range creators {
		switch strings.ToLower(creator.Role) {
		case "aut", "author":
			hasAuthorRole = true
		}
	}
	var selected []CreatorEntry
	for _, creator := range creators {
		if hasAuthorRole {
			switch strings.ToLower(creator.Role) {
			case "", "aut", "author":
			default:
				continue
			}
		}
		selected = append(selected, creator)
	}
	if len(selected) == 0 {
		selected = append(selected, creators...)
	}
	sort.SliceStable(selected, func(i, j int) bool {
		return seqLess(selected[i].DisplaySeq, selected[j].DisplaySeq)
	})
	authors := make([]string, 0, len(selected))
	for _, creator := range selected {
		authors = append(authors, creator.Name)
	}
	return authors
}

func seqLess(a, b int) bool {
	switch {
	case a > 0 && b > 0:
		return a < b
	case a > 0 && b == 0:
		return true
	default:
		return false
	}
}
