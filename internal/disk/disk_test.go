package disk

import (
	"path/filepath"
	"testing"
)

func TestMacDisk(t *testing.T) {
	mounted := func(dir string) bool {
		return dir == "/Volumes/A" || dir == "/Volumes/AB" || dir == "/Volumes/My disk 2.0" || dir == "/Volumes/Été"
	}
	for file, want := range map[string]string{
		"/":                            "/",
		"/Users/me/Music/a.mp3":        "/",
		"/Volumes":                     "/",
		"/Volumes/A":                   "/Volumes/A",
		"/Volumes/A/":                  "/Volumes/A",
		"/Volumes/A/Music/a.mp3":       "/Volumes/A",
		"/Volumes/AB/a.mp3":            "/Volumes/AB",
		"/Volumes/ABC/a.mp3":           "/", // a plain folder, or a link
		"/Volumes/My disk 2.0/x/a.mp3": "/Volumes/My disk 2.0",
		"/Volumes/Été/a.mp3":           "/Volumes/Été",
		"/Volumes/A/../../Users/me/a":  "/",
		"/Users/me/Volumes/A/a.mp3":    "/",
		"/VolumesA/a.mp3":              "/",
	} {
		if got := macDisk(file, mounted); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}

// What Serato writes for a file leads back to the same file.
func TestTrack(t *testing.T) {
	file := filepath.Join(t.TempDir(), "My music", "a.b", "Été.mp3")
	d := Of(file)
	track := Track(d, file)
	if d == "" || track == "" || track[0] == '/' || filepath.ToSlash(track) != track {
		t.Errorf("disk %q, track %q", d, track)
	}
	if got := File(d, track); got != file {
		t.Errorf("back to %q, want %q", got, file)
	}
	if !Same(file, t.TempDir()) {
		t.Error("two folders of the same disk")
	}
}
