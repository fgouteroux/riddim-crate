package gui

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/job"
)

func TestGUIRepair(t *testing.T) {
	root, bin := t.TempDir(), t.TempDir()
	tag, sound := string(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("Retreat")), fixture.Frame(3, "TPE1", fixture.Text("Cutty Ranks")))), string(fixture.MP3(500))
	wav := tag + "RIFF\x00\x00\x00\x00WAVEfmt \x04\x00\x00\x00\x55\x00\x02\x00data" + string(binary.LittleEndian.AppendUint32(nil, uint32(len(sound)))) + sound
	for name, content := range map[string]string{"wrapped.mp3": wav, "locked.mp3": wav, "stays.mp3": wav, "cut.mp3": wav[:90_000], "ok.mp3": tag + sound, "empty.mp3": ""} {
		fixture.Put(t, filepath.Join(root, name), content)
	}
	in := func(name string) string {
		return filepath.ToSlash(strings.TrimPrefix(filepath.Join(root, name), filepath.VolumeName(root)+`\`))
	}
	g, srv := startGUI(t, "")
	g.log = &job.Journal{File: filepath.Join(t.TempDir(), job.JournalName)}
	var r struct {
		Repaired int
		Failed   []struct{ Name, Error string }
	}
	send := func(names ...string) int {
		req := request{Source: root}
		for _, n := range names {
			req.Tracks = append(req.Tracks, in(n))
		}
		return post(t, srv, "/api/repair-problems?token=secret", req, &r)
	}
	repairable := func() (names string) {
		var d struct{ Kinds []problemList }
		if code := post(t, srv, "/api/problems?token=secret", request{Source: root}, &d); code != 200 {
			t.Fatal(code)
		}
		for _, k := range d.Kinds {
			for _, row := range k.Rows {
				if row.Repair {
					names += filepath.Base(row.Path) + " "
				}
			}
		}
		return names
	}
	if got := repairable(); got != "cut.mp3 locked.mp3 stays.mp3 wrapped.mp3 " {
		t.Fatalf("repairable: %s", got)
	}

	g.checkClosed = func() error { return nil }
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	g.recycle = nil
	if send("wrapped.mp3") == 200 {
		t.Error("accepted in test mode")
	}
	g.recycle = func(file string) error {
		switch filepath.Base(file) {
		case "locked.mp3":
			return errors.New("in use")
		case "stays.mp3":
			return nil
		}
		return os.Rename(file, filepath.Join(bin, filepath.Base(file)))
	}
	g.checkClosed = func() error { return errors.New("open") }
	if send("wrapped.mp3") == 200 {
		t.Error("accepted while Serato is open")
	}
	g.checkClosed = func() error { return nil }
	for _, bad := range [][]string{nil, {"ok.mp3"}, {"empty.mp3"}, {"wrapped.mp3", "empty.mp3"}, {"none.mp3"}} {
		if send(bad...) == 200 {
			t.Errorf("accepted: %v", bad)
		}
	}
	g.binRoom = func(string) (int64, error) { return 10, nil }
	if send("wrapped.mp3") == 200 {
		t.Error("accepted with a full Recycle Bin")
	}
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }

	if code := send("wrapped.mp3", "locked.mp3", "stays.mp3", "cut.mp3", "wrapped.mp3"); code != 200 || r.Repaired != 1 || len(r.Failed) != 3 {
		t.Fatalf("%d %+v", code, r)
	}
	for name, want := range map[string]string{"wrapped.mp3": tag + sound, "locked.mp3": wav, "stays.mp3": wav, "cut.mp3": wav[:90_000]} {
		if got, _ := os.ReadFile(filepath.Join(root, name)); string(got) != want {
			t.Errorf("%s: %d bytes, want %d", name, len(got), len(want))
		}
	}
	if got, _ := os.ReadFile(filepath.Join(bin, "wrapped.mp3")); string(got) != wav {
		t.Error("the original is not in the bin")
	}
	if left, _ := os.ReadDir(root); len(left) != 6 {
		t.Errorf("files left: %v", left)
	}
	if got := repairable(); got != "cut.mp3 locked.mp3 stays.mp3 " {
		t.Errorf("after the repair: %s", got)
	}
	checkLog(t, g.log, "START repair files | music: "+root, "REMOVED to the Recycle Bin | file: "+filepath.Join(root, "wrapped.mp3"),
		"REPAIRED | file: "+filepath.Join(root, "wrapped.mp3"), "NOT REPAIRED | file: ", "NOT REPAIRED | file: ", "NOT REPAIRED | file: ", "DONE | repaired: 1 | not repaired: 3")
}
