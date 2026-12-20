package ui

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/store"
	"emberquire/locales"
	"github.com/egoist/mygo/ui"
)

func TestCatalogLanguages(t *testing.T) {
	langs := locales.Catalog.Languages()
	if !slices.Contains(langs, "en") || !slices.Contains(langs, "zh-Hans") {
		t.Fatalf("expected en and zh-Hans in %v", langs)
	}
}

func TestEnglishAndChineseViews(t *testing.T) {
	// Library English
	lib := sampleLibraryApp(t)
	tt := ui.NewTester(lib.view, 1180, 760)
	tt.SetLocale("en")
	tt.Frame()
	for _, want := range []string{"All Books", "Collections", "Continue Reading", "Import Books", "6 books", "Reading Stats"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English library string %q in %v", want, tt.Texts())
		}
	}

	// Reader English
	rdr := sampleReaderApp("light", "toc", true)
	tt = ui.NewTester(rdr.view, 1180, 760)
	tt.SetLocale("en")
	tt.Frame()
	for _, want := range []string{"Library", "Contents", "Font Size", "Appearance", "Theme: Light", "Font", "Line Height"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English reader string %q in %v", want, tt.Texts())
		}
	}

	// Settings English & Chinese switching
	acct := sampleLibraryApp(t)
	acct.screen = "account"
	tt = ui.NewTester(acct.view, 1180, 760)
	tt.SetLocale("en")
	tt.Frame()
	for _, want := range []string{"Settings & Sync", "Appearance & Language", "Language", "System Default", "Cloud Sync Account", "AI Reading Assistant (Optional)"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English settings string %q in %v", want, tt.Texts())
		}
	}
	tt.SetLocale("zh-Hans")
	tt.Frame()
	for _, want := range []string{"设置与同步", "外观与语言", "语言", "跟随系统", "云同步账号"} {
		if !tt.HasText(want) {
			t.Fatalf("missing Chinese settings string %q in %v", want, tt.Texts())
		}
	}
}

func TestSetLanguagePersists(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := &App{storage: st, ctx: context.Background()}
	a.setLanguage("en")
	if a.lang != "en" {
		t.Fatalf("lang = %q", a.lang)
	}
	got, err := st.Setting(context.Background(), "ui.language")
	if err != nil || got != "en" {
		t.Fatalf("persisted ui.language = %q, err=%v", got, err)
	}
	// Confirm dialog uses active language override immediately.
	a.deleteBook(core.Book{ID: "b1", Title: "Dune"})
	tt := ui.NewTester(a.view, 1080, 720)
	for _, want := range []string{`Delete "Dune"?`, "Cancel", "Delete"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	// Reset to system default.
	a.setLanguage("")
	if a.lang != "" {
		t.Fatalf("expected empty lang, got %q", a.lang)
	}
	// Unknown language tags are ignored.
	a.setLanguage("xx-UNKNOWN")
	if a.lang != "" {
		t.Fatalf("unexpected unknown lang accepted: %q", a.lang)
	}
}
