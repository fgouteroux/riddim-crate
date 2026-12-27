package music

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"riddim-crate/internal/fixture"
)

func TestCueEntries(t *testing.T) {
	got, err := parseID3(bytes.NewReader(fixture.ID3(3, fixture.Markers(1, 2, 3), fixture.Frame(3, "GEOB", []byte("\x00a\x00\x00Serato BeatGrid\x00\x01\x00")))))
	if err != nil || got.CueCount != 3 || !got.grid {
		t.Errorf("%+v, %v", got, err)
	}
	if got, _ := parseID3(bytes.NewReader(fixture.ID3(3, fixture.Markers()))); got.CueCount != 0 || got.grid {
		t.Errorf("no cue: %+v", got)
	}
}

func TestCopyStops(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.mp3"), filepath.Join(dir, "out", "a.mp3")
	fixture.Put(t, from, string(fixture.Sound(1, 100_000)))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyChecked(ctx, from, to, &Progress{}); err != context.Canceled {
		t.Errorf("error: %v", err)
	}
	if files, _ := os.ReadDir(filepath.Dir(to)); len(files) != 0 {
		t.Error("a partial file was left")
	}
	for _, n := range []int{0, 1, 4096, 1 << 20, 1<<20 + 5} { // sizes around the blocks of diskSum
		fixture.Put(t, from, string(fixture.Sound(1, n)))
		os.Remove(to)
		if err := copyChecked(context.Background(), from, to, &Progress{}); err != nil {
			t.Errorf("%d bytes: %v", n, err)
		}
	}
}

func TestCheckDest(t *testing.T) {
	root := t.TempDir()
	music := filepath.Join(root, "dj")
	os.MkdirAll(filepath.Join(music, "sub"), 0o755)
	for _, parent := range []string{"", root, music, filepath.Join(music, "sub"), filepath.Join(root, "missing")} {
		if got, err := CheckDest(music, parent, true); err == nil {
			t.Errorf("%q accepted: %s", parent, got)
		}
	}
	other := t.TempDir()
	if _, err := CheckDest(music, other, false); err == nil {
		t.Error("same drive accepted")
	}
	if got, err := CheckDest(music, other, true); err != nil || got != filepath.Join(other, "dj") {
		t.Errorf("%s, %v", got, err)
	}
}
