package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGUIRemoveProblems(t *testing.T) {
	root, out, bin := t.TempDir(), t.TempDir(), t.TempDir()
	good := string(append(id3(3, frame(3, "TIT2", text("A")), frame(3, "TPE1", text("B"))), mp3(500)...))
	put(t, filepath.Join(root, "ok.mp3"), good)
	put(t, filepath.Join(root, "empty.mp3"), "")
	put(t, filepath.Join(root, "cut.mp3"), good[:len(good)/2])
	put(t, filepath.Join(root, "locked.mp3"), "")
	in := func(name string) string {
		return filepath.ToSlash(strings.TrimPrefix(filepath.Join(root, name), filepath.VolumeName(root)+`\`))
	}
	// a crate made by Serato has other parts, which must stay as they are
	column := appendChunk(nil, "ovct", []byte("column"))
	mine := append(newCrate(), column...)
	put(t, filepath.Join(out, "Mine.crate"), string(appendTracks(mine, []string{in("ok.mp3"), strings.ToUpper(in("empty.mp3")), in("locked.mp3")})))
	other := appendTracks(newCrate(), []string{in("ok.mp3")})
	put(t, filepath.Join(out, "Other.crate"), string(other))
	put(t, filepath.Join(out, "Broken.crate"), "not a crate")

	g, srv := startGUI(t, out)
	g.checkClosed = func() error { return nil }
	req := request{Source: root, Tracks: []string{in("empty.mp3")}}
	send := func(answer any) int { return post(t, srv, "/api/remove-problems?token=secret", req, answer) }
	if code := post(t, srv, "/api/problems?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}

	g.recycle = nil
	if send(nil) == 200 {
		t.Error("accepted in test mode")
	}
	g.recycle = func(file string) error {
		if filepath.Base(file) == "locked.mp3" {
			return errors.New("in use")
		}
		return os.Rename(file, filepath.Join(bin, filepath.Base(file)))
	}
	g.checkClosed = func() error { return errors.New("open") }
	if send(nil) == 200 {
		t.Error("accepted while Serato is open")
	}
	g.checkClosed = func() error { return nil }
	for _, bad := range [][]string{nil, {in("ok.mp3")}, {in("empty.mp3"), in("ok.mp3")}, {"Windows/notepad.exe"}} {
		req.Tracks = bad
		if send(nil) == 200 {
			t.Errorf("accepted: %v", bad)
		}
	}
	if left, _ := os.ReadDir(bin); len(left) != 0 {
		t.Fatalf("%d files moved by refused requests", len(left))
	}

	var r struct {
		Moved, Crates int
		Failed        []struct{ Name, Error string }
		CrateError    string
	}
	req.Tracks = []string{in("empty.mp3"), in("locked.mp3"), in("empty.mp3")}
	if code := send(&r); code != 200 || r.Moved != 1 || r.Crates != 1 || len(r.Failed) != 1 || r.Failed[0].Error != "in use" || r.CrateError != "" {
		t.Fatalf("%d %+v", code, r)
	}
	got, _ := os.ReadFile(filepath.Join(out, "Mine.crate"))
	if want := appendTracks(append(newCrate(), column...), []string{in("ok.mp3"), in("locked.mp3")}); !bytes.Equal(got, want) {
		t.Errorf("Mine: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "Other.crate")); !bytes.Equal(got, other) {
		t.Error("Other has changed")
	}
	if got, _ := os.ReadFile(filepath.Join(out, "Broken.crate")); string(got) != "not a crate" {
		t.Error("Broken has changed")
	}

	// a file replaced since the check is kept
	put(t, filepath.Join(root, "cut.mp3"), good)
	req.Tracks = []string{in("cut.mp3")}
	if send(nil) == 200 {
		t.Error("a replaced file was accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "cut.mp3")); err != nil {
		t.Error(err)
	}
}
