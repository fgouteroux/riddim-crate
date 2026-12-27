package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// apply runs a full import into target and returns the step of each crate.
func apply(t *testing.T, root, target string, update bool) map[string]step {
	t.Helper()
	folders, err := scan(root, "T")
	if err != nil {
		t.Fatal(err)
	}
	steps, err := plan(folders, target, update)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]step{}
	for _, s := range steps {
		got[s.crate] = s
		if s.data != nil {
			if err := s.write(); err != nil {
				t.Fatal(err)
			}
		}
	}
	return got
}

func want(t *testing.T, got map[string]step, crate string, a action, added int) {
	t.Helper()
	s, ok := got[crate]
	if !ok || s.action != a || s.added != added {
		t.Errorf("%s: action %d (+%d), present %v; want %d (+%d)", crate, s.action, s.added, ok, a, added)
	}
}

func TestCrateRoundTrip(t *testing.T) {
	paths := []string{"Users/François/❌ [A]/déjà.mp3", "b/😀.mp3"}
	got, err := cratePaths(appendTracks(newCrate(), paths))
	if err != nil || !reflect.DeepEqual(got, paths) {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestCrateDamaged(t *testing.T) {
	good := appendTracks(newCrate(), []string{"a.mp3"})
	for _, b := range [][]byte{nil, []byte("some garbage"), good[:len(good)-1], good[:len(good)-20]} {
		if _, err := cratePaths(b); err == nil {
			t.Errorf("%d bytes: expected an error", len(b))
		}
	}
}

func TestMissingIgnoresCaseAndAccentForm(t *testing.T) {
	if got := missing([]string{"D\u00e9j\u00e0.mp3", "new.mp3"}, []string{"de\u0301ja\u0300.MP3"}); !reflect.DeepEqual(got, []string{"new.mp3"}) {
		t.Fatalf("got %q", got)
	}
}

func TestImportThenUpdate(t *testing.T) {
	root, target := t.TempDir(), t.TempDir()
	touch(t, filepath.Join(root, "one.mp3"))
	touch(t, filepath.Join(root, "._one.mp3"))
	touch(t, filepath.Join(root, "cover.jpg"))
	touch(t, filepath.Join(root, "Sub [A] ❌", "déjà.MP3"))
	touch(t, filepath.Join(root, "_Serato_", "Recording", "mix.wav"))
	if err := os.Mkdir(filepath.Join(root, "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := apply(t, root, target, false)
	want(t, got, "T", create, 2)
	want(t, got, "T%%Sub [A] ❌", create, 1)
	want(t, got, "T%%Empty", empty, 0)
	if len(got) != 3 {
		t.Errorf("%d crates, want 3", len(got))
	}
	before, err := os.ReadFile(filepath.Join(target, "T.crate"))
	if err != nil {
		t.Fatal(err)
	}
	paths, err := cratePaths(before)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if strings.Contains(p, `\`) || strings.Contains(p, ":") || strings.HasPrefix(p, "/") {
			t.Errorf("malformed path: %q", p)
		}
		if _, err := os.Stat(filepath.VolumeName(root) + "/" + p); err != nil {
			t.Error(err)
		}
	}

	want(t, apply(t, root, target, true), "T", unchanged, 0)

	touch(t, filepath.Join(root, "Sub [A] ❌", "CD 1", "new.flac"))
	if err := os.Remove(filepath.Join(root, "one.mp3")); err != nil {
		t.Fatal(err)
	}
	want(t, apply(t, root, target, false), "T", unchanged, 0)
	got = apply(t, root, target, true)
	want(t, got, "T", complete, 1)
	want(t, got, "T%%Sub [A] ❌", complete, 1)

	after, err := os.ReadFile(filepath.Join(target, "T.crate"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(after, before) {
		t.Error("the old crate content changed")
	}
	if paths, err := cratePaths(after); err != nil || len(paths) != 3 {
		t.Errorf("%d tracks, %v; want 3", len(paths), err)
	}

	damaged := after[:len(after)-5]
	if err := os.WriteFile(filepath.Join(target, "T.crate"), damaged, 0o644); err != nil {
		t.Fatal(err)
	}
	want(t, apply(t, root, target, true), "T", unreadable, 0)
	if now, _ := os.ReadFile(filepath.Join(target, "T.crate")); !bytes.Equal(now, damaged) {
		t.Error("an unreadable crate was modified")
	}
}
