package render

import (
	"strings"
	"testing"
)

func TestReaderCSS(t *testing.T) {
	css := ReaderCSS(1, "", "", 0, false)
	if !strings.Contains(css, "color-scheme:light dark") || !strings.Contains(css, "font:20px") {
		t.Fatalf("default: %s", css)
	}
	dark := ReaderCSS(1.5, "dark", "", 0, false)
	if !strings.Contains(dark, "font:30px") || !strings.Contains(dark, "background:#16181d") {
		t.Fatalf("dark: %s", dark)
	}
	if got := ReaderCSS(9, "sepia", "", 0, false); !strings.Contains(got, "font:20px") || !strings.Contains(got, "#f6f0e4") {
		t.Fatalf("clamped: %s", got)
	}
	if got := ReaderCSS(1, "bogus", "", 0, false); !strings.Contains(got, "color-scheme:light dark") {
		t.Fatalf("unknown theme: %s", got)
	}
	if got := ReaderCSS(1, "", "mono", 0, false); !strings.Contains(got, "Menlo") {
		t.Fatalf("font: %s", got)
	}
	if got := ReaderCSS(1, "", "bogus", 0, false); !strings.Contains(got, "Songti") {
		t.Fatalf("unknown font: %s", got)
	}
	if got := ReaderCSS(1, "", "", 0, true); !strings.Contains(got, "vertical-rl") {
		t.Fatalf("vertical: %s", got)
	}
}
