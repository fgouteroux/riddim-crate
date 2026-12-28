package serato

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
)

// apply runs a full import into target and returns the step of each crate.
func apply(t *testing.T, root, target string, update bool) map[string]Step {
	t.Helper()
	folders, err := Scan(root, "T")
	if err != nil {
		t.Fatal(err)
	}
	steps, err := Plan(folders, target, update)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Step{}
	for _, s := range steps {
		got[s.Crate] = s
		if s.Data != nil {
			if err := s.Write(); err != nil {
				t.Fatal(err)
			}
		}
	}
	return got
}

func want(t *testing.T, got map[string]Step, crate string, a action, added int) {
	t.Helper()
	s, ok := got[crate]
	if !ok || s.Action != a || s.Added != added {
		t.Errorf("%s: action %d (+%d), present %v; want %d (+%d)", crate, s.Action, s.Added, ok, a, added)
	}
}

func TestImportThenUpdate(t *testing.T) {
	root, target := t.TempDir(), t.TempDir()
	fixture.Touch(t, filepath.Join(root, "one.mp3"))
	fixture.Touch(t, filepath.Join(root, "._one.mp3"))
	fixture.Touch(t, filepath.Join(root, "cover.jpg"))
	fixture.Touch(t, filepath.Join(root, "Sub [A] ❌", "déjà.MP3"))
	fixture.Touch(t, filepath.Join(root, "_Serato_", "Recording", "mix.wav"))
	if err := os.Mkdir(filepath.Join(root, "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := apply(t, root, target, false)
	want(t, got, "T", Create, 2)
	want(t, got, "T%%Sub [A] ❌", Create, 1)
	want(t, got, "T%%Empty", Empty, 0)
	if len(got) != 3 {
		t.Errorf("%d crates, want 3", len(got))
	}
	before, err := os.ReadFile(filepath.Join(target, "T.crate"))
	if err != nil {
		t.Fatal(err)
	}
	paths, err := CratePaths(before)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if strings.Contains(p, `\`) || strings.Contains(p, ":") || strings.HasPrefix(p, "/") {
			t.Errorf("malformed path: %q", p)
		}
		if _, err := os.Stat(disk.File(disk.Of(root), p)); err != nil {
			t.Error(err)
		}
	}

	want(t, apply(t, root, target, true), "T", Unchanged, 0)

	fixture.Touch(t, filepath.Join(root, "Sub [A] ❌", "CD 1", "new.flac"))
	if err := os.Remove(filepath.Join(root, "one.mp3")); err != nil {
		t.Fatal(err)
	}
	want(t, apply(t, root, target, false), "T", Unchanged, 0)
	got = apply(t, root, target, true)
	want(t, got, "T", Complete, 1)
	want(t, got, "T%%Sub [A] ❌", Complete, 1)

	after, err := os.ReadFile(filepath.Join(target, "T.crate"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(after, before) {
		t.Error("the old crate content changed")
	}
	if paths, err := CratePaths(after); err != nil || len(paths) != 3 {
		t.Errorf("%d tracks, %v; want 3", len(paths), err)
	}

	damaged := after[:len(after)-5]
	if err := os.WriteFile(filepath.Join(target, "T.crate"), damaged, 0o644); err != nil {
		t.Fatal(err)
	}
	want(t, apply(t, root, target, true), "T", Unreadable, 0)
	if now, _ := os.ReadFile(filepath.Join(target, "T.crate")); !bytes.Equal(now, damaged) {
		t.Error("an unreadable crate was modified")
	}
}
