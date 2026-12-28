package music

import (
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"
	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
)

// On a Mac, both ways to write an accent are the same track.
func TestBothForms(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "Café", "Été.mp3")
	fixture.WriteTrack(t, file, "Title", "90", "Am")
	x, err := BuildIndex(root, nil, &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	p := disk.Track(disk.Of(root), file)
	for _, form := range []norm.Form{norm.NFC, norm.NFD} {
		if x.Track(form.String(p)) != x.Tracks[0] {
			t.Errorf("%q not found", form.String(p))
		}
		// as the history of Serato gives it
		if got := x.Known(&Track{Path: form.String(p)}); got.Title != "Title" || got.BPM != 90 {
			t.Errorf("%q: %+v", form.String(p), got)
		}
	}
}
