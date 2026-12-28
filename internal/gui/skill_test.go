package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
)

func TestInstallSkill(t *testing.T) {
	g, srv := startGUI(t, t.TempDir())
	if code := post(t, srv, "/api/install-skill?token=secret", request{Kind: "claude"}, nil); code != 400 {
		t.Errorf("%d in test mode", code)
	}
	g.home = t.TempDir()
	bin := t.TempDir()
	g.recycle = func(file string) error { return os.Rename(file, filepath.Join(bin, "old")) }

	states := func() (claude, others string) {
		t.Helper()
		var r map[string]skillState
		if code := post(t, srv, "/api/skills?token=secret", request{}, &r); code != 200 || len(r) != 2 {
			t.Fatalf("%d %+v", code, r)
		}
		return r["claude"].State, r["others"].State
	}
	install := func(kind string, want int) {
		t.Helper()
		if code := post(t, srv, "/api/install-skill?token=secret", request{Kind: kind}, nil); code != want {
			t.Errorf("%s: %d", kind, code)
		}
	}
	if a, b := states(); a != "" || b != "" {
		t.Errorf("%q %q before", a, b)
	}
	install("claude", 200)
	install("claude", 200) // nothing to replace
	install("nobody", 400)
	if a, b := states(); a != "ready" || b != "" {
		t.Errorf("%q %q after one", a, b)
	}
	file := filepath.Join(g.home, ".agents", "skills", "riddimcrate-set", "SKILL.md")
	fixture.Put(t, file, "my own")
	if _, b := states(); b != "other" {
		t.Errorf("%q for another file", b)
	}

	// what the user wrote is never lost
	keep := g.recycle
	g.recycle = func(string) error { return errors.New("no Recycle Bin") }
	install("others", 400)
	if data, _ := os.ReadFile(file); string(data) != "my own" {
		t.Errorf("%q was written over the file of the user", data)
	}
	g.recycle = keep
	install("others", 200)
	if a, b := states(); a != "ready" || b != "ready" {
		t.Errorf("%q %q at the end", a, b)
	}
	if data, _ := os.ReadFile(filepath.Join(bin, "old")); string(data) != "my own" {
		t.Errorf("%q in the bin", data)
	}
	if data, _ := os.ReadFile(file); !strings.HasPrefix(string(data), "---\nname: riddimcrate-set\n") {
		t.Error("this is not a skill")
	}
	if files, _ := os.ReadDir(filepath.Dir(file)); len(files) != 1 {
		t.Errorf("%d files are left", len(files))
	}
}
