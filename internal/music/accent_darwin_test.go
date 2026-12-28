package music

import (
	"io/fs"
	"path/filepath"
	"strings"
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

// A name that macOS lists but cannot open is a problem, and does not stop the rest.
func TestNameThatCannotBeOpened(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"Bad\u0301.mp3", "Good.mp3"} {
		fixture.WriteTrack(t, filepath.Join(root, name), "Title", "90", "Am")
	}
	infoOf = func(d fs.DirEntry) (fs.FileInfo, error) {
		if d.Name() != "Good.mp3" {
			return nil, &fs.PathError{Op: "lstat", Path: d.Name(), Err: fs.ErrNotExist}
		}
		return d.Info()
	}
	defer func() { infoOf = fs.DirEntry.Info }()
	var x *Index
	for range 2 {
		var err error
		if x, err = BuildIndex(root, x, &Progress{}); err != nil || len(x.Tracks) != 2 {
			t.Fatal(err)
		}
	}
	bad := x.Problems(&Progress{})["broken"]
	if len(bad) == 0 || !strings.HasPrefix(bad[0].Text, "macOS") || bad[0].Path != disk.Track(disk.Of(root), filepath.Join(root, "Bad\u0301.mp3")) {
		t.Errorf("%+v", bad)
	}
	if t2 := x.Track(disk.Track(disk.Of(root), filepath.Join(root, "Good.mp3"))); t2 == nil || t2.BPM != 90 {
		t.Error("the other track was not read")
	}
}
