package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/job"
)

type logAnswer struct {
	Operations []struct {
		Code, Action, State string
		Fields, Result      [][2]string
		Lines               []struct {
			Event  string
			Fields [][2]string
		}
		Total int
	}
	Total int
	Empty bool
}

func TestReadLog(t *testing.T) {
	g, srv := startGUI(t, t.TempDir())
	read := func(req request) (a logAnswer) {
		t.Helper()
		if code := post(t, srv, "/api/log?token=secret", req, &a); code != 200 {
			t.Fatal(code)
		}
		return a
	}
	if a := read(request{}); !a.Empty || a.Operations == nil {
		t.Errorf("no log: %+v", a)
	}
	g.log = &job.Journal{File: filepath.Join(t.TempDir(), job.JournalName)}
	if a := read(request{}); !a.Empty {
		t.Errorf("no file: %+v", a)
	}

	// an old operation, and lines that cannot be read
	fixture.Put(t, g.log.File, "\ufeffnot a line\r\n2020-01-02 10:00:00.000 +01:00 | OLDONE | START import folders | music: E:\\Old\r\n"+
		"2020-01-02 10:00:01.000 +01:00 | OLDONE | DONE\r\n2020-01-02 10:00:01.000 +01:00 | NOBODY | DONE\r\nyesterday | OLDONE | DONE\r\n")
	e, err := g.log.Begin("remove copies", "music", `E:\Music`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 250 {
		e.Add("REMOVED to the Recycle Bin", "file", fmt.Sprintf(`E:\Music\Été: song %d.mp3`, i), "bytes", i)
	}
	e.Add("NOT REMOVED", "file", `E:\Music\last.mp3`, "reason", "in use")
	e.Add("crate updated", "crate", "Music%%Soul", "tracks changed", 3)
	e.End(nil, "removed", 250)
	e, _ = g.log.Begin("clean copy", "to", `F:\`)
	e.End(errors.New("disk | full"))
	g.log.Begin("restore a backup", "backup", "x")

	a := read(request{})
	if len(a.Operations) != 4 || a.Total != 4 || a.Empty {
		t.Fatalf("%+v", a)
	}
	if o := a.Operations; o[0].State != "" || o[1].State != "failed" || o[1].Result[0] != [2]string{"error", "disk | full"} || o[2].State != "done" || o[3].Code != "OLDONE" {
		t.Errorf("%+v", o)
	}
	o := a.Operations[2]
	if o.Total != 252 || len(o.Lines) != logPage || o.Lines[1].Fields[0] != [2]string{"file", `E:\Music\Été: song 1.mp3`} || o.Result[0][1] != "250" {
		t.Errorf("%d lines of %d: %+v", len(o.Lines), o.Total, o.Lines[:2])
	}
	if a := read(request{Op: o.Code, Index: 200}); len(a.Operations) != 1 || len(a.Operations[0].Lines) != 52 || a.Operations[0].Lines[0].Fields[0][1] != `E:\Music\Été: song 200.mp3` {
		t.Errorf("rest: %+v", a)
	}
	if a := read(request{Op: o.Code, Index: 9999}); len(a.Operations[0].Lines) != 0 {
		t.Error("lines after the end")
	}

	for _, tc := range []struct {
		req               request
		operations, lines int
	}{
		{request{Days: 1}, 3, 252},
		{request{Kind: job.LogRemoved}, 1, 250},
		{request{Kind: job.LogCrates}, 1, 1},
		{request{Kind: job.LogFailed}, 3, 1},  // with the one that failed and the one without an end
		{request{Query: "ÉTÉ 249.mp3"}, 1, 1}, // "249" alone can also be in the time
		{request{Query: `e:\old`}, 1, 0},
		{request{Query: "last", Kind: job.LogRemoved}, 0, 0},
		{request{Query: "nowhere"}, 0, 0},
	} {
		a, lines := read(tc.req), 0
		for _, o := range a.Operations {
			lines += o.Total
		}
		if len(a.Operations) != tc.operations || lines != tc.lines {
			t.Errorf("%+v: %d operations, %d lines", tc.req, len(a.Operations), lines)
		}
	}

	os.Remove(g.log.File)
	os.Mkdir(g.log.File, 0o755)
	if code := post(t, srv, "/api/log?token=secret", request{}, nil); code != 400 {
		t.Errorf("a log that cannot be read: %d", code)
	}
}
