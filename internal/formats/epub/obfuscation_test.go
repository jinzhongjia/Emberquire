package epub

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

func stripWhitespace(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value)
}

func xorPrefix(plain, key []byte, limit int) string {
	out := append([]byte(nil), plain...)
	if len(out) > limit {
		out = out[:limit]
	}
	for i := range out {
		out[i] ^= key[i%len(key)]
	}
	return string(append(out, plain[min(len(plain), limit):]...))
}

func fontFixture(identifier, encryptionXML string, extraManifest string, extraFiles map[string]string) map[string]string {
	files := fixture()
	withOPF(files,
		`<dc:title>字体书</dc:title><dc:identifier id="bookid">`+identifier+`</dc:identifier><dc:language>zh</dc:language>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/><item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`+extraManifest,
		`<itemref idref="one"/><itemref idref="two"/>`, "")
	if encryptionXML != "" {
		files["META-INF/encryption.xml"] = encryptionXML
	}
	for name, content := range extraFiles {
		files[name] = content
	}
	return files
}

func TestIDPFFontDeobfuscation(t *testing.T) {
	identifier := " urn:uuid:123e4567-e89b-12d3-a456-426614174000 "
	key := sha1.Sum([]byte(stripWhitespace(identifier)))
	plain := []byte(strings.Repeat("font-bytes-", 160))
	if len(plain) <= idpfXORBytes {
		t.Fatalf("fixture too short: %d", len(plain))
	}
	encryption := `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><enc:CipherData><enc:CipherReference URI="OPS/fonts/idpf.ttf"/></enc:CipherData></enc:EncryptedData></encryption>`
	files := fontFixture(identifier, encryption,
		`<item id="font" href="fonts/idpf.ttf" media-type="font/ttf"/>`,
		map[string]string{"OPS/fonts/idpf.ttf": xorPrefix(plain, key[:], idpfXORBytes)})
	book := openFiles(t, files)
	got, media, err := book.Resource("OPS/fonts/idpf.ttf")
	if err != nil || media != "font/ttf" {
		t.Fatalf("resource: %q %v", media, err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatal("IDPF resource was not deobfuscated after decompression")
	}
}

func TestIDPFShortResourceAndBothAlgorithms(t *testing.T) {
	identifier := "urn:uuid:123e4567-e89b-12d3-a456-426614174000"
	idpfKey := sha1.Sum([]byte(stripWhitespace(identifier)))
	uuidHex := strings.ReplaceAll(strings.TrimPrefix(identifier, "urn:uuid:"), "-", "")
	adobeKey, err := hex.DecodeString(uuidHex)
	if err != nil {
		t.Fatal(err)
	}
	shortPlain := []byte("tiny-font")
	longPlain := []byte(strings.Repeat("adobe-font-", 150))
	encryption := `<encryption>` +
		`<EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/fonts/short.otf"/></CipherData></EncryptedData>` +
		`<EncryptedData><EncryptionMethod Algorithm="http://ns.adobe.com/pdf/enc#RC"/><CipherData><CipherReference URI="OPS/fonts/long.otf"/></CipherData></EncryptedData>` +
		`</encryption>`
	files := fontFixture(identifier, encryption,
		`<item id="short" href="fonts/short.otf" media-type="font/otf"/><item id="long" href="fonts/long.otf" media-type="font/otf"/>`,
		map[string]string{
			"OPS/fonts/short.otf": xorPrefix(shortPlain, idpfKey[:], idpfXORBytes),
			"OPS/fonts/long.otf":  xorPrefix(longPlain, adobeKey, adobeXORBytes),
		})
	book := openFiles(t, files)
	for name, want := range map[string][]byte{
		"OPS/fonts/short.otf": shortPlain,
		"OPS/fonts/long.otf":  longPlain,
	} {
		got, _, err := book.Resource(name)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: %v, equal=%v", name, err, bytes.Equal(got, want))
		}
	}
}

func TestAdobeFontDeobfuscation(t *testing.T) {
	for name, identifier := range map[string]string{
		"lowercase": "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
		"uppercase": "URN:UUID:123E4567-E89B-12D3-A456-426614174000",
	} {
		t.Run(name, func(t *testing.T) {
			uuidHex := strings.ReplaceAll(strings.TrimPrefix(strings.ToLower(identifier), "urn:uuid:"), "-", "")
			key, err := hex.DecodeString(uuidHex)
			if err != nil {
				t.Fatal(err)
			}
			plain := []byte(strings.Repeat("adobe-font-", 120))
			encryption := `<encryption><EncryptedData><EncryptionMethod Algorithm="http://ns.adobe.com/pdf/enc#RC"/><CipherData><CipherReference URI="OPS/fonts/adobe.otf"/></CipherData></EncryptedData></encryption>`
			files := fontFixture(identifier, encryption,
				`<item id="font" href="fonts/adobe.otf" media-type="font/otf"/>`,
				map[string]string{"OPS/fonts/adobe.otf": xorPrefix(plain, key, adobeXORBytes)})
			book := openFiles(t, files)
			got, media, err := book.Resource("OPS/fonts/adobe.otf")
			if err != nil || media != "font/otf" || !bytes.Equal(got, plain) {
				t.Fatalf("resource: %q %v equal=%v", media, err, bytes.Equal(got, plain))
			}
		})
	}
}

