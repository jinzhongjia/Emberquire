package epub

import (
	"strings"
	"testing"
)

func TestMultipleRootfilesPicksFirstPackage(t *testing.T) {
	t.Run("skips non-package and later package rootfiles", func(t *testing.T) {
		files := fixture()
		files["META-INF/container.xml"] = `<container><rootfiles>` +
			`<rootfile full-path="OPS/notes.txt" media-type="text/plain"/>` +
			`<rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/>` +
			`<rootfile full-path="OPS/missing.opf" media-type="application/oebps-package+xml"/>` +
			`</rootfiles></container>`
		files["OPS/notes.txt"] = "ignored"
		book := openFiles(t, files)
		if book.Title != "测试 & 阅读" {
			t.Fatalf("title: %q", book.Title)
		}
	})
	t.Run("first package rootfile wins", func(t *testing.T) {
		files := fixture()
		files["META-INF/container.xml"] = `<container><rootfiles>` +
			`<rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/>` +
			`<rootfile full-path="OPS/other.opf" media-type="application/oebps-package+xml"/>` +
			`</rootfiles></container>`
		files["OPS/other.opf"] = `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>第二本</dc:title></metadata>` +
			`<manifest><item id="one" href="second.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="one"/></spine></package>`
		book := openFiles(t, files)
		if book.Title != "测试 & 阅读" {
			t.Fatalf("title: %q", book.Title)
		}
	})
}

func TestContainerRejectsMalformed(t *testing.T) {
	cases := map[string]string{
		"no package rootfile": `<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="text/plain"/></rootfiles></container>`,
		"traversal":           `<container><rootfiles><rootfile full-path="../evil.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"absolute":            `<container><rootfiles><rootfile full-path="/OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"backslash":           `<container><rootfiles><rootfile full-path="OPS\content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"malformed xml":       `<container><rootfiles>`,
		"deep nesting":        `<container>` + strings.Repeat("<x>", 300) + strings.Repeat("</x>", 300) + `</container>`,
	}
	for name, container := range cases {
		t.Run(name, func(t *testing.T) {
			files := fixture()
			files["META-INF/container.xml"] = container
			if err := openFilesErr(t, files); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
