package serato

import (
	"path/filepath"
	"reflect"
	"testing"

	"golang.org/x/text/unicode/norm"
	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
)

// A track is not added again because its accents are encoded in another way,
// and what is already in a crate stays as it is.
func TestAccentsInCrates(t *testing.T) {
	for _, name := range []string{"Café/song.mp3", "Songs/Été.mp3", "Songs/강남.mp3"} {
		root := filepath.Join(t.TempDir(), "dj")
		in := func(p string) string { return disk.Track(disk.Of(root), filepath.Join(root, p)) }
		fixture.Touch(t, filepath.Join(root, norm.NFD.String(name)))
		folders, err := Scan(root, "dj")
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{in(norm.NFD.String(name))}; !reflect.DeepEqual(folders[0].Tracks, want) {
			t.Errorf("%q, want %q", folders[0].Tracks, want)
		}
		if want := "dj%%" + disk.Composed(norm.NFD.String(filepath.Dir(name))); folders[1].Crate != want {
			t.Errorf("crate %q, want %q", folders[1].Crate, want)
		}
		for _, form := range []norm.Form{norm.NFC, norm.NFD} {
			target := t.TempDir()
			old := string(AppendTracks(NewCrate(), []string{form.String(in(name))}))
			fixture.Put(t, filepath.Join(target, "dj.crate"), old)
			steps, err := Plan(folders[:1], target, true)
			if err != nil || steps[0].Action != Unchanged || steps[0].Data != nil {
				t.Errorf("%s: %+v, %v", name, steps, err)
			}
			// another track is added after it
			more := []Folder{{Crate: "dj", Tracks: append([]string{in("new.mp3")}, folders[0].Tracks...)}}
			steps, err = Plan(more, target, true)
			if err != nil || steps[0].Added != 1 || string(steps[0].Data) != string(AppendTracks([]byte(old), []string{in("new.mp3")})) {
				t.Errorf("%s: %+v, %v", name, steps, err)
			}
		}
	}
}
