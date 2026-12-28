package disk

import (
	"os"
	"testing"
)

func TestMac(t *testing.T) {
	for _, c := range []struct{ disk, file, track string }{
		{"/", "/", ""},
		{"/", "/Users/me/a.mp3", "Users/me/a.mp3"},
		{"/Volumes/My disk", "/Volumes/My disk", ""},
		{"/Volumes/My disk", "/Volumes/My disk/Dub/a.mp3", "Dub/a.mp3"},
	} {
		if got := Track(c.disk, c.file); got != c.track {
			t.Errorf("%s: %q, want %q", c.file, got, c.track)
		}
		if got := File(c.disk, c.track); c.track != "" && got != c.file {
			t.Errorf("%s: back to %q", c.file, got)
		}
	}
	if isMounted(t.TempDir()+"/missing") || isMounted("/etc") {
		t.Error("a missing folder, or a link, is not a disk")
	}
	// the links to the disk of the system
	links, _ := os.ReadDir(volumes)
	for _, l := range links {
		if l.Type()&os.ModeSymlink != 0 && Of(volumes+"/"+l.Name()+"/Users") != "/" {
			t.Error("a link of /Volumes was taken for a disk")
		}
	}
}
