package ui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fieldSig returns a signal holding *field, for widgets that take a
// *ui.Signal where the reader keeps plain App fields. It is made anew with
// every rebuild of the view (see reactive), and a Watch, which lives as long
// as that run of the view, writes the widget's changes back to the field and
// asks for a rebuild.
func fieldSig[T comparable](field *T) *ui.Signal[T] {
	sig := ui.NewSignal(*field)
	ui.Watch(sig.Get, func(v, _ T) {
		if *field != v {
			*field = v
			touch()
		}
	})
	return sig
}

// hoverSig follows whether the pointer is over el, for hover looks that
// depend on more than a plain style.Hover can say.
func hoverSig(el ui.Element) *ui.Signal[bool] {
	h := ui.NewSignal(false)
	el.OnHover(func(in bool) { h.Set(in) })
	return h
}

// hoverBackground gives el the background bg while the pointer is over it and
// on is true (read when the pointer enters or leaves).
func hoverBackground(el ui.Element, bg style.Color, on bool) {
	if on {
		el.Style(style.Hover(style.Background(bg)), style.Pressed(style.Background(bg)))
	}
}
