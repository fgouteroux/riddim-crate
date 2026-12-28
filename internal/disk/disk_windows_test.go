package disk

import "testing"

func TestWindows(t *testing.T) {
	for _, c := range []struct{ file, disk, track string }{
		{`E:\`, "E:", ""},
		{`E:\a.mp3`, "E:", "a.mp3"},
		{`e:\Music\Dub\a.mp3`, "e:", "Music/Dub/a.mp3"},
	} {
		if d := Of(c.file); d != c.disk || Track(d, c.file) != c.track || File(d, c.track) != c.file {
			t.Errorf("%s: %q, %q, %q", c.file, d, Track(d, c.file), File(d, c.track))
		}
	}
	if !Same(`E:\a`, `e:\b`) || Same(`E:\a`, `F:\a`) {
		t.Error("the case of the letter does not matter, the letter does")
	}
}

// Windows makes two files of the same accent encoded in two ways.
func TestAccentsStay(t *testing.T) {
	for _, name := range []string{"\u00e9.mp3", "e\u0301.mp3"} {
		if got := Track("E:", `E:\`+name); got != name {
			t.Errorf("%q, want %q", got, name)
		}
	}
}
