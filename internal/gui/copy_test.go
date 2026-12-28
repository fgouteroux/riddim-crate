package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

func waitCopy(t *testing.T, get func(string, request, any) int) copyState {
	t.Helper()
	for range 400 {
		var s copyState
		get("copy-status", request{}, &s)
		if !s.Running {
			return s
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("the copy does not end")
	return copyState{}
}

func TestGUICleanCopy(t *testing.T) {
	base := t.TempDir()
	root, drive, out := filepath.Join(base, "dj"), filepath.Join(base, "drive"), filepath.Join(base, "crates")
	os.MkdirAll(drive, 0o755)
	song := func(file string, data []byte, frames ...[]byte) {
		fixture.Put(t, filepath.Join(root, filepath.FromSlash(file)), string(append(fixture.ID3(3, frames...), data...)))
	}
	a, b := fixture.Sound(1, 400_000), fixture.Sound(2, 300_000)
	hurt := bytes.Clone(b)
	hurt[90_000]++ // not in a part read by the fingerprint
	song("Soul/a.mp3", a, fixture.Frame(3, "TBPM", fixture.Text("90")))
	song("Kit/a copy.mp3", a, fixture.Markers(5, 6))
	song("Kit/a again.mp3", a, fixture.Markers(7))
	song("Soul/b.mp3", b)
	song("Kit/b.mp3", hurt)
	song("Kit/only.mp3", fixture.Sound(3, 100_000))
	fixture.Put(t, filepath.Join(root, "Kit", "cover.jpg"), "picture")

	_, srv := startGUI(t, out)
	call := func(path string, r request, answer any) int {
		return post(t, srv, "/api/"+path+"?token=secret", r, answer)
	}
	req := request{Source: root, Dest: drive}
	var plan struct {
		Keep, Files, Cues int
		Dest              string
	}
	if code := call("copy-plan", req, &plan); code != 200 || plan.Keep != 3 || plan.Files != 3 || plan.Cues != 1 || plan.Dest != filepath.Join(drive, "dj") {
		t.Fatalf("plan: %d %+v", code, plan)
	}
	if files, _ := os.ReadDir(drive); len(files) != 0 {
		t.Fatal("the plan wrote files")
	}

	if code := call("copy-start", req, nil); code != 200 {
		t.Fatalf("start: %d", code)
	}
	s := waitCopy(t, call)
	if s.Error != "" || s.Result == nil || s.Result.Copied != 4 || len(s.Result.Problems) != 0 {
		t.Fatalf("copy: %+v %+v", s, s.Result)
	}
	var got []string
	filepath.Walk(drive, func(p string, i os.FileInfo, _ error) error {
		if !i.IsDir() {
			rel, _ := filepath.Rel(drive, p)
			got = append(got, filepath.ToSlash(rel))
			x, _ := os.ReadFile(p)
			y, _ := os.ReadFile(filepath.Join(base, rel))
			if !bytes.Equal(x, y) {
				t.Errorf("%s differs", rel)
			}
		}
		return nil
	})
	if s := strings.Join(got, " "); s != "dj/Kit/a copy.mp3 dj/Kit/b.mp3 dj/Kit/only.mp3 dj/Soul/b.mp3" {
		t.Errorf("files: %s", s)
	}
	crate := func(name string) string {
		data, err := os.ReadFile(filepath.Join(out, name+".crate"))
		if err != nil {
			t.Fatal(err)
		}
		paths, err := serato.CratePaths(data)
		if err != nil {
			t.Fatal(err)
		}
		prefix := disk.Track(disk.Of(drive), drive) + "/"
		for i, p := range paths {
			paths[i] = strings.TrimPrefix(p, prefix)
		}
		return strings.Join(paths, " ")
	}
	if got := crate("dj%%Soul"); got != "dj/Kit/a copy.mp3 dj/Soul/b.mp3" {
		t.Errorf("Soul: %s", got)
	}
	if got := crate("dj%%Kit"); got != "dj/Kit/a copy.mp3 dj/Kit/b.mp3 dj/Kit/only.mp3" {
		t.Errorf("Kit: %s", got)
	}

	// again, after an interruption: one file is missing, one has new tags, one is not ours
	os.Remove(filepath.Join(drive, "dj", "Soul", "b.mp3"))
	retagged := append(fixture.ID3(3, fixture.Markers(1)), fixture.Sound(3, 100_000)...)
	fixture.Put(t, filepath.Join(drive, "dj", "Kit", "only.mp3"), string(retagged))
	fixture.Put(t, filepath.Join(drive, "dj", "Kit", "b.mp3"), "mine")
	call("copy-start", req, nil)
	s = waitCopy(t, call)
	if s.Error != "" || s.Result.Copied != 1 || s.Result.Already != 2 || len(s.Result.Problems) != 1 {
		t.Errorf("second copy: %+v %+v", s, s.Result)
	}
	if x, _ := os.ReadFile(filepath.Join(drive, "dj", "Kit", "only.mp3")); !bytes.Equal(x, retagged) {
		t.Error("a file already there was overwritten")
	}
	if x, _ := os.ReadFile(filepath.Join(drive, "dj", "Kit", "b.mp3")); string(x) != "mine" {
		t.Error("another file was overwritten")
	}
}
