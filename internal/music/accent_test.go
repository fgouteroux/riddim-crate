package music

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"
	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
)

func TestAccents(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, norm.NFD.String("Été"))
	names := []string{"Café/song.mp3", "Songs/Été.mp3", "Songs/강남.mp3"}
	for _, name := range names {
		fixture.WriteTrack(t, filepath.Join(root, norm.NFD.String(name)), name, "90", "")
	}
	x, err := BuildIndex(root, nil, &Progress{})
	if err != nil || len(x.Tracks) != len(names) {
		t.Fatal(len(x.Tracks), err)
	}
	c := NewCleanCopy(x, filepath.Join(base, "copy"), nil)
	for _, name := range names {
		p := disk.Track(disk.Of(root), filepath.Join(root, norm.NFD.String(name)))
		if x.Track(p) == nil {
			t.Errorf("%q not found", p)
			continue
		}
		if _, err := os.Stat(x.File(p)); err != nil {
			t.Error(err)
		}
		if got, want := c.to(x.Track(p)), filepath.Join(base, "copy", disk.Composed(norm.NFD.String(name))); got != want {
			t.Errorf("copied to %q, want %q", got, want)
		}
	}
	if x, err = BuildIndex(root, x, &Progress{}); err != nil || !x.Tracks[0].Read {
		t.Error("read again", err)
	}
}
