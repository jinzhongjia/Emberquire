// Package export renders a book's annotations and bookmarks as a
// Markdown digest or structured JSON. Markdown entries carry a
// reader://open deep link pointing back to the saved position.
package export

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/store"
)

func positionText(loc core.Locator) string {
	switch loc.Kind {
	case "pdf":
		return fmt.Sprintf("第 %d 页", loc.Page+1)
	default:
		return fmt.Sprintf("第 %d 节", loc.SpineIndex+1)
	}
}

func chunkID(loc core.Locator) string {
	if loc.Kind == "pdf" {
		return strconv.Itoa(loc.Page)
	}
	return strconv.Itoa(loc.SpineIndex)
}

func sectionTitle(paths map[string]string, loc core.Locator) string {
	title := strings.TrimSpace(paths[chunkID(loc)])
	if title == positionText(loc) {
		return ""
	}
	return title
}

func locationText(loc core.Locator, section string) string {
	base := positionText(loc)
	if section != "" {
		return section + "（" + base + "）"
	}
	return base
}

func deepLink(bookID string, loc core.Locator) string {
	query := url.Values{}
	query.Set("book", bookID)
	if loc.Kind == "pdf" {
		query.Set("page", strconv.Itoa(loc.Page))
	} else {
		query.Set("spine", strconv.Itoa(loc.SpineIndex))
	}
	if loc.CFI != "" {
		query.Set("cfi", loc.CFI)
	}
	return "reader://open?" + query.Encode()
}

func sectionPaths(ctx context.Context, s *store.Store, bookID string) map[string]string {
	paths, err := s.SectionPaths(ctx, bookID)
	if err != nil {
		return map[string]string{}
	}
	return paths
}

// BookmarkJSON and NoteJSON mirror the exported Markdown sections with
// stable JSON field names for Obsidian/Notion style consumers.
type BookmarkJSON struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Section   string    `json:"section,omitempty"`
	Location  string    `json:"location"`
	CFI       string    `json:"cfi,omitempty"`
	Percent   float64   `json:"percent"`
	Link      string    `json:"link"`
	CreatedAt time.Time `json:"createdAt"`
}

type NoteJSON struct {
	ID        string    `json:"id"`
	Section   string    `json:"section,omitempty"`
	Location  string    `json:"location"`
	CFI       string    `json:"cfi,omitempty"`
	Link      string    `json:"link"`
	Color     string    `json:"color,omitempty"`
	Text      string    `json:"text,omitempty"`
	Note      string    `json:"note"`
	Source    string    `json:"source,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type BookJSON struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	Author    string         `json:"author,omitempty"`
	Bookmarks []BookmarkJSON `json:"bookmarks"`
	Notes     []NoteJSON     `json:"notes"`
}

// Notes builds a Markdown digest of the book's bookmarks and notes.
func Notes(ctx context.Context, s *store.Store, book core.Book) (string, error) {
	marks, err := s.Bookmarks(ctx, book.ID)
	if err != nil {
		return "", err
	}
	anns, err := s.Annotations(ctx, book.ID)
	if err != nil {
		return "", err
	}
	paths := sectionPaths(ctx, s, book.ID)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", book.Title)
	if book.Author != "" {
		fmt.Fprintf(&b, "作者：%s\n\n", book.Author)
	}
	fmt.Fprintf(&b, "> 导出自 Emberquire\n\n")
	if len(marks) > 0 {
		b.WriteString("## 书签\n\n")
		for _, m := range marks {
			section := sectionTitle(paths, m.Locator)
			pos := locationText(m.Locator, section)
			label := strings.TrimSpace(m.Label)
			entry := pos
			if label != "" && label != section && label != pos {
				entry = label + " · " + pos
			}
			fmt.Fprintf(&b, "- %s（%.0f%%） · [打开](%s)\n", entry, m.Locator.Percent*100, deepLink(book.ID, m.Locator))
		}
		b.WriteString("\n")
	}
	if len(anns) > 0 {
		b.WriteString("## 笔记\n\n")
		for _, a := range anns {
			section := sectionTitle(paths, a.Locator)
			pos := locationText(a.Locator, section)
			heading := pos + " · " + a.CreatedAt.Format("2006-01-02 15:04")
			if a.Source == "ai" {
				heading += " · AI"
			}
			fmt.Fprintf(&b, "### %s\n\n", heading)
			fmt.Fprintf(&b, "位置：[打开](%s)\n\n", deepLink(book.ID, a.Locator))
			if a.Text != "" {
				fmt.Fprintf(&b, "> %s\n\n", strings.ReplaceAll(strings.TrimSpace(a.Text), "\n", "\n> "))
			}
			if a.Note != "" {
				fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(a.Note))
			}
		}
	}
	if len(marks) == 0 && len(anns) == 0 {
		b.WriteString("（暂无书签或笔记）\n")
	}
	return b.String(), nil
}

// All concatenates the digests of every book that has any marks.
func All(ctx context.Context, s *store.Store, books []core.Book) (string, error) {
	var out strings.Builder
	for _, book := range books {
		data, err := Notes(ctx, s, book)
		if err != nil {
			return "", err
		}
		if strings.Contains(data, "（暂无书签或笔记）") {
			continue
		}
		out.WriteString(data)
		out.WriteString("\n---\n\n")
	}
	if out.Len() == 0 {
		return "", nil
	}
	return out.String(), nil
}

// JSON builds a structured export for one book, including entries even
// when it has no marks.
func JSON(ctx context.Context, s *store.Store, book core.Book) ([]byte, error) {
	data, err := bookJSON(ctx, s, book)
	if err != nil {
		return nil, err
	}
	return encodeJSON(data)
}

func bookJSON(ctx context.Context, s *store.Store, book core.Book) (BookJSON, error) {
	out := BookJSON{ID: book.ID, Title: book.Title, Author: book.Author, Bookmarks: []BookmarkJSON{}, Notes: []NoteJSON{}}
	marks, err := s.Bookmarks(ctx, book.ID)
	if err != nil {
		return out, err
	}
	anns, err := s.Annotations(ctx, book.ID)
	if err != nil {
		return out, err
	}
	paths := sectionPaths(ctx, s, book.ID)
	for _, m := range marks {
		section := sectionTitle(paths, m.Locator)
		label := strings.TrimSpace(m.Label)
		if label == "" {
			label = locationText(m.Locator, section)
		}
		out.Bookmarks = append(out.Bookmarks, BookmarkJSON{
			ID: m.ID, Label: label, Section: section, Location: positionText(m.Locator),
			CFI: m.Locator.CFI, Percent: m.Locator.Percent, Link: deepLink(book.ID, m.Locator), CreatedAt: m.CreatedAt,
		})
	}
	for _, a := range anns {
		section := sectionTitle(paths, a.Locator)
		out.Notes = append(out.Notes, NoteJSON{
			ID: a.ID, Section: section, Location: positionText(a.Locator),
			CFI: a.Locator.CFI, Link: deepLink(book.ID, a.Locator), Color: a.Color, Text: a.Text, Note: a.Note, Source: a.Source,
			CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		})
	}
	return out, nil
}

// AllJSON serializes every book that has bookmarks or notes as a JSON
// array.
func AllJSON(ctx context.Context, s *store.Store, books []core.Book) ([]byte, error) {
	out := []BookJSON{}
	for _, book := range books {
		data, err := bookJSON(ctx, s, book)
		if err != nil {
			return nil, err
		}
		if len(data.Bookmarks) == 0 && len(data.Notes) == 0 {
			continue
		}
		out = append(out, data)
	}
	return encodeJSON(out)
}

func encodeJSON(value any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