func TestEncryptionRejectsDRM(t *testing.T) {
	algorithms := map[string]string{
		"aes":            "http://www.w3.org/2001/04/xmlenc#aes128-cbc",
		"lcp":            "http://www.idpf.org/2016/lcp",
		"fairplay":       "https://www.apple.com/itunes/2020/06/fps",
		"adept":          "http://example.invalid/adept",
		"missing-method": "",
		"unknown-prefix": "urn:example:drm",
	}
	for name, algorithm := range algorithms {
		t.Run("algorithm/"+name, func(t *testing.T) {
			encryption := `<encryption><EncryptedData><EncryptionMethod Algorithm="` + algorithm + `"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>`
			files := fontFixture("urn:uuid:123e4567-e89b-12d3-a456-426614174000", encryption, "", nil)
			err := openFilesErr(t, files)
			if !errors.Is(err, ErrDRM) {
				t.Fatalf("expected ErrDRM, got %v", err)
			}
		})
	}
	for name, extra := range map[string]string{
		"META-INF/rights.xml":   `<rights/>`,
		"META-INF/license.lcpl": `{"id":"license"}`,
		"license.lcpl":          `{"id":"license"}`,
	} {
		t.Run("rights/"+name, func(t *testing.T) {
			files := fixture()
			files[name] = extra
			err := openFilesErr(t, files)
			if !errors.Is(err, ErrDRM) {
				t.Fatalf("expected ErrDRM, got %v", err)
			}
		})
	}
	t.Run("rights with valid encryption", func(t *testing.T) {
		encryption := `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>`
		files := fontFixture("urn:uuid:123e4567-e89b-12d3-a456-426614174000", encryption, "", map[string]string{"META-INF/rights.xml": `<rights/>`})
		if err := openFilesErr(t, files); !errors.Is(err, ErrDRM) {
			t.Fatalf("expected ErrDRM, got %v", err)
		}
	})
}

func TestEncryptionRejectsMalformed(t *testing.T) {
	cases := map[string]struct {
		identifier    string
		encryption    string
		extraFiles    map[string]string
		extraManifest string
	}{
		"invalid xml": {
			identifier: "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
			encryption: `<encryption><EncryptedData>`,
		},
		"traversal": {
			identifier: "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
			encryption: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="../outside.ttf"/></CipherData></EncryptedData></encryption>`,
		},
		"absolute": {
			identifier: "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
			encryption: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="/OPS/second.xhtml"/></CipherData></EncryptedData></encryption>`,
		},
		"remote": {
			identifier: "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
			encryption: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="https://example.invalid/font.ttf"/></CipherData></EncryptedData></encryption>`,
		},
		"missing resource": {
			identifier: "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
			encryption: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/missing.ttf"/></CipherData></EncryptedData></encryption>`,
		},
		"missing uri": {
			identifier: "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
			encryption: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference/></CipherData></EncryptedData></encryption>`,
		},
		"deep nesting": {
			identifier: "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
			encryption: "<encryption>" + strings.Repeat("<x>", 300) + strings.Repeat("</x>", 300) + "</encryption>",
		},
		"missing unique identifier": {
			identifier: "",
			encryption: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>`,
		},
		"invalid adobe uuid": {
			identifier: "not-a-uuid",
			encryption: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://ns.adobe.com/pdf/enc#RC"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>`,
		},
		"unknown method with valid method": {
			identifier: "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
			encryption: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2016/lcp"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			metadata := `<dc:title>书</dc:title><dc:language>zh</dc:language>`
			if tc.identifier != "" {
				metadata += `<dc:identifier id="bookid">` + tc.identifier + `</dc:identifier>`
			}
			files := fixture()
			withOPF(files, metadata,
				`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/><item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`+tc.extraManifest,
				`<itemref idref="one"/><itemref idref="two"/>`, "")
			files["META-INF/encryption.xml"] = tc.encryption
			for name, content := range tc.extraFiles {
				files[name] = content
			}
			err := openFilesErr(t, files)
			if name == "unknown method with valid method" && !errors.Is(err, ErrDRM) {
				t.Fatalf("expected ErrDRM, got %v", err)
			}
		})
	}
}

func TestIDPFObfuscatedFontDeobfuscatesToValidSFNT(t *testing.T) {
	identifier := "urn:uuid:font-stage1-stage4-link"
	key := sha1.Sum([]byte(stripWhitespace(identifier)))
	plain := goregular.TTF
	encryption := `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><enc:CipherData><enc:CipherReference URI="OPS/fonts/book.ttf"/></enc:CipherData></enc:EncryptedData></encryption>`
	files := fontFixture(identifier, encryption,
		`<item id="font" href="fonts/book.ttf" media-type="font/ttf"/>`,
		map[string]string{"OPS/fonts/book.ttf": xorPrefix(plain, key[:], idpfXORBytes)})
	book := openFiles(t, files)
	got, media, err := book.Resource("OPS/fonts/book.ttf")
	if err != nil || media != "font/ttf" {
		t.Fatalf("resource: %q %v", media, err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatal("obfuscated font was not restored to its plaintext bytes")
	}
	font, err := sfnt.Parse(got)
	if err != nil || font.NumGlyphs() <= 0 {
		t.Fatalf("sfnt.Parse(deobfuscated font) = %v, glyphs=%d", err, font.NumGlyphs())
	}
}
