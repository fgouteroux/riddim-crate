package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/job"
	"riddim-crate/internal/serato"
)

// logLines returns the lines of a log without their time and code, after
// checking both.
func logLines(t *testing.T, l *job.Journal) []string {
	t.Helper()
	data, err := os.ReadFile(l.File)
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
func checkLog(t *testing.T, l *job.Journal, want ...string) {
	t.Helper()
	got := logLines(t, l)
	ok := len(got) == len(want)
	for i := 0; ok && i < len(got); i++ {
		ok = strings.HasPrefix(got[i], want[i])
	}
	if !ok {
		t.Errorf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	os.Remove(l.File)
}

func TestJournal(t *testing.T) {
	l := &job.Journal{File: filepath.Join(t.TempDir(), "New", job.JournalName)}
	e, err := l.Begin("test", "file", `C:\a  b.mp3`, "size", 12)
	if err != nil {
		t.Fatal(err)
	}
	e.End(errors.New("two\r\nlines"))
	checkLog(t, l, `START test | file: C:\a  b.mp3 | size: 12`, "FAILED | error: two lines")

	var none *job.Journal
	if e, err := none.Begin("test"); e != nil || err != nil {
		t.Error(e, err)
	} else {
		e.Add("x")
		e.End(nil)
	}
	if user, test := job.NewJournal(""), job.NewJournal(`C:\out`); user.File == test.File || filepath.Dir(test.File) != `C:\out` {
		t.Errorf("%s %s", user.File, test.File)
	}
}

func TestLogRemoveCopies(t *testing.T) {
	out, bin := t.TempDir(), t.TempDir()
	root, in := fixture.CopiesOf(t)
	fixture.Put(t, filepath.Join(out, "Mine.crate"), string(serato.AppendTracks(serato.NewCrate(), []string{in("B/one.mp3")})))
	g, srv := startGUI(t, out)
	g.checkClosed = func() error { return nil }
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	g.recycle = func(file string) error {
		if strings.HasSuffix(file, filepath.Join("C", "one.mp3")) {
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
	g.log = &job.Journal{File: t.TempDir()}
	if code := post(t, srv, "/api/remove-copies?token=secret", req, nil); code == 200 {
		t.Error("removed without a log")
	}
	if left, _ := os.ReadDir(bin); len(left) != 0 {
		t.Error("a file was moved without a log")
	}
	if after, _ := os.ReadFile(filepath.Join(out, "Mine.crate")); string(after) != string(before) {
		t.Error("a crate was changed without a log")
	}

	g.log = &job.Journal{File: filepath.Join(t.TempDir(), job.JournalName)}
	if code := post(t, srv, "/api/remove-copies?token=secret", req, nil); code != 200 {
		t.Fatal(code)
	}
	data, _ := os.ReadFile(g.log.File)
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
	root, in := fixture.CopiesOf(t)
	g, srv := startGUI(t, out)
	g.checkClosed = func() error { return nil }
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	g.log = &job.Journal{File: filepath.Join(t.TempDir(), job.JournalName)}
	n := 0
	g.recycle = func(file string) error {
		n++
		os.Remove(g.log.File) // from now on, the log cannot be written
		os.Mkdir(g.log.File, 0o755)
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
	song := string(append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("A")), fixture.Frame(3, "TPE1", fixture.Text("B")), fixture.Frame(3, "TBPM", fixture.Text("90"))), fixture.MP3(500)...))
	fixture.Put(t, filepath.Join(root, "ok.mp3"), song)
	fixture.Put(t, filepath.Join(root, "empty.mp3"), "")
	in := func(name string) string {
		return disk.Track(disk.Of(root), filepath.Join(root, name))
	}
	g, srv := startGUI(t, out)
	g.log = &job.Journal{File: filepath.Join(t.TempDir(), job.JournalName)}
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
	if _, err := os.Stat(g.log.File); err == nil {
		t.Error("looking for problems is in the log")
	}
	ok("/api/remove-problems", request{Source: root, Tracks: []string{in("empty.mp3")}})
	checkLog(t, g.log, "START remove files with a problem | music: "+root, "REMOVED to the Recycle Bin | file: "+filepath.Join(root, "empty.mp3"),
		"crate updated | crate: Music | tracks changed: 1", "DONE | removed: 1 | not removed: 0")

	ok("/api/save-auto", request{Source: root, Kind: "bpm"})
	if got := logLines(t, g.log); len(got) < 3 || !strings.HasPrefix(got[0], "START save automatic crates (bpm)") || got[len(got)-1] != "DONE" {
		t.Errorf("%q", got)
	}
	os.Remove(g.log.File)

	ok("/api/rekordbox", request{Source: root, Kind: "folders"})
	checkLog(t, g.log, "START export for rekordbox | file: "+filepath.Join(out, rekordboxName), "DONE | playlists: ")
}

func TestLogRestore(t *testing.T) {
	g, srv := startGUI(t, "")
	l := fakeLibrary(t)
	g.log = &job.Journal{File: filepath.Join(t.TempDir(), job.JournalName)}
	g.library = func() (serato.Library, error) { return l, nil }
	g.checkClosed = func() error { return nil }
	b := oldBackup(t, l)
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: b.Dir}, nil); code != 200 {
		t.Fatal(code)
	}
	checkLog(t, g.log, "START restore a backup | backup: "+b.Dir, "DONE | state before: ")
}
