// Package export renders a book's annotations and bookmarks as a
// Markdown document the user can save anywhere.
package export

import (
	"context"
	"fmt"
	"strings"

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
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", book.Title)
	if book.Author != "" {
		fmt.Fprintf(&b, "作者：%s\n\n", book.Author)
	}
	fmt.Fprintf(&b, "> 导出自 Emberquire\n\n")
	if len(marks) > 0 {
		b.WriteString("## 书签\n\n")
		for _, m := range marks {
			label := m.Label
			if label == "" {
				label = positionText(m.Locator)
			}
			fmt.Fprintf(&b, "- %s（%s，%.0f%%）\n", label, positionText(m.Locator), m.Locator.Percent*100)
		}
		b.WriteString("\n")
	}
	if len(anns) > 0 {
		b.WriteString("## 笔记\n\n")
		for _, a := range anns {
			fmt.Fprintf(&b, "### %s · %s\n\n", positionText(a.Locator), a.CreatedAt.Format("2006-01-02 15:04"))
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
