package core

import (
	"strconv"
	"time"
)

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

// TextChunk is one indexable unit of a book's full text: a chapter
// for EPUB, a page for PDF. ID carries the navigation index.
type TextChunk struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Text string `json:"text"`
}

// SearchHit is a full-text match inside a book.
type SearchHit struct {
	Book    Book   `json:"book"`
	ChunkID string `json:"chunkId"`
	Snippet string `json:"snippet"`
	CFI     string `json:"cfi,omitempty"`
}

// Index returns the navigation index carried by the chunk: the spine
// index for EPUB, the page index for PDF.
func (h SearchHit) Index() int {
	i, _ := strconv.Atoi(h.ChunkID)
	return i
}

type Bookmark struct {
	ID        string    `json:"id"`
	BookID    string    `json:"bookId"`
	Locator   Locator   `json:"locator"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"createdAt"`
}

// Annotation is a highlight/note anchored at a locator. Until the
// untrusted WebView can report a text selection (no JS→Go bridge),
// annotations anchor a whole chapter/page and Text stays empty.
type Annotation struct {
	ID        string    `json:"id"`
	BookID    string    `json:"bookId"`
	Locator   Locator   `json:"locator"`
	Color     string    `json:"color"`
	Text      string    `json:"text,omitempty"`
	Note      string    `json:"note"`
	Source    string    `json:"source,omitempty"` // "ai" for generated summaries/notes
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Shelf is a named grouping of books on the bookshelf. A book may sit
// in several shelves; shelf_items rows carry their own entity ID for
// sync (shelfID + ":" + bookID).
type Shelf struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Position  int       `json:"position,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// Conversation is a synced AI chat session, optionally tied to a book.
type Conversation struct {
	ID        string    `json:"id"`
	BookID    string    `json:"bookId,omitempty"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
}

// Citation links an assistant answer to the sections used as RAG
// context. ChunkID is the navigation index of the cited section.
type Citation struct {
	ChunkID string `json:"chunkId"`
	Title   string `json:"title,omitempty"`
	CFI     string `json:"cfi,omitempty"`
}

// Message is one turn in a conversation.
type Message struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversationId"`
	Role           string     `json:"role"`
	Content        string     `json:"content"`
	Citations      []Citation `json:"citations,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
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

// AccessibilityInfo is the EPUB accessibility metadata exposed in book info.
type AccessibilityInfo struct {
	AccessModes           []string `json:"accessModes,omitempty"`
	AccessModeSufficient  []string `json:"accessModeSufficient,omitempty"`
	AccessibilityFeatures []string `json:"accessibilityFeatures,omitempty"`
	AccessibilityHazards  []string `json:"accessibilityHazards,omitempty"`
	AccessibilitySummary  string   `json:"accessibilitySummary,omitempty"`
	ConformsTo            []string `json:"conformsTo,omitempty"`
	CertifiedBy           []string `json:"certifiedBy,omitempty"`
	CertifierCredential   []string `json:"certifierCredential,omitempty"`
	CertifierReport       []string `json:"certifierReport,omitempty"`
	AccessibilityAPI      []string `json:"accessibilityAPI,omitempty"`
	AccessibilityControl  []string `json:"accessibilityControl,omitempty"`
}

// BookInfo is the book-details payload shown in the info dialog.
type BookInfo struct {
	Book          Book              `json:"book"`
	Language      string            `json:"language,omitempty"`
	Identifier    string            `json:"identifier,omitempty"`
	Publisher     string            `json:"publisher,omitempty"`
	Description   string            `json:"description,omitempty"`
	Series        string            `json:"series,omitempty"`
	SeriesIndex   string            `json:"seriesIndex,omitempty"`
	Subjects      []string          `json:"subjects,omitempty"`
	Date          string            `json:"date,omitempty"`
	Chapters      int               `json:"chapters,omitempty"`
	Accessibility AccessibilityInfo `json:"accessibility"`
}

// ReadingStat is accumulated local-only reading time for a book.
type ReadingStat struct {
	BookID  string
	Seconds int64
	Days    int
}
