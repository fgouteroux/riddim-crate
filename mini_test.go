package main

import "testing"

func TestMiniPlace(t *testing.T) {
	screen := place{0, 0, 1707, 1067}
	usual := place{1307, 637, 380, 360}
	for _, c := range []struct{ want, got place }{
		{place{}, usual},
		{place{100, 50, 400, 300}, place{100, 50, 400, 300}},
		{place{-300, 50, 400, 300}, place{-300, 50, 400, 300}}, // partly out, still easy to catch
		{place{3000, 50, 400, 300}, usual},                     // the second screen is gone
		{place{100, -500, 400, 300}, usual},
		{place{100, 50, 40, 30}, usual},
	} {
		if got := miniPlace(c.want, screen); got != c.got {
			t.Errorf("%v: %v", c.want, got)
		}
	}
}
