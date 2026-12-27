package gui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/music"
)

func TestGUIReviewCopies(t *testing.T) {
	root, in := fixture.CopiesOf(t)
	bin := t.TempDir()
	g, srv := startGUI(t, t.TempDir())
	g.checkClosed = func() error { return nil }
	if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}
	var r struct{ Extra, Differ []string }
	review := func() {
		t.Helper()
		r.Extra, r.Differ = nil, nil
		if code := post(t, srv, "/api/review-copies?token=secret", request{Source: root}, &r); code != 200 {
			t.Fatal(code)
		}
		slices.Sort(r.Extra)
		slices.Sort(r.Differ)
	}
	review()
	if !slices.Equal(r.Extra, []string{in("B/one.mp3"), in("C/one.mp3")}) || !slices.Equal(r.Differ, []string{in("A/long.mp3"), in("B/long.mp3")}) {
		t.Fatalf("%+v", r)
	}

	// all of them can be removed at once
	n := 0
	g.recycle = func(file string) error {
		n++
		return os.Rename(file, filepath.Join(bin, filepath.Base(filepath.Dir(file))))
	}
	if post(t, srv, "/api/bin-room?token=secret", request{Source: root}, nil) == 200 {
		t.Error("room of the Recycle Bin in test mode")
	}
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	var room struct{ Room int64 }
	if code := post(t, srv, "/api/bin-room?token=secret", request{Source: root}, &room); code != 200 || room.Room != 1<<30 {
		t.Errorf("%d %+v", code, room)
	}
	if code := post(t, srv, "/api/remove-copies?token=secret", request{Source: root, Kind: "same", Tracks: r.Extra}, nil); code != 200 || n != 2 {
		t.Errorf("%d: %d files removed", code, n)
	}
	if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}
	review()
	if len(r.Extra) != 0 || len(r.Differ) != 2 {
		t.Errorf("after the removal: %+v", r)
	}
}

func TestIdenticalKeepsSums(t *testing.T) {
	root, in := fixture.CopiesOf(t)
	g, srv := startGUI(t, t.TempDir())
	if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}
	x := g.music
	drive := filepath.VolumeName(root) + `\`
	same := x.Duplicates(&g.progress).Same
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := music.Identical(stopped, drive, same, &g.progress); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if _, err := music.Identical(context.Background(), drive, same, &g.progress); err != nil {
		t.Fatal(err)
	}
	sum := x.ByPath[in("B/one.mp3")].Audio.Whole
	if sum == "" {
		t.Fatal("not kept")
	}
	// kept when the music is read again, but not for a file that has changed
	fixture.Put(t, filepath.Join(root, "C", "one.mp3"), "changed")
	if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}
	if g.music.ByPath[in("B/one.mp3")].Audio.Whole != sum || g.music.ByPath[in("C/one.mp3")].Audio.Whole != "" {
		t.Error("wrong sums after reading again")
	}
}
