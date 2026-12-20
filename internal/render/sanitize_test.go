package render

import (
	"bytes"
	"strings"
	"testing"

	"emberquire/internal/formats/epub"
	"emberquire/internal/testutil"
)

func TestSanitizeActiveMarkup(t *testing.T) {
	input := `<html><head><base href="https://example.invalid"><meta http-equiv="refresh" content="0;url=https://example.invalid"></head><body onload="attack()"><p>保留正文</p><script src="book://host/script.js">attack()</script><iframe srcdoc="attack"></iframe><object data="file:///etc/passwd"></object><svg><foreignObject><script>attack()</script></foreignObject></svg><form action="https://example.invalid"><input></form><a href="javascript:attack()" onclick="attack()">链接</a><img srcset="https://example.invalid/tracker 2x" src="https://example.invalid/tracker" onerror="attack()"></body></html>`
	session := &Session{Token: "test", epub: publication(t)}
	output, err := sanitize([]byte(input), "OPS/first.xhtml", session)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"attack", "example.invalid", "<script", "<iframe", "<svg", "<object", "<form", "<input", "srcset", "onload", "onerror"} {
		if strings.Contains(string(output), forbidden) {
			t.Errorf("retained %q in %s", forbidden, output)
		}
	}
	if !strings.Contains(string(output), "保留正文") || !strings.Contains(string(output), `<meta charset="utf-8"`) {
		t.Fatalf("lost readable document: %s", output)
	}
}

func publication(t testing.TB) *epub.Publication {
	t.Helper()
	data := testutil.EPUB(t)
	publication, err := epub.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return publication
}

func FuzzSanitize(f *testing.F) {
	session := &Session{Token: "test", epub: publication(f)}
	f.Add([]byte(`<p>离线阅读</p><script>attack()</script>`))
	f.Add([]byte(`<svg><foreignObject><iframe srcdoc="<script>x</script>"></iframe></foreignObject></svg>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			t.Skip()
		}
		if _, err := sanitize(data, "OPS/first.xhtml", session); err != nil {
			t.Fatal(err)
		}
	})
}
