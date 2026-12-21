package epub

import "testing"

func TestMediaOverlayAndSMILManifest(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title>有声</dc:title><dc:language>zh</dc:language>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="ov"/>`+
			`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="ov" href="overlay.smil" media-type="application/smil+xml"/>`,
		`<itemref idref="one"/><itemref idref="two"/>`, "")
	files["OPS/overlay.smil"] = `<smil xmlns="http://www.w3.org/ns/SMIL"/>`
	book := openFiles(t, files)
	var chapter, overlay *ManifestItem
	for i := range book.Manifest {
		switch book.Manifest[i].ID {
		case "one":
			chapter = &book.Manifest[i]
		case "ov":
			overlay = &book.Manifest[i]
		}
	}
	if chapter == nil || chapter.MediaOverlay != "ov" {
		t.Fatalf("chapter manifest item: %+v", chapter)
	}
	if overlay == nil || overlay.MediaType != "application/smil+xml" || overlay.Path != "OPS/overlay.smil" {
		t.Fatalf("overlay manifest item: %+v", overlay)
	}
	data, media, err := book.Resource("OPS/overlay.smil")
	if err != nil || media != "application/smil+xml" || len(data) == 0 {
		t.Fatalf("overlay resource: %q %v", media, err)
	}
}

func TestMediaOverlayRejectsInvalid(t *testing.T) {
	cases := map[string]struct {
		manifest string
		extra    map[string]string
	}{
		"missing overlay id": {
			manifest: `<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="missing"/>` +
				`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`,
		},
		"non-smil overlay target": {
			manifest: `<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="two"/>` +
				`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`,
		},
		"smil file missing": {
			manifest: `<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="ov"/>` +
				`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>` +
				`<item id="ov" href="missing.smil" media-type="application/smil+xml"/>`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			files := fixture()
			withOPF(files, `<dc:title>有声</dc:title><dc:language>zh</dc:language>`, tc.manifest,
				`<itemref idref="one"/><itemref idref="two"/>`, "")
			for name, content := range tc.extra {
				files[name] = content
			}
			if err := openFilesErr(t, files); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
