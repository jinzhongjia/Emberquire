package ui

import "github.com/egoist/mygo/ui"

// readerScrollState keeps where the continuous reading flow is scrolled. It
// lives for the whole app so the whole-tree rebuilds of the root view bind the
// new ScrollView to the same state, as the old a.readerScroll field did.
var readerScrollState = ui.NewScrollState()

// readerScrollY returns where the reading flow is scrolled: where the last
// setReaderScrollY asked while it waits for the next layout, as the old
// readerScroll.Y did after an assignment, else where the last frame put it.
// It does not subscribe the view to scrolling.
func readerScrollY() float32 {
	return ui.Untrack(func() float32 {
		if _, y, ok := readerScrollState.Target(); ok {
			return y
		}
		return readerScrollState.Y()
	})
}

// setReaderScrollY scrolls the reading flow to y.
func setReaderScrollY(y float32) { readerScrollState.ScrollTo(0, y) }

// resetReaderScroll scrolls the reading flow back to its start.
func resetReaderScroll() { setReaderScrollY(0) }

// readAloudTickCancel cancels the pending frame request of tickReadAloud.
var readAloudTickCancel func()
