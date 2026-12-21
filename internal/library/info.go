package library

import (
	"context"

	"emberquire/internal/core"
	"emberquire/internal/formats/epub"
)

// BookInfo reads display metadata (including EPUB accessibility metadata)
// for the book info dialog.
func (l *Library) BookInfo(ctx context.Context, id string) (core.BookInfo, error) {
	book, err := l.store.Book(ctx, id)
	if err != nil {
		return core.BookInfo{}, err
	}
	info := core.BookInfo{Book: book}
	if book.Path == "" {
		// Cloud-only book: only local bibliographic fields are available
		// until it is downloaded.
		return info, nil
	}
	if book.Format != "epub" {
		return info, nil
	}
	_, file, err := l.OpenBook(ctx, id)
	if err != nil {
		return info, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return info, err
	}
	pub, err := epub.Open(file, st.Size())
	if err != nil {
		return info, err
	}
	md := pub.Metadata
	info.Language = md.Language
	info.Identifier = md.Identifier
	info.Publisher = md.Publisher
	info.Description = md.Description
	info.Series = md.Series
	info.SeriesIndex = md.SeriesIndex
	info.Subjects = md.Subjects
	info.Date = md.Date
	info.Chapters = len(pub.Spine)
	acc := md.Accessibility
	info.Accessibility = core.AccessibilityInfo{
		AccessModes:           acc.AccessModes,
		AccessModeSufficient:  acc.AccessModeSufficient,
		AccessibilityFeatures: acc.AccessibilityFeatures,
		AccessibilityHazards:  acc.AccessibilityHazards,
		AccessibilitySummary:  acc.AccessibilitySummary,
		ConformsTo:            acc.ConformsTo,
		CertifiedBy:           acc.CertifiedBy,
		CertifierCredential:   acc.CertifierCredential,
		CertifierReport:       acc.CertifierReport,
		AccessibilityAPI:      acc.AccessibilityAPI,
		AccessibilityControl:  acc.AccessibilityControl,
	}
	return info, nil
}
