package gui

import (
	"os"
	"path/filepath"
	"testing"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/music"
)

func TestGUIProblems(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	fixture.Put(t, filepath.Join(root, "ok.mp3"), string(append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("A")), fixture.Frame(3, "TPE1", fixture.Text("B"))), fixture.MP3(500)...)))
	fixture.Put(t, filepath.Join(root, "BUSYSI~1.mp3"), string(append(fixture.ID3(3, fixture.Frame(3, "TPE1", fixture.Text("B"))), fixture.MP3(500)...)))
	fixture.Put(t, filepath.Join(root, "empty.mp3"), "")
	_, srv := startGUI(t, out)
	req := request{Source: root, Kind: "problems"}
	var d struct {
		Kinds []struct {
			ID   string
			Rows []struct{ Path, Problem string }
		}
		Tracks int
	}
	for range 2 { // the second time uses what was already checked
		if code := post(t, srv, "/api/problems?token=secret", req, &d); code != 200 || d.Tracks != 3 || len(d.Kinds) != len(music.ProblemKinds) {
			t.Fatalf("%d %+v", code, d)
		}
		got := map[string]int{}
		for _, k := range d.Kinds {
			got[k.ID] = len(k.Rows)
		}
		if got["broken"] != 1 || got["name"] != 1 || got["tags"] != 2 || got["cut"]+got["damaged"]+got["type"] != 0 {
			t.Errorf("%v", got)
		}
	}
	if code := post(t, srv, "/api/save-auto?token=secret", req, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "Auto - Problems%%Unreadable.crate")); err != nil {
		t.Error(err)
	}
}
