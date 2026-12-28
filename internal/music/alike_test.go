package music

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

func TestAlikeSets(t *testing.T) {
	x, target := fakeMusic(), t.TempDir()
	crate := func(name string, tracks ...*Track) {
		var paths []string
		for _, s := range tracks {
			paths = append(paths, s.Path)
		}
		fixture.Put(t, filepath.Join(target, name+".crate"), string(serato.AppendTracks(serato.NewCrate(), paths)))
	}
	names := func(set []*Track) string {
		var out []string
		for _, a := range x.AlikeSets(set, target) {
			out = append(out, a.Name)
		}
		return strings.Join(out, ", ")
	}
	set := x.Tracks[10:20]
	if got := x.AlikeSets(set, filepath.Join(target, "nowhere")); got == nil || len(got) != 0 {
		t.Errorf("%v without a folder", got)
	}

	crate(SetCrate, x.Tracks...) // holds every set: not one of them
	crate("Pop", set...)
	crate(SetCrate+"%%Half", x.Tracks[15:40]...)
	crate(SetCrate+"%%Less", x.Tracks[16:26]...)
	crate(SetCrate+"%%Summer%%Most", append(slices.Clone(set[1:]), set[1])...)
	fixture.Put(t, filepath.Join(target, SetCrate+"%%Broken.crate"), "vrsn\xff\xff\xff\xff")
	if got := names(set); got != "Summer > Most, Half" {
		t.Error(got)
	}
	if got := x.AlikeSets(set, target)[0]; got.Same != 9 || got.Total != 10 {
		t.Errorf("%+v", got)
	}
	if got := names(set[:1]); got != "" {
		t.Errorf("%s for one track", got)
	}

	// another file of a song is the same song, and the case does not count
	other := *set[0]
	other.Path, other.Title = "dj/Copy.mp3", other.Title+" (Clean)"
	x.ByPath[other.Path] = &other
	upper := *set[1]
	upper.Path = strings.ToUpper(upper.Path)
	crate(SetCrate+"%%Copies", &other, &upper)
	if got := names(set[:3]); got != "Copies, Summer > Most" && got != "Summer > Most, Copies" {
		t.Error(got)
	}
}
