package win

import "testing"

// The page only offers a drag in the window of the program.
func TestDragWithoutWindow(t *testing.T) {
	if CanDrag() {
		t.Error("a drag is offered without the window")
	}
}
