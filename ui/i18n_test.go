package ui

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"emberquire/internal/core"
	"emberquire/internal/store"
	"emberquire/locales"
	s "github.com/egoist/mygo/style"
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
	tt := ui.NewTester(func() { reactive(lib.view) }, 1180, 760)
	tt.SetLocale("en")
	frame(tt)
	for _, want := range []string{"All Books", "Collections", "Continue Reading", "Import Books", "6 books", "Reading Stats"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English library string %q in %v", want, tt.Texts())
		}
	}

	// Reader English
	rdr := sampleReaderApp("light", "toc", true)
	tt = ui.NewTester(func() { reactive(rdr.view) }, 1180, 760)
	tt.SetLocale("en")
	frame(tt)
	for _, want := range []string{"Library", "Contents", "Font Size", "Appearance", "Theme: Light", "Font", "Line Height"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English reader string %q in %v", want, tt.Texts())
		}
	}

	// Settings English & Chinese switching
	acct := sampleLibraryApp(t)
	acct.screen = "account"
	tt = ui.NewTester(func() { reactive(acct.view) }, 1180, 760)
	tt.SetLocale("en")
	frame(tt)
	for _, want := range []string{"Settings & Sync", "Appearance & Language", "Language", "System Default", "Cloud Sync Account", "AI Reading Assistant (Optional)"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English settings string %q in %v", want, tt.Texts())
		}
	}
	tt.SetLocale("zh-Hans")
	frame(tt)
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
	tt := ui.NewTester(func() { reactive(a.view) }, 1080, 720)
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

func TestAppearanceAndAccentControls(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Sidebar shows clear Settings entry in both languages.
	lib := sampleLibraryApp(t)
	tt := ui.NewTester(func() { reactive(lib.view) }, 1180, 760)
	if !tt.HasText("设置") {
		t.Fatalf("missing zh-Hans Settings label in sidebar: %v", tt.Texts())
	}
	tt.SetLocale("en")
	frame(tt)
	if !tt.HasText("Settings") {
		t.Fatalf("missing en Settings label in sidebar: %v", tt.Texts())
	}

	// Theme & accent persist locally and update emberTheme immediately.
	a := &App{storage: st, ctx: context.Background(), screen: "account"}
	a.setAppTheme("dark")
	a.setAppAccent("ember")
	if got, _ := st.Setting(context.Background(), "ui.theme"); got != "dark" {
		t.Fatalf("persisted ui.theme = %q", got)
	}
	if got, _ := st.Setting(context.Background(), "ui.accent"); got != "ember" {
		t.Fatalf("persisted ui.accent = %q", got)
	}
	a.setAppTheme("invalid")
	a.setAppAccent("invalid")
	if a.appTheme != "dark" || a.appAccent != "ember" {
		t.Fatalf("invalid values accepted: theme=%q accent=%q", a.appTheme, a.appAccent)
	}

	var gotDark bool
	var gotAccent s.Color
	tt = ui.NewTester(func() {
		c := ui.Current()
		th := emberTheme(a.appTheme, a.appAccent)
		c.SetTheme(th)
		gotDark = th.Dark
		gotAccent = th.Accent
		a.accountView()
	}, 1180, 760)
	if !gotDark {
		t.Fatal("expected dark theme override to apply")
	}
	wantEmber, _ := resolveAccentColor("ember", true)
	if gotAccent != wantEmber {
		t.Fatalf("accent = %v, want %v", gotAccent, wantEmber)
	}
	for _, want := range []string{"外观与语言", "外观", "强调色", "语言", "浅色", "深色"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	tt.SetLocale("en")
	frame(tt)
	for _, want := range []string{"Appearance & Language", "Appearance", "Accent Color", "Language", "Light", "Dark"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English %q in %v", want, tt.Texts())
		}
	}
}

func TestSettingsAppearanceAndLanguageClick(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := &App{storage: st, ctx: context.Background(), screen: "account"}
	tt := ui.NewTester(func() { reactive(a.view) }, 1180, 760)

	// Toggle appearance modes via clicks.
	if err := tt.Click("深色"); err != nil {
		t.Fatalf("click dark: %v", err)
	}
	if a.appTheme != "dark" {
		t.Fatalf("appTheme = %q, want dark", a.appTheme)
	}
	if err := tt.Click("浅色"); err != nil {
		t.Fatalf("click light: %v", err)
	}
	if a.appTheme != "light" {
		t.Fatalf("appTheme = %q, want light", a.appTheme)
	}
	if err := tt.Click("跟随系统"); err != nil {
		t.Fatalf("click auto: %v", err)
	}
	if a.appTheme != "" {
		t.Fatalf("appTheme = %q, want empty", a.appTheme)
	}

	// Open the language PopoverMenuButton and switch to English.
	langInfo, ok := tt.AccessByRole(ui.RoleMenuButton, "跟随系统")
	if !ok {
		t.Fatalf("language menu button not found in %v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: langInfo.Bounds.X + langInfo.Bounds.W/2, Y: langInfo.Bounds.Y + langInfo.Bounds.H/2})
	tt.Frame()
	// PopoverMenuButton draws its menu inside the window, so its items are texts.
	if !tt.HasExactText("English") || !tt.HasExactText("简体中文") {
		t.Fatalf("language menu did not open properly: %v", tt.Texts())
	}
	if err := tt.Click("English"); err != nil {
		t.Fatalf("choose English: %v", err)
	}
	if a.lang != "en" || !tt.HasText("Settings & Sync") {
		t.Fatalf("expected English UI after choosing English, lang=%q texts=%v", a.lang, tt.Texts())
	}
}
