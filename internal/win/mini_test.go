package win

import (
	"testing"
)

func TestMiniPlace(t *testing.T) {
	screen := Place{0, 0, 1707, 1067}
	usual := Place{1307, 637, 380, 360}
	for _, c := range []struct{ want, got Place }{
		{Place{}, usual},
		{Place{100, 50, 400, 300}, Place{100, 50, 400, 300}},
		{Place{-300, 50, 400, 300}, Place{-300, 50, 400, 300}}, // partly out, still easy to catch
		{Place{3000, 50, 400, 300}, usual},                     // the second screen is gone
		{Place{100, -500, 400, 300}, usual},
		{Place{100, 50, 40, 30}, usual},
	} {
		if got := miniPlace(c.want, screen); got != c.got {
			t.Errorf("%v: %v", c.want, got)
		}
	}
}
