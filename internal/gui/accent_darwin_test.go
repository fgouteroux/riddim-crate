package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"
	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

// Serato writes an accent in one piece, and a Mac can give it in two: the window
// takes both, and the crates get the one of Serato.
func TestGUIAccents(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	for _, name := range []string{"Café/one.mp3", "Songs/Été.mp3", "Songs/강남.mp3"} {
		fixture.WriteTrack(t, filepath.Join(root, norm.NFD.String(name)), name, "90", "Am")
	}
	g, srv := startGUI(t, out)
	if code := post(t, srv, "/api/index?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}
	var two, one []string
	for _, t := range g.music.Tracks {
		one, two = append(one, t.Path), append(two, norm.NFD.String(t.Path))
	}
	if slices.Equal(one, two) || !norm.NFC.IsNormalString(one[0]) {
		t.Fatalf("%q", one)
	}
	if code := post(t, srv, "/api/copy-details?token=secret", request{Source: root, Tracks: two}, nil); code != 200 {
		t.Errorf("details: %d", code)
	}
	if code := post(t, srv, "/api/save-set?token=secret", request{Source: root, Name: "Été", Tracks: two}, nil); code != 200 {
		t.Fatalf("set: %d", code)
	}
	files, _ := filepath.Glob(filepath.Join(out, "*.crate"))
	if len(files) != 2 {
		t.Errorf("%q", files)
	}
	for _, f := range files {
		data, _ := os.ReadFile(f)
		if got, err := serato.CratePaths(data); err != nil || !slices.Equal(got, one) {
			t.Errorf("%s: %q, want %q, %v", f, got, one, err)
		}
	}
	for _, p := range []string{one[0], two[0]} { // no artist or title: only the path can tell
		list := mostPlayed(g.music, [][]string{{p, "", "", "1000"}}, time.Time{}, 1)
		if len(list.Rows) != 1 || list.Rows[0].Path != one[0] || list.Missing != 0 {
			t.Errorf("%q: %+v", p, list)
		}
	}
	if disk.Track(disk.Of(root), filepath.Join(root, "Café", "one.mp3")) != one[0] {
		t.Errorf("%q", one[0])
	}
}
