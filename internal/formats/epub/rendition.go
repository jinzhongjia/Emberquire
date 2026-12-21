package epub

import "strings"

// Rendition holds the global EPUB3 rendition properties and the spine page
// progression direction. Per-item overrides live on SpineItem.
type Rendition struct {
	Layout                   string
	Orientation              string
	Spread                   string
	Flow                     string
	Viewport                 string
	PageProgressionDirection string
}

// SpineItem is one itemref in reading order with its resolved resource and
// effective rendition settings.
type SpineItem struct {
	Path        string
	MediaType   string
	Linear      bool
	Properties  []string
	Layout      string
	Orientation string
	Spread      string
	Flow        string
	Viewport    string
	PageSpread  string
	// CFI package path metadata for the itemref.
	ItemRefID   string
	SpineStep   int
	ItemRefStep int
}

// ManifestItem is one manifest entry, including fallback and media overlay
// references.
type ManifestItem struct {
	ID           string
	Href         string
	Path         string
	MediaType    string
	Properties   []string
	Fallback     string
	MediaOverlay string
}

func parseRendition(doc *packageDocument) Rendition {
	rendition := Rendition{
		PageProgressionDirection: strings.TrimSpace(doc.Spine.PageProgressionDirection),
	}
	for _, meta := range doc.Metadata.Metas {
		if strings.TrimSpace(meta.Refines) != "" {
			continue
		}
		property := strings.TrimSpace(meta.Property)
		value := strings.TrimSpace(meta.Value)
		if property == "" {
			property = strings.TrimSpace(meta.Name)
			value = strings.TrimSpace(meta.Content)
		} else if value == "" {
			value = strings.TrimSpace(meta.Content)
		}
		if value == "" {
			continue
		}
		switch property {
		case "rendition:layout":
			rendition.Layout = value
		case "rendition:orientation":
			rendition.Orientation = value
		case "rendition:spread":
			rendition.Spread = value
		case "rendition:flow":
			rendition.Flow = value
		case "rendition:viewport":
			rendition.Viewport = value
		}
	}
	return rendition
}

// EffectiveLayout resolves the spine item's layout: an itemref override or
// the global rendition:layout when present, otherwise reflowable.
func (item SpineItem) EffectiveLayout() string {
	if strings.EqualFold(strings.TrimSpace(item.Layout), "pre-paginated") {
		return "pre-paginated"
	}
	return "reflowable"
}

// EffectiveSpread resolves the spine item's rendition:spread, defaulting to
// auto when unset or unrecognized.
func (item SpineItem) EffectiveSpread() string {
	switch value := strings.ToLower(strings.TrimSpace(item.Spread)); value {
	case "none", "landscape", "portrait", "both", "auto":
		return value
	}
	return "auto"
}

func applySpineProperties(item *SpineItem, properties []string) {
	for _, property := range properties {
		switch {
		case strings.HasPrefix(property, "rendition:layout-"):
			if value := strings.TrimPrefix(property, "rendition:layout-"); value != "" {
				item.Layout = value
			}
		case strings.HasPrefix(property, "rendition:orientation-"):
			if value := strings.TrimPrefix(property, "rendition:orientation-"); value != "" {
				item.Orientation = value
			}
		case strings.HasPrefix(property, "rendition:spread-"):
			if value := strings.TrimPrefix(property, "rendition:spread-"); value != "" {
				item.Spread = value
			}
		case strings.HasPrefix(property, "rendition:flow-"):
			if value := strings.TrimPrefix(property, "rendition:flow-"); value != "" {
				item.Flow = value
			}
		case strings.HasPrefix(property, "rendition:viewport-"):
			if value := strings.TrimPrefix(property, "rendition:viewport-"); value != "" {
				item.Viewport = value
			}
		case strings.HasPrefix(property, "page-spread-"):
			switch value := strings.TrimPrefix(property, "page-spread-"); value {
			case "left", "right", "center":
				item.PageSpread = value
			}
		}
	}
}
