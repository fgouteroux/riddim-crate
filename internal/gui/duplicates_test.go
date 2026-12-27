package gui

import (
	"os"
	"path/filepath"
	"testing"

	"riddim-crate/internal/fixture"
)

func TestGUIDuplicates(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	fixture.Put(t, filepath.Join(root, "a.wav"), string(fixture.Sound(1, 100_000)))
	fixture.Put(t, filepath.Join(root, "b.wav"), string(fixture.Sound(1, 100_000)))
	_, srv := startGUI(t, out)
	req := request{Source: root, Kind: "duplicates"}
	var d struct {
		Same, Title [][]copyRow
		Wasted      int64
	}
	if code := post(t, srv, "/api/duplicates?token=secret", req, &d); code != 200 || len(d.Same) != 1 || d.Title == nil || d.Wasted != 100_000 {
		t.Fatalf("%d %+v", code, d)
	}
	if code := post(t, srv, "/api/save-auto?token=secret", req, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "Auto - Duplicates%%Same recording.crate")); err != nil {
		t.Error(err)
	}
	req.Track = "elsewhere.wav"
	if code := post(t, srv, "/api/reveal?token=secret", req, nil); code != 400 {
		t.Errorf("unknown track accepted: %d", code)
	}
}
