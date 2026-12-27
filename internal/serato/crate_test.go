package serato

import (
	"reflect"
	"slices"
	"testing"
)

func TestCrateRoundTrip(t *testing.T) {
	paths := []string{"Users/François/❌ [A]/déjà.mp3", "b/😀.mp3"}
	got, err := CratePaths(AppendTracks(NewCrate(), paths))
	if err != nil || !reflect.DeepEqual(got, paths) {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestCrateDamaged(t *testing.T) {
	good := AppendTracks(NewCrate(), []string{"a.mp3"})
	for _, b := range [][]byte{nil, []byte("some garbage"), good[:len(good)-1], good[:len(good)-20]} {
		if _, err := CratePaths(b); err == nil {
			t.Errorf("%d bytes: expected an error", len(b))
		}
	}
}

func TestMissingIgnoresCaseAndAccentForm(t *testing.T) {
	if got := missing([]string{"D\u00e9j\u00e0.mp3", "new.mp3"}, []string{"de\u0301ja\u0300.MP3"}); !reflect.DeepEqual(got, []string{"new.mp3"}) {
		t.Fatalf("got %q", got)
	}
}

func TestReplaceTracks(t *testing.T) {
	crate := AppendTracks(NewCrate(), []string{"a", "b", "c", "d"})
	got, n, err := ReplaceTracks(crate, map[string]string{"b": "x", "c": "x", "d": "a"})
	if paths, _ := CratePaths(got); err != nil || n != 3 || !slices.Equal(paths, []string{"a", "x"}) {
		t.Errorf("%v %d %v", paths, n, err)
	}
	if _, _, err := ReplaceTracks([]byte("not a crate"), nil); err == nil {
		t.Error("accepted")
	}
}
