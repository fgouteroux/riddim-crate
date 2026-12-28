package gui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

func TestGUIRemoveCopies(t *testing.T) {
	out, bin := t.TempDir(), t.TempDir()
	root, in := fixture.CopiesOf(t)
	column := serato.AppendChunk(nil, "ovct", []byte("column"))
	mine := append(serato.NewCrate(), column...)
	fixture.Put(t, filepath.Join(out, "Mine.crate"), string(serato.AppendTracks(mine, []string{in("A/alone.mp3"), strings.ToUpper(in("B/one.mp3")), in("A/two.mp3")})))
	fixture.Put(t, filepath.Join(out, "Both.crate"), string(serato.AppendTracks(serato.NewCrate(), []string{in("B/one.mp3"), in("A/one.mp3"), in("C/one.mp3")})))
	other := serato.AppendTracks(serato.NewCrate(), []string{in("A/alone.mp3")})
	fixture.Put(t, filepath.Join(out, "Other.crate"), string(other))

	g, srv := startGUI(t, out)
	g.checkClosed = func() error { return nil }
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	scan := func() {
		if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, nil); code != 200 {
			t.Fatal(code)
		}
	}
	scan()
	type result struct {
		Moved, Crates int
		Failed        []struct{ Name, Error string }
	}
	send := func(kind string, r *result, names ...string) int {
		req := request{Source: root, Kind: kind}
		for _, n := range names {
			req.Tracks = append(req.Tracks, in(n))
		}
		*r = result{}
		return post(t, srv, "/api/remove-copies?token=secret", req, r)
	}
	var r result
	moved := 0
	if send("same", &r, "B/one.mp3") == 200 {
		t.Error("accepted in test mode")
	}
	g.recycle = func(file string) error {
		if strings.HasSuffix(file, filepath.Join("C", "one.mp3")) {
			return errors.New("in use")
		}
		// the crates no longer name the file when it goes
		key := serato.PathKey(disk.Track(disk.Of(file), file))
		for _, c := range []string{"Mine", "Both"} {
			data, _ := os.ReadFile(filepath.Join(out, c+".crate"))
			paths, _ := serato.CratePaths(data)
			if slices.ContainsFunc(paths, func(p string) bool { return serato.PathKey(p) == key }) {
				t.Errorf("%s still names %s", c, file)
			}
		}
		moved++
		return os.Rename(file, filepath.Join(bin, fmt.Sprint(moved)))
	}
	g.checkClosed = func() error { return errors.New("open") }
	if send("same", &r, "B/one.mp3") == 200 {
		t.Error("accepted while Serato is open")
	}
	g.checkClosed = func() error { return nil }
	g.binRoom = func(string) (int64, error) { return 100, nil }
	if send("same", &r, "B/one.mp3") == 200 {
		t.Error("accepted with a full Recycle Bin")
	}
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	for _, bad := range [][]string{{}, {"A/alone.mp3"}, {"A/one.mp3", "B/one.mp3", "C/one.mp3"}, {"B/one.mp3", "A/alone.mp3"}, {"A/two.mp3"}, {"none.mp3"}} {
		if send("same", &r, bad...) == 200 {
			t.Errorf("accepted: %v", bad)
		}
	}
	if moved != 0 {
		t.Fatalf("%d files moved by refused requests", moved)
	}

	// not the same all along: kept, with its crates
	if code := send("same", &r, "B/long.mp3"); code != 200 || r.Moved != 0 || r.Crates != 0 || len(r.Failed) != 1 {
		t.Errorf("%d %+v", code, r)
	}
	if code := send("same", &r, "B/one.mp3", "C/one.mp3", "B/one.mp3"); code != 200 || r.Moved != 1 || r.Crates != 2 || len(r.Failed) != 1 || r.Failed[0].Error != "in use" {
		t.Fatalf("%d %+v", code, r)
	}
	for name, want := range map[string][]byte{
		"Mine":  serato.AppendTracks(append(serato.NewCrate(), column...), []string{in("A/alone.mp3"), in("A/one.mp3"), in("A/two.mp3")}),
		"Both":  serato.AppendTracks(serato.NewCrate(), []string{in("A/one.mp3")}),
		"Other": other,
	} {
		if got, _ := os.ReadFile(filepath.Join(out, name+".crate")); !bytes.Equal(got, want) {
			paths, _ := serato.CratePaths(got)
			t.Errorf("%s: %v", name, paths)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "A", "one.mp3")); err != nil {
		t.Error(err)
	}

	// another recording of the same title
	scan()
	if code := send("title", &r, "A/two.mp3"); code != 200 || r.Moved != 1 || r.Crates != 1 {
		t.Errorf("%d %+v", code, r)
	}
	// a file replaced since the search
	fixture.Put(t, filepath.Join(root, "C", "one.mp3"), "changed")
	if send("same", &r, "C/one.mp3") == 200 {
		t.Error("a replaced file was accepted")
	}
}

// Set RIDDIMCRATE_SERVE to a number of seconds to try the window on false copies.
func TestServeCopies(t *testing.T) {
	wait, err := time.ParseDuration(os.Getenv("RIDDIMCRATE_SERVE") + "s")
	if err != nil {
		t.Skip("not asked")
	}
	out, bin := t.TempDir(), t.TempDir()
	root, in := fixture.CopiesOf(t)
	fixture.Put(t, filepath.Join(out, "Mine.crate"), string(serato.AppendTracks(serato.NewCrate(), []string{in("B/one.mp3")})))
	g, srv := startGUI(t, out)
	g.initial.Source = root
	g.checkClosed = func() error { return nil }
	g.library = func() (serato.Library, error) { return serato.Library{}, errors.New("none") }
	g.settings = filepath.Join(out, "settings.json")
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	n := 0
	g.recycle = func(file string) error { n++; return os.Rename(file, filepath.Join(bin, fmt.Sprint(n))) }
	fmt.Println(srv.URL + "/?token=secret")
	time.Sleep(wait)
	fmt.Println("removed:", n)
	srv.CloseClientConnections()
}
