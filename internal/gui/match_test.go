package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

func TestGUIMatchesAndAutoCrates(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	in := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	fixture.WriteTrack(t, in("X RIDDIM/a.mp3"), "A", "75", "Am")
	fixture.WriteTrack(t, in("X RIDDIM/b.mp3"), "B", "", "")
	fixture.WriteTrack(t, in("X RIDDIM/c.mp3"), "C", "76", "Am")
	fixture.WriteTrack(t, in("Soul/double.mp3"), "Double", "150", "Em")
	fixture.WriteTrack(t, in("Soul/key.mp3"), "Key", "75", "F#m")
	fixture.WriteTrack(t, in("Soul/far.mp3"), "Far", "90", "Am")
	fixture.WriteTrack(t, in("Soul/none.mp3"), "None", "", "")
	fixture.WriteTrack(t, in("Copy/c.mp3"), "C", "76", "Am")
	fixture.Touch(t, in("Soul/other.wav"))
	_, srv := startGUI(t, out)

	base := request{Source: root}
	var info struct{ Tracks, BPM, Unread int }
	if code := post(t, srv, "/api/index?token=secret", base, &info); code != 200 || info.Tracks != 9 || info.BPM != 6 || info.Unread != 1 {
		t.Fatalf("index: %d %+v", code, info)
	}

	var found struct {
		Rows  []trackRow
		Total int
	}
	req := base
	req.Query = "x a.MP3"
	if post(t, srv, "/api/search?token=secret", req, &found); len(found.Rows) != 1 || found.Rows[0].Title != "A" {
		t.Fatalf("search: %+v", found.Rows)
	}
	titles := func(r request) string {
		found.Rows = nil
		if code := post(t, srv, "/api/match?token=secret", r, &found); code != 200 {
			t.Fatalf("match: %d", code)
		}
		var s []string
		for _, m := range found.Rows {
			s = append(s, m.Title)
		}
		return strings.Join(s, " ")
	}
	req = base
	req.Track, req.Gap = found.Rows[0].Path, 3
	if got := titles(req); got != "C B Double Key" {
		t.Errorf("matches: %s", got)
	}
	keys, riddim := req, req
	keys.GoodKey, riddim.SameRiddim = true, true
	if got := titles(keys); got != "C Double" {
		t.Errorf("compatible keys: %s", got)
	}
	if got := titles(riddim); got != "C B" {
		t.Errorf("same riddim: %s", got)
	}

	crate := func(name string) []string {
		b, err := os.ReadFile(filepath.Join(out, name+".crate"))
		if err != nil {
			t.Fatal(err)
		}
		paths, err := serato.CratePaths(b)
		if err != nil {
			t.Fatal(err)
		}
		return paths
	}
	req.Tracks = []string{found.Rows[0].Path}
	if code := post(t, srv, "/api/save-matches?token=secret", req, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if got := crate("Auto - Matches%%A"); len(got) != 2 || got[0] != req.Track {
		t.Errorf("matches crate: %v", got)
	}
	req.Tracks = []string{"outside.mp3"}
	if code := post(t, srv, "/api/save-matches?token=secret", req, nil); code != 400 {
		t.Errorf("unknown track accepted: %d", code)
	}

	auto := func(kind string) {
		r := base
		r.Kind = kind
		if code := post(t, srv, "/api/save-auto?token=secret", r, nil); code != 200 {
			t.Fatalf("%s: %d", kind, code)
		}
	}
	auto("analyze")
	auto("bpm")
	if n := len(crate("Auto - To analyze")); n != 2 {
		t.Errorf("to analyze: %d", n)
	}
	if n := len(crate("Auto - BPM%%075-079")); n != 4 {
		t.Errorf("75-79: %d", n)
	}
	// once analyzed, a track leaves the crate
	fixture.WriteTrack(t, in("Soul/none.mp3"), "None", "80", "")
	os.Chtimes(in("Soul/none.mp3"), time.Now(), time.Now().Add(time.Hour))
	auto("analyze")
	if a, b := len(crate("Auto - To analyze")), len(crate("Auto - To analyze%%Soul")); a != 1 || b != 0 {
		t.Errorf("after the analysis: %d, %d", a, b)
	}
}

func TestGUIAutoTracks(t *testing.T) {
	root := t.TempDir()
	fixture.WriteTrack(t, filepath.Join(root, "A", "fast.mp3"), "Fast", "99", "Am")
	fixture.WriteTrack(t, filepath.Join(root, "B", "slow.mp3"), "Slow", "96", "Am")
	fixture.WriteTrack(t, filepath.Join(root, "B", "none.mp3"), "None", "", "")
	_, srv := startGUI(t, t.TempDir())
	var x struct{ BpmCrates, AnalyzeCrates []crateRow }
	if code := post(t, srv, "/api/index?token=secret", request{Source: root}, &x); code != 200 {
		t.Fatal(code)
	}
	list := func(kind string, crates []crateRow) string {
		var titles []string
		for _, c := range crates[1:] {
			var d struct{ Rows []trackRow }
			if code := post(t, srv, "/api/auto-tracks?token=secret", request{Source: root, Kind: kind, Crate: c.Crate}, &d); code != 200 || len(d.Rows) != c.Total {
				t.Errorf("%s: %d, %d tracks, want %d", c.Crate, code, len(d.Rows), c.Total)
			}
			for _, r := range d.Rows {
				titles = append(titles, r.Title)
			}
		}
		return strings.Join(titles, " ")
	}
	if got := list("bpm", x.BpmCrates); got != "Slow Fast" {
		t.Errorf("by BPM: %q", got)
	}
	if got := list("analyze", x.AnalyzeCrates); got != "None" {
		t.Errorf("to analyze: %q", got)
	}
	if code := post(t, srv, "/api/auto-tracks?token=secret", request{Source: root, Kind: "bpm", Crate: "other"}, nil); code == 200 {
		t.Error("an unknown crate was accepted")
	}
}
