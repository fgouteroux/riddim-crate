package main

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
)

// copiesOf makes a music folder with copies, and the function that gives the
// path of a file as in the crates.
func copiesOf(t *testing.T) (string, func(string) string) {
	root := t.TempDir()
	song := func(title string, n int) string {
		return string(append(id3(3, frame(3, "TIT2", text(title)), frame(3, "TPE1", text("X"))), mp3(n)...))
	}
	put(t, filepath.Join(root, "A", "one.mp3"), song("One", 500))
	put(t, filepath.Join(root, "B", "one.mp3"), song("One", 500))
	put(t, filepath.Join(root, "C", "one.mp3"), song("One again", 500))
	put(t, filepath.Join(root, "A", "two.mp3"), song("One", 700)) // same title, other recording
	put(t, filepath.Join(root, "A", "alone.mp3"), song("Alone", 900))
	// a copy that differs where the fingerprint does not look
	long := []byte(song("Long", 2000))
	put(t, filepath.Join(root, "A", "long.mp3"), string(long))
	long[len(long)/3] ^= 1
	put(t, filepath.Join(root, "B", "long.mp3"), string(long))
	return root, func(name string) string {
		return filepath.ToSlash(strings.TrimPrefix(filepath.Join(root, name), filepath.VolumeName(root)+`\`))
	}
}

func TestGUIRemoveCopies(t *testing.T) {
	out, bin := t.TempDir(), t.TempDir()
	root, in := copiesOf(t)
	column := appendChunk(nil, "ovct", []byte("column"))
	mine := append(newCrate(), column...)
	put(t, filepath.Join(out, "Mine.crate"), string(appendTracks(mine, []string{in("A/alone.mp3"), strings.ToUpper(in("B/one.mp3")), in("A/two.mp3")})))
	put(t, filepath.Join(out, "Both.crate"), string(appendTracks(newCrate(), []string{in("B/one.mp3"), in("A/one.mp3"), in("C/one.mp3")})))
	other := appendTracks(newCrate(), []string{in("A/alone.mp3")})
	put(t, filepath.Join(out, "Other.crate"), string(other))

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
		if strings.HasSuffix(file, `C\one.mp3`) {
			return errors.New("in use")
		}
		// the crates no longer name the file when it goes
		key := pathKey(filepath.ToSlash(strings.TrimPrefix(file, filepath.VolumeName(file)+`\`)))
		for _, c := range []string{"Mine", "Both"} {
			data, _ := os.ReadFile(filepath.Join(out, c+".crate"))
			paths, _ := cratePaths(data)
			if slices.ContainsFunc(paths, func(p string) bool { return pathKey(p) == key }) {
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
		"Mine":  appendTracks(append(newCrate(), column...), []string{in("A/alone.mp3"), in("A/one.mp3"), in("A/two.mp3")}),
		"Both":  appendTracks(newCrate(), []string{in("A/one.mp3")}),
		"Other": other,
	} {
		if got, _ := os.ReadFile(filepath.Join(out, name+".crate")); !bytes.Equal(got, want) {
			paths, _ := cratePaths(got)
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
	put(t, filepath.Join(root, "C", "one.mp3"), "changed")
	if send("same", &r, "C/one.mp3") == 200 {
		t.Error("a replaced file was accepted")
	}
}

func TestReplaceTracks(t *testing.T) {
	crate := appendTracks(newCrate(), []string{"a", "b", "c", "d"})
	got, n, err := replaceTracks(crate, map[string]string{"b": "x", "c": "x", "d": "a"})
	if paths, _ := cratePaths(got); err != nil || n != 3 || !slices.Equal(paths, []string{"a", "x"}) {
		t.Errorf("%v %d %v", paths, n, err)
	}
	if _, _, err := replaceTracks([]byte("not a crate"), nil); err == nil {
		t.Error("accepted")
	}
}

func TestBinRoom(t *testing.T) {
	room, err := binRoom(filepath.VolumeName(t.TempDir()))
	t.Logf("%.1f GB %v", float64(room)/(1<<30), err)
	if err == nil && (room < 0 || room > 1<<44) {
		t.Error(room)
	}
}

// Set RIDDIMCRATE_SERVE to a number of seconds to try the window on false copies.
func TestServeCopies(t *testing.T) {
	wait, err := time.ParseDuration(os.Getenv("RIDDIMCRATE_SERVE") + "s")
	if err != nil {
		t.Skip("not asked")
	}
	out, bin := t.TempDir(), t.TempDir()
	root, in := copiesOf(t)
	put(t, filepath.Join(out, "Mine.crate"), string(appendTracks(newCrate(), []string{in("B/one.mp3")})))
	g, srv := startGUI(t, out)
	g.initial.source = root
	g.checkClosed = func() error { return nil }
	g.library = func() (library, error) { return library{}, errors.New("none") }
	g.settings = filepath.Join(out, "settings.json")
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	n := 0
	g.recycle = func(file string) error { n++; return os.Rename(file, filepath.Join(bin, fmt.Sprint(n))) }
	fmt.Println(srv.URL + "/?token=secret")
	time.Sleep(wait)
	fmt.Println("removed:", n)
	srv.CloseClientConnections()
}
