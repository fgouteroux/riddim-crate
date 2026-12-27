package job

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

// importAll runs a whole import into a test folder.
func importAll(t *testing.T, o Options) []serato.Step {
	t.Helper()
	j, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := j.Execute(nil); err != nil {
		t.Fatal(err)
	}
	return j.Steps
}

func crateNames(t *testing.T, out string) string {
	t.Helper()
	files, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, strings.TrimSuffix(f.Name(), ".crate"))
	}
	sort.Strings(names)
	return strings.Join(names, " | ")
}

func TestMovedCrates(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "dj")
	add := func(dir string, from, to int) {
		for i := from; i < to; i++ {
			fixture.Touch(t, filepath.Join(root, filepath.FromSlash(dir), fmt.Sprintf("%d.mp3", i)))
		}
	}
	add("Reggae/Roots", 0, 10)
	add("Reggae/Dub", 0, 10)
	add("Soul", 0, 10)

	// each case changes the crates as Serato does, then adds music and imports again
	move := func(from, to string) func(string) {
		return func(out string) {
			if err := os.Rename(filepath.Join(out, from+".crate"), filepath.Join(out, to+".crate")); err != nil {
				t.Fatal(err)
			}
		}
	}
	write := func(name string, tracks ...string) func(string) {
		return func(out string) {
			prefix := filepath.ToSlash(strings.TrimPrefix(root, filepath.VolumeName(root)+`\`)) + "/"
			for i := range tracks {
				tracks[i] = prefix + tracks[i]
			}
			fixture.Put(t, filepath.Join(out, name+".crate"), string(serato.AppendTracks(serato.NewCrate(), tracks)))
		}
	}
	remove := func(name string) func(string) {
		return func(out string) { os.Remove(filepath.Join(out, name+".crate")) }
	}
	all := "dj | dj%%Reggae | dj%%Reggae%%Dub | dj%%Reggae%%Roots | dj%%Soul"
	for name, c := range map[string]struct {
		do   []func(string)
		want string
	}{
		"nothing moved": {nil, all},
		"moved":         {[]func(string){move("dj%%Soul", "Mine%%Soul")}, "Mine%%Soul | dj | dj%%Reggae | dj%%Reggae%%Dub | dj%%Reggae%%Roots"},
		"renamed":       {[]func(string){move("dj%%Soul", "dj%%Slow songs")}, "dj | dj%%Reggae | dj%%Reggae%%Dub | dj%%Reggae%%Roots | dj%%Slow songs"},
		"parent moved with its subcrates": {[]func(string){move("dj%%Reggae", "Jamaica"), move("dj%%Reggae%%Dub", "Jamaica%%Dub"), move("dj%%Reggae%%Roots", "Jamaica%%Roots")},
			"Jamaica | Jamaica%%Dub | Jamaica%%Roots | dj | dj%%Soul"},
		"personal selection":         {[]func(string){remove("dj%%Soul"), write("Party", "Soul/1.mp3", "Soul/2.mp3", "Reggae/Dub/3.mp3")}, "Party | " + all},
		"small selection, same name": {[]func(string){remove("dj%%Soul"), write("Party%%Soul", "Soul/1.mp3", "Soul/2.mp3")}, "Party%%Soul | " + all},
		"program crates":             {[]func(string){move("dj%%Soul", "Auto - BPM%%Soul")}, "Auto - BPM%%Soul | " + all},
	} {
		out := filepath.Join(t.TempDir(), "crates")
		o := Options{Source: root, Out: out, Update: true}
		importAll(t, o)
		for _, f := range c.do {
			f(out)
		}
		importAll(t, o)
		if got := crateNames(t, out); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
		for _, s := range importAll(t, o) {
			if s.Data != nil {
				t.Errorf("%s: %s is not stable", name, s.Crate)
			}
		}
	}

	// new music goes to the crate where it is now, and new subfolders follow
	out := filepath.Join(t.TempDir(), "crates")
	o := Options{Source: root, Out: out, Update: true}
	importAll(t, o)
	move("dj%%Reggae", "Jamaica")(out)
	move("dj%%Reggae%%Dub", "Jamaica%%Dub")(out)
	move("dj%%Reggae%%Roots", "Jamaica%%Roots")(out)
	add("Reggae/Dub", 10, 15)
	add("Reggae/Ska", 0, 5)
	steps := importAll(t, o)
	if got := crateNames(t, out); got != "Jamaica | Jamaica%%Dub | Jamaica%%Roots | Jamaica%%Ska | dj | dj%%Soul" {
		t.Errorf("after new music: %s", got)
	}
	for _, s := range steps {
		if s.Crate == "dj%%Reggae%%Dub" && (s.Place != "Jamaica%%Dub" || s.Added != 5 || s.Action != serato.Complete) {
			t.Errorf("Dub: %+v", s)
		}
	}

	// asking for another main crate makes a separate tree
	o.Name = "Second"
	importAll(t, o)
	if got := crateNames(t, out); !strings.Contains(got, "Second%%Reggae%%Dub") || !strings.Contains(got, "Second%%Soul") {
		t.Errorf("another main crate: %s", got)
	}
}

// Set RIDDIMCRATE_MUSIC and RIDDIMCRATE_CRATES (a folder of crates) to see
// what would be recognized. Nothing is written.
func TestRealMoved(t *testing.T) {
	source, crates := os.Getenv("RIDDIMCRATE_MUSIC"), os.Getenv("RIDDIMCRATE_CRATES")
	if source == "" || crates == "" {
		t.Skip("RIDDIMCRATE_MUSIC or RIDDIMCRATE_CRATES not set")
	}
	j, err := Prepare(Options{Source: source, Out: crates, Update: true})
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, s := range j.Steps {
		count[s.Action.String()]++
		if s.Place != s.Crate {
			count["moved"]++
			t.Logf("%s => %s (%s, +%d)", s.Crate, s.Place, s.Action, s.Added)
		}
	}
	t.Logf("%v", count)
}
