package serato

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"riddim-crate/internal/fixture"
)

func TestContents(t *testing.T) {
	l := fakeLibrary(t) // with Old.crate, which is unreadable
	put := func(name string, tracks ...string) {
		fixture.Put(t, filepath.Join(l.Serato, "Subcrates", name+".crate"), string(AppendTracks(NewCrate(), tracks)))
	}
	put("Same", "a.mp3", "b.mp3")
	put("Order", "a.mp3", "b.mp3")
	put("Reggae%%Roots", "a.mp3", "b.mp3", "c.mp3")
	put("Gone", "a.mp3")
	b := oldBackup(t, l)
	put("Same", "A.mp3", "b.mp3")
	put("Order", "b.mp3", "a.mp3")
	put("Reggae%%Roots", "a.mp3", "d.mp3")
	put("New", "a.mp3")
	if err := os.Remove(filepath.Join(l.Serato, "Subcrates", "Gone.crate")); err != nil {
		t.Fatal(err)
	}
	before := state(t, l)

	got, compared, err := b.Contents()
	want := []SavedCrate{{"Gone", 1, Gone, 0, 0}, {"New", 1, Added, 0, 0}, {"Old", 0, Unknown, 0, 0}, {"Order", 2, Reordered, 0, 0},
		{"Reggae%%Roots", 3, Changed, 2, 1}, {"Same", 2, Same, 0, 0}}
	if err != nil || !compared || !reflect.DeepEqual(got, want) {
		t.Errorf("contents: %+v, %v, %v", got, compared, err)
	}
	for name, want := range map[string][]SavedTrack{
		"Reggae%%Roots": {{"a.mp3", Same}, {"b.mp3", Gone}, {"c.mp3", Gone}, {"d.mp3", Added}},
		"Gone":          {{"a.mp3", Gone}},
		"New":           {{"a.mp3", Added}},
	} {
		if got, err := b.Tracks(name); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for _, name := range []string{"Old", "None", `..\Subcrates\Gone`} {
		if got, err := b.Tracks(name); err == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if !reflect.DeepEqual(state(t, l), before) {
		t.Error("the library was changed")
	}

	// the drive of the backup is not connected, or another one took its letter
	for _, change := range []func(*Saved){func(b *Saved) { b.drive.serial++ }, func(b *Saved) { b.Serato += "-none" }} {
		b := b
		change(&b)
		got, compared, err := b.Contents()
		if err != nil || compared || len(got) != 5 || got[0] != (SavedCrate{Name: "Gone", Total: 1}) {
			t.Errorf("without the drive: %+v, %v, %v", got, compared, err)
		}
		if got, err := b.Tracks("Gone"); err != nil || !reflect.DeepEqual(got, []SavedTrack{{Path: "a.mp3"}}) {
			t.Errorf("tracks without the drive: %+v, %v", got, err)
		}
	}
}
