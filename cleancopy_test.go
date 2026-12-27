package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func markers(cues ...byte) []byte {
	raw := []byte("\x01\x01COLOR\x00\x00\x00\x00\x04\x00\xff\xff\xff")
	for i, c := range cues {
		raw = append(raw, "CUE\x00\x00\x00\x00\x0d\x00"...)
		raw = append(raw, byte(i), 0, 0, c, 0, 0, 0xcc, 0, 0, 0, 0, 0)
	}
	raw = append(raw, "BPMLOCK\x00\x00\x00\x00\x01\x00\x00"...)
	coded := base64.RawStdEncoding.EncodeToString(raw)
	return frame(3, "GEOB", []byte("\x00application/octet-stream\x00\x00Serato Markers2\x00\x01\x01"+coded[:40]+"\n"+coded[40:]+"\x00\x00\x00"))
}

func TestCueEntries(t *testing.T) {
	got, err := parseID3(bytes.NewReader(id3(3, markers(1, 2, 3), frame(3, "GEOB", []byte("\x00a\x00\x00Serato BeatGrid\x00\x01\x00")))))
	if err != nil || got.cueCount != 3 || !got.grid {
		t.Errorf("%+v, %v", got, err)
	}
	if got, _ := parseID3(bytes.NewReader(id3(3, markers()))); got.cueCount != 0 || got.grid {
		t.Errorf("no cue: %+v", got)
	}
}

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
	root, disk, out := filepath.Join(base, "dj"), filepath.Join(base, "disk"), filepath.Join(base, "crates")
	os.MkdirAll(disk, 0o755)
	song := func(file string, data []byte, frames ...[]byte) {
		put(t, filepath.Join(root, filepath.FromSlash(file)), string(append(id3(3, frames...), data...)))
	}
	a, b := sound(1, 400_000), sound(2, 300_000)
	hurt := bytes.Clone(b)
	hurt[90_000]++ // not in a part read by the fingerprint
	song("Soul/a.mp3", a, frame(3, "TBPM", text("90")))
	song("Kit/a copy.mp3", a, markers(5, 6))
	song("Kit/a again.mp3", a, markers(7))
	song("Soul/b.mp3", b)
	song("Kit/b.mp3", hurt)
	song("Kit/only.mp3", sound(3, 100_000))
	put(t, filepath.Join(root, "Kit", "cover.jpg"), "picture")

	_, srv := startGUI(t, out)
	call := func(path string, r request, answer any) int {
		return post(t, srv, "/api/"+path+"?token=secret", r, answer)
	}
	req := request{Source: root, Dest: disk}
	var plan struct {
		Keep, Files, Cues int
		Dest              string
	}
	if code := call("copy-plan", req, &plan); code != 200 || plan.Keep != 3 || plan.Files != 3 || plan.Cues != 1 || plan.Dest != filepath.Join(disk, "dj") {
		t.Fatalf("plan: %d %+v", code, plan)
	}
	if files, _ := os.ReadDir(disk); len(files) != 0 {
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
	filepath.Walk(disk, func(p string, i os.FileInfo, _ error) error {
		if !i.IsDir() {
			rel, _ := filepath.Rel(disk, p)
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
		paths, err := cratePaths(data)
		if err != nil {
			t.Fatal(err)
		}
		prefix := filepath.ToSlash(strings.TrimPrefix(disk, filepath.VolumeName(disk)+`\`)) + "/"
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
	os.Remove(filepath.Join(disk, "dj", "Soul", "b.mp3"))
	retagged := append(id3(3, markers(1)), sound(3, 100_000)...)
	put(t, filepath.Join(disk, "dj", "Kit", "only.mp3"), string(retagged))
	put(t, filepath.Join(disk, "dj", "Kit", "b.mp3"), "mine")
	call("copy-start", req, nil)
	s = waitCopy(t, call)
	if s.Error != "" || s.Result.Copied != 1 || s.Result.Already != 2 || len(s.Result.Problems) != 1 {
		t.Errorf("second copy: %+v %+v", s, s.Result)
	}
	if x, _ := os.ReadFile(filepath.Join(disk, "dj", "Kit", "only.mp3")); !bytes.Equal(x, retagged) {
		t.Error("a file already there was overwritten")
	}
	if x, _ := os.ReadFile(filepath.Join(disk, "dj", "Kit", "b.mp3")); string(x) != "mine" {
		t.Error("another file was overwritten")
	}
}

func TestCopyStops(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.mp3"), filepath.Join(dir, "out", "a.mp3")
	put(t, from, string(sound(1, 100_000)))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyChecked(ctx, from, to, &progress{}); err != context.Canceled {
		t.Errorf("error: %v", err)
	}
	if files, _ := os.ReadDir(filepath.Dir(to)); len(files) != 0 {
		t.Error("a partial file was left")
	}
	for _, n := range []int{0, 1, 4096, 1 << 20, 1<<20 + 5} { // sizes around the blocks of diskSum
		put(t, from, string(sound(1, n)))
		os.Remove(to)
		if err := copyChecked(context.Background(), from, to, &progress{}); err != nil {
			t.Errorf("%d bytes: %v", n, err)
		}
	}
}

func TestCheckDest(t *testing.T) {
	root := t.TempDir()
	music := filepath.Join(root, "dj")
	os.MkdirAll(filepath.Join(music, "sub"), 0o755)
	for _, parent := range []string{"", root, music, filepath.Join(music, "sub"), filepath.Join(root, "missing")} {
		if got, err := checkDest(music, parent, true); err == nil {
			t.Errorf("%q accepted: %s", parent, got)
		}
	}
	other := t.TempDir()
	if _, err := checkDest(music, other, false); err == nil {
		t.Error("same drive accepted")
	}
	if got, err := checkDest(music, other, true); err != nil || got != filepath.Join(other, "dj") {
		t.Errorf("%s, %v", got, err)
	}
}
