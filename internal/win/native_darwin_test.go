package win

import "testing"

// The page only offers a drag in the window of the program.
func TestDragWithoutWindow(t *testing.T) {
	if CanDrag() {
		t.Error("a drag is offered without the window")
	}
}

func TestSmallWindowWithoutWindow(t *testing.T) {
	var m MiniWindow
	if m.Set(true, Place{}) == nil {
		t.Error("made small without a window")
	}
	if err := m.Set(false, Place{}); err != nil { // the page asks it when it opens
		t.Error(err)
	}
}
