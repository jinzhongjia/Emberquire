package ui

import "github.com/egoist/mygo/ui"

// frame rebuilds the view and runs a frame. Tests change App fields directly
// (as handlers do), so they ask for the rebuild that a handler's touch gives.
func frame(tt *ui.Tester) {
	touch()
	tt.Frame()
}
