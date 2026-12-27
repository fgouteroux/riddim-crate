package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// logLines returns the lines of a log without their time and code, after
// checking both.
func logLines(t *testing.T, l *journal) []string {
	t.Helper()
	data, err := os.ReadFile(l.file)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	op := ""
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\r\n"), "\r\n") {
		p := strings.SplitN(line, " | ", 3)
		if len(p) != 3 {
			t.Fatalf("line: %q", line)
		}
		when, err := time.Parse("2006-01-02 15:04:05.000 -07:00", p[0])
		if err != nil || time.Since(when) > time.Minute || time.Since(when) < -time.Second {
			t.Errorf("time: %q %v", p[0], err)
		}
		if strings.HasPrefix(p[2], "START ") {
			op = p[1]
		}
		if len(p[1]) != 6 || p[1] != op {
			t.Errorf("code %q in %q", p[1], op)
		}
		out = append(out, p[2])
	}
	return out
}

// checkLog compares the beginning of each line.
func checkLog(t *testing.T, l *journal, want ...string) {
	t.Helper()
	got := logLines(t, l)
	ok := len(got) == len(want)
	for i := 0; ok && i < len(got); i++ {
		ok = strings.HasPrefix(got[i], want[i])
	}
	if !ok {
		t.Errorf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	os.Remove(l.file)
}

func TestJournal(t *testing.T) {
	l := &journal{file: filepath.Join(t.TempDir(), "New", journalName)}
	e, err := l.begin("test", "file", `C:\a  b.mp3`, "size", 12)
	if err != nil {
		t.Fatal(err)
	}
	e.end(errors.New("two\r\nlines"))
	checkLog(t, l, `START test | file: C:\a  b.mp3 | size: 12`, "FAILED | error: two lines")

	var none *journal
	if e, err := none.begin("test"); e != nil || err != nil {
		t.Error(e, err)
	} else {
		e.add("x")
		e.end(nil)
	}
	if user, test := newJournal(""), newJournal(`C:\out`); user.file == test.file || filepath.Dir(test.file) != `C:\out` {
		t.Errorf("%s %s", user.file, test.file)
	}
}

func TestLogRemoveCopies(t *testing.T) {
	out, bin := t.TempDir(), t.TempDir()
	root, in := copiesOf(t)
	put(t, filepath.Join(out, "Mine.crate"), string(appendTracks(newCrate(), []string{in("B/one.mp3")})))
	g, srv := startGUI(t, out)
	g.checkClosed = func() error { return nil }
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	g.recycle = func(file string) error {
		if strings.HasSuffix(file, `C\one.mp3`) {
			return errors.New("in use")
		}
		return os.Rename(file, filepath.Join(bin, "1"))
	}
	if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}
	req := request{Source: root, Kind: "same", Tracks: []string{in("B/one.mp3"), in("C/one.mp3"), in("B/long.mp3")}}

	// the log cannot be written: nothing is changed
	before, _ := os.ReadFile(filepath.Join(out, "Mine.crate"))
	g.log = &journal{file: t.TempDir()}
	if code := post(t, srv, "/api/remove-copies?token=secret", req, nil); code == 200 {
		t.Error("removed without a log")
	}
	if left, _ := os.ReadDir(bin); len(left) != 0 {
		t.Error("a file was moved without a log")
	}
	if after, _ := os.ReadFile(filepath.Join(out, "Mine.crate")); string(after) != string(before) {
		t.Error("a crate was changed without a log")
	}

	g.log = &journal{file: filepath.Join(t.TempDir(), journalName)}
	if code := post(t, srv, "/api/remove-copies?token=secret", req, nil); code != 200 {
		t.Fatal(code)
	}
	data, _ := os.ReadFile(g.log.file)
	for _, want := range []string{filepath.Join(root, "B", "one.mp3"), "kept: " + filepath.Join(root, "A", "one.mp3")} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%q is not in\n%s", want, data)
		}
	}
	checkLog(t, g.log, "START remove copies | music: ", "NOT REMOVED | file: ", "crate updated | crate: Mine | tracks changed: 1",
		"REMOVED to the Recycle Bin | file: ", "NOT REMOVED | file: ", "DONE | removed: 1 | not removed: 2")
}

