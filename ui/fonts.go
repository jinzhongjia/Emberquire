package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// mygoFontBackend connects render's lazy embedded-font registration to
// MyGo's process-global font registry.
type mygoFontBackend struct{}

func (mygoFontBackend) RegisterFont(data []byte, family string) error {
	return ui.RegisterFont(data, family)
}

func (mygoFontBackend) HasFontFamily(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, family := range ui.FontFamilies() {
		if strings.EqualFold(family.Name, name) {
			return true
		}
	}
	return false
}
