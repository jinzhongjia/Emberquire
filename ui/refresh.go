package ui

import "github.com/egoist/mygo/ui"

// viewRev is bumped after every user-driven state change. The root view
// runs inside ui.Dynamic and reads it, so the whole tree is rebuilt, which
// keeps Emberquire's immediate-mode style of state (plain App fields) working
// on the retained mygo 1.0 engine.
var viewRev = ui.NewSignal(0)

// touch schedules a rebuild of the view. Call it (usually via defer) at the
// end of event handlers and after state changes made from Post callbacks.
func touch() { viewRev.Set(viewRev.Peek() + 1) }

// reactive runs fn inside a Dynamic that rebuilds whenever touch is called.
func reactive(fn func()) {
	ui.Dynamic(func() {
		viewRev.Get()
		fn()
	})
}
