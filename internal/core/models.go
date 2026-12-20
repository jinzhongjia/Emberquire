package core

import "time"

type Book struct {
	ID      string    `json:"id"`
	Hash    string    `json:"hash"`
	Format  string    `json:"format"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	Title   string    `json:"title"`
	Author  string    `json:"author"`
	Cover   string    `json:"cover,omitempty"`
	AddedAt time.Time `json:"addedAt"`
}

type Bookmark struct {
	ID        string    `json:"id"`
	BookID    string    `json:"bookId"`
	Locator   Locator   `json:"locator"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"createdAt"`
}

type Locator struct {
	Kind       string  `json:"kind"`
	CFI        string  `json:"cfi,omitempty"`
	Href       string  `json:"href,omitempty"`
	SpineIndex int     `json:"spineIndex,omitempty"`
	Page       int     `json:"page,omitempty"`
	X          float64 `json:"x,omitempty"`
	Y          float64 `json:"y,omitempty"`
	Percent    float64 `json:"percent"`
}

type Anchor struct {
	Kind string      `json:"kind"`
	EPUB *EPUBAnchor `json:"epub,omitempty"`
	PDF  *PDFAnchor  `json:"pdf,omitempty"`
}

type EPUBAnchor struct {
	CFI        string   `json:"cfi"`
	SpineIndex int      `json:"spine"`
	Quote      QuoteSel `json:"quote"`
}

type PDFAnchor struct {
	Page      int        `json:"page"`
	Rects     []NormRect `json:"rects"`
	CharStart int        `json:"charStart"`
	CharEnd   int        `json:"charEnd"`
	Quote     QuoteSel   `json:"quote"`
}

type NormRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type QuoteSel struct {
	Exact  string `json:"exact"`
	Prefix string `json:"prefix"`
	Suffix string `json:"suffix"`
}