func TestLogStopsRemoval(t *testing.T) {
	out := t.TempDir()
	root, in := copiesOf(t)
	g, srv := startGUI(t, out)
	g.checkClosed = func() error { return nil }
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	g.log = &journal{file: filepath.Join(t.TempDir(), journalName)}
	n := 0
	g.recycle = func(file string) error {
		n++
		os.Remove(g.log.file) // from now on, the log cannot be written
		os.Mkdir(g.log.file, 0o755)
		return nil
	}
	if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}
	var r struct {
		Moved  int
		Failed []struct{ Error string }
	}
	req := request{Source: root, Kind: "same", Tracks: []string{in("B/one.mp3"), in("C/one.mp3")}}
	if code := post(t, srv, "/api/remove-copies?token=secret", req, &r); code != 200 || n != 1 || r.Moved != 1 || len(r.Failed) != 1 {
		t.Errorf("%d: %d files removed, %+v", code, n, r)
	}
}

func TestLogOthers(t *testing.T) {
	out, bin := t.TempDir(), t.TempDir()
	root := t.TempDir()
	song := string(append(id3(3, frame(3, "TIT2", text("A")), frame(3, "TPE1", text("B")), frame(3, "TBPM", text("90"))), mp3(500)...))
	put(t, filepath.Join(root, "ok.mp3"), song)
	put(t, filepath.Join(root, "empty.mp3"), "")
	in := func(name string) string {
		return filepath.ToSlash(strings.TrimPrefix(filepath.Join(root, name), filepath.VolumeName(root)+`\`))
	}
	g, srv := startGUI(t, out)
	g.log = &journal{file: filepath.Join(t.TempDir(), journalName)}
	g.checkClosed = func() error { return nil }
	g.recycle = func(file string) error { return os.Rename(file, filepath.Join(bin, "1")) }
	ok := func(path string, req request) {
		t.Helper()
		var r map[string]any
		if code := post(t, srv, path+"?token=secret", req, &r); code != 200 {
			t.Fatalf("%s: %d %v", path, code, r)
		}
	}

	ok("/api/import", request{Source: root, Name: "Music", Crates: []string{"Music"}})
	checkLog(t, g.log, "START import folders | music: "+root+" | crates in: "+out, "crate created | crate: Music | tracks added: 2", "DONE")

	ok("/api/problems", request{Source: root})
	if _, err := os.Stat(g.log.file); err == nil {
		t.Error("looking for problems is in the log")
	}
	ok("/api/remove-problems", request{Source: root, Tracks: []string{in("empty.mp3")}})
	checkLog(t, g.log, "START remove files with a problem | music: "+root, "REMOVED to the Recycle Bin | file: "+filepath.Join(root, "empty.mp3"),
		"crate updated | crate: Music | tracks changed: 1", "DONE | removed: 1 | not removed: 0")

	ok("/api/save-auto", request{Source: root, Kind: "bpm"})
	if got := logLines(t, g.log); len(got) < 3 || !strings.HasPrefix(got[0], "START save automatic crates (bpm)") || got[len(got)-1] != "DONE" {
		t.Errorf("%q", got)
	}
	os.Remove(g.log.file)

	ok("/api/rekordbox", request{Source: root, Kind: "folders"})
	checkLog(t, g.log, "START export for rekordbox | file: "+filepath.Join(out, rekordboxName), "DONE | playlists: ")
}

func TestLogRestore(t *testing.T) {
	g, srv := startGUI(t, "")
	l := fakeLibrary(t)
	g.log = &journal{file: filepath.Join(t.TempDir(), journalName)}
	g.library = func() (library, error) { return l, nil }
	g.checkClosed = func() error { return nil }
	b := oldBackup(t, l)
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: b.Name}, nil); code != 200 {
		t.Fatal(code)
	}
	checkLog(t, g.log, "START restore a backup | backup: "+b.dir, "DONE | state before: ")
}
