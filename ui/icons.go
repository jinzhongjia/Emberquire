package ui

import "github.com/egoist/mygo/ui"

func parseIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

// bookMark is a minimal open-book emblem used beside the app title.
var bookMark = parseIcon(`<path d="M10 5.5C8.5 4.3 6.5 3.9 3.5 4.1v10.8c2.9-.2 4.9.2 6.5 1.4 1.6-1.2 3.6-1.6 6.5-1.4V4.1c-3-.2-5 .2-6.5 1.4z"/><path d="M10 5.5v10.8"/>`)

var (
	iconLibrary      = parseIcon(`<rect x="3" y="3.5" width="3.5" height="13" rx="1"/><rect x="8.25" y="3.5" width="3.5" height="13" rx="1"/><path d="M13.5 4.2l3.1 11.9a1 1 0 0 1-.7 1.2l-1.5.4a1 1 0 0 1-1.2-.7L10.1 5.1"/>`)
	iconReading      = parseIcon(`<path d="M10 5.5C8.5 4.3 6.5 3.9 3.5 4.1v10.8c2.9-.2 4.9.2 6.5 1.4 1.6-1.2 3.6-1.6 6.5-1.4V4.1c-3-.2-5 .2-6.5 1.4z"/><path d="M10 5.5v10.8"/>`)
	iconUnread       = parseIcon(`<circle cx="10" cy="10" r="6.8"/><path d="M10 6.5V10l2.4 1.6"/>`)
	iconDone         = parseIcon(`<circle cx="10" cy="10" r="6.8"/><path d="M7.2 10.2l1.9 1.9 3.9-4.1"/>`)
	iconUnfiled      = parseIcon(`<path d="M3.5 6.5h13v8.5a1.5 1.5 0 0 1-1.5 1.5H5a1.5 1.5 0 0 1-1.5-1.5z"/><path d="M3.5 6.5L5.2 4h9.6l1.7 2.5"/><path d="M7.5 10.5h5"/>`)
	iconShelf        = parseIcon(`<path d="M3 6.2A1.7 1.7 0 0 1 4.7 4.5h3.2l1.6 1.8h5.8A1.7 1.7 0 0 1 17 8v6.3a1.7 1.7 0 0 1-1.7 1.7H4.7A1.7 1.7 0 0 1 3 14.3z"/>`)
	iconTag          = parseIcon(`<path d="M3.5 10.2V4.7A1.2 1.2 0 0 1 4.7 3.5h5.5l6.3 6.3a1.5 1.5 0 0 1 0 2.1l-4.6 4.6a1.5 1.5 0 0 1-2.1 0z"/><circle cx="7.2" cy="7.2" r="1"/>`)
	iconPlus         = parseIcon(`<path d="M10 4.5v11M4.5 10h11"/>`)
	iconLink         = parseIcon(`<path d="M8.5 11.5l3-3"/><path d="M7 13.5l-1.3 1.3a2.7 2.7 0 0 1-3.8-3.8L3.8 9.1a2.7 2.7 0 0 1 3.8 0"/><path d="M13 6.5l1.3-1.3a2.7 2.7 0 0 1 3.8 3.8l-1.9 1.9a2.7 2.7 0 0 1-3.8 0"/>`)
	iconSort         = parseIcon(`<path d="M6.5 4.5v11M4 13l2.5 2.5L9 13M13.5 15.5v-11M11 7l2.5-2.5L16 7"/>`)
	iconMore         = parseIcon(`<circle cx="4.5" cy="10" r="1.2" fill="currentColor" stroke="none"/><circle cx="10" cy="10" r="1.2" fill="currentColor" stroke="none"/><circle cx="15.5" cy="10" r="1.2" fill="currentColor" stroke="none"/>`)
	iconSync         = parseIcon(`<path d="M15.8 8.2A6 6 0 0 0 5.3 6L4 7.5"/><path d="M4 4.5v3h3"/><path d="M4.2 11.8A6 6 0 0 0 14.7 14l1.3-1.5"/><path d="M16 15.5v-3h-3"/>`)
	iconAccount      = parseIcon(`<circle cx="10" cy="7.2" r="2.8"/><path d="M4.5 16c.8-2.6 2.9-4.1 5.5-4.1s4.7 1.5 5.5 4.1"/>`)
	iconChart        = parseIcon(`<path d="M4 15.5h12"/><path d="M6.2 15.5v-5"/><path d="M10 15.5v-9"/><path d="M13.8 15.5v-6.5"/>`)
	iconBack         = parseIcon(`<path d="M12.5 4.5L7 10l5.5 5.5"/>`)
	iconTOC          = parseIcon(`<path d="M4 5.5h12M4 10h9M4 14.5h11"/>`)
	iconBookmark     = parseIcon(`<path d="M5.5 4.2A1.2 1.2 0 0 1 6.7 3h6.6a1.2 1.2 0 0 1 1.2 1.2V16.8L10 13.7l-4.5 3.1z"/>`)
	iconNote         = parseIcon(`<path d="M4.5 4.5h11v8.2l-3.3 3.3H4.5z"/><path d="M12.2 16v-3.3h3.3"/><path d="M7.3 8h5.4M7.3 11h3.6"/>`)
	iconAI           = parseIcon(`<path d="M10 3.2l1.4 4.1 4.1 1.4-4.1 1.4L10 14.2l-1.4-4.1-4.1-1.4 4.1-1.4z"/><path d="M15.2 12.6l.6 1.7 1.7.6-1.7.6-.6 1.7-.6-1.7-1.7-.6 1.7-.6z"/>`)
	iconSearch       = parseIcon(`<circle cx="9" cy="9" r="5"/><path d="M13 13l3.3 3.3"/>`)
	iconChevronLeft  = parseIcon(`<path d="M12 5l-5 5 5 5"/>`)
	iconChevronRight = parseIcon(`<path d="M8 5l5 5-5 5"/>`)
	iconTrash        = parseIcon(`<path d="M4.5 5.8h11"/><path d="M8 5.8V4.4a1 1 0 0 1 1-1h2a1 1 0 0 1 1 1v1.4"/><path d="M6.2 5.8l.7 9.6a1.2 1.2 0 0 0 1.2 1.1h3.8a1.2 1.2 0 0 0 1.2-1.1l.7-9.6"/>`)
	iconEdit         = parseIcon(`<path d="M12.8 4.2l3 3L7.5 15.5l-3.8.8.8-3.8z"/>`)
	iconCloud        = parseIcon(`<path d="M6 14.5h8.3a2.9 2.9 0 0 0 .4-5.7 4.4 4.4 0 0 0-8.4-1A3.4 3.4 0 0 0 6 14.5z"/>`)
	iconLock         = parseIcon(`<rect x="4.5" y="9" width="11" height="7.5" rx="2"/><path d="M7 9V6.8a3 3 0 0 1 6 0V9"/>`)
	iconLaptop       = parseIcon(`<rect x="4" y="4.5" width="12" height="8.5" rx="1.4"/><path d="M2.5 15.2h15"/>`)
	iconClose        = parseIcon(`<path d="M5.5 5.5l9 9M14.5 5.5l-9 9"/>`)
	iconCheck        = parseIcon(`<path d="M4.5 10.5l3.5 3.5 7.5-8"/>`)
	iconSettings     = parseIcon(`<circle cx="10" cy="10" r="2.6"/><path d="M10 2.8v1.8M10 15.4v1.8M4.9 4.9l1.3 1.3M13.8 13.8l1.3 1.3M2.8 10h1.8M15.4 10h1.8M4.9 15.1l1.3-1.3M13.8 6.2l1.3-1.3"/>`)
)
