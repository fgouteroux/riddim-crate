package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func frame(version byte, id string, body []byte) []byte {
	n := len(body)
	b := []byte(id)
	if version == 4 {
		b = append(b, byte(n>>21&0x7f), byte(n>>14&0x7f), byte(n>>7&0x7f), byte(n&0x7f))
	} else {
		b = binary.BigEndian.AppendUint32(b, uint32(n))
	}
	return append(append(b, 0, 0), body...)
}

func id3(version byte, frames ...[]byte) []byte {
	body := append(bytes.Join(frames, nil), make([]byte, 50)...)
	n := len(body)
	head := []byte{'I', 'D', '3', version, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	return append(head, body...)
}

func text(s string) []byte { return append([]byte{0}, s...) }

func TestReadTags(t *testing.T) {
	picture := frame(3, "APIC", make([]byte, 300<<10))
	serato := frame(3, "GEOB", []byte("\x00application/octet-stream\x00\x00Serato Autotags\x00\x01\x0191.50\x00-3.2\x00"))
	bad24 := append([]byte("COMM\x00\x00\x00\xc8\x00\x00"), make([]byte, 200)...) // size written the 2.3 way
	bad24plain := append([]byte("COMM\x00\x00\x01\x10\x00\x00"), bytes.Repeat([]byte("x"), 272)...)
	for name, c := range map[string]struct {
		data []byte
		want tags
	}{
		"v2.3 after a picture": {id3(3, picture, frame(3, "TIT2", []byte("\x01\xff\xfeA\x00\xe9\x00")), frame(3, "TPE1", text("Alaine")),
			frame(3, "TBPM", text("87")), frame(3, "TKEY", text("Em"))), tags{title: "Aé", artist: "Alaine", bpm: 87, key: "9A"}},
		"v2.4":           {id3(4, frame(4, "TBPM", []byte("\x0383,56\x00")), frame(4, "TKEY", text("F#m"))), tags{bpm: 83.56, key: "11A"}},
		"v2.4 bad size":  {id3(4, bad24, frame(4, "TBPM", text("90"))), tags{bpm: 90}},
		"v2.4 bad size2": {id3(4, bad24plain, frame(4, "TBPM", text("90"))), tags{bpm: 90}},
		"v2.2":           {id3(2, []byte("TBP\x00\x00\x03\x0095")), tags{bpm: 95}},
		"Serato only":    {id3(3, serato), tags{bpm: 91.5}},
		"zero BPM":       {id3(3, frame(3, "TBPM", text("0"))), tags{}},
		"no tag":         {[]byte("\xff\xfb music data here"), tags{}},
		"empty":          {nil, tags{}},
		"cut":            {id3(3, frame(3, "TBPM", text("87")))[:22], tags{}},
	} {
		got, err := parseID3(bytes.NewReader(c.data))
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, c.want)
		}
	}
}

func TestCamelot(t *testing.T) {
	for in, want := range map[string]string{
		"Am": "8A", "C": "8B", "F#m": "11A", "Gbm": "11A", "Ebm": "2A", "D#m": "2A", "Bb": "6B", "G#m": "1A", "B": "1B",
		"8A": "8A", "12b": "12B", "1m": "8A", "1d": "8B", "Amin": "8A", "C major": "8B", "": "", "o": "", "13A": "", "xyz": "",
	} {
		if got := camelot(in); got != want {
			t.Errorf("camelot(%q) = %q, want %q", in, got, want)
		}
	}
	for pair, want := range map[string]bool{"8A 8A": true, "8A 9A": true, "12A 1A": true, "8A 8B": true, "8A 9B": false, "8A 10A": false} {
		a, b, _ := strings.Cut(pair, " ")
		if compatible(a, b) != want {
			t.Errorf("compatible(%s) != %v", pair, want)
		}
	}
	if compatible("", "") {
		t.Error("unknown keys are not compatible")
	}
}

func TestRiddimOf(t *testing.T) {
	for in, want := range map[string]string{
		"dj/90s/93 PEPPERSEED RIDDIM (1994)":                              "pepperseed",
		"dj/VICTORY ROCK RIDDIM [FULL PROMO]/extra":                       "victory rock",
		"dj/REGGAE SINGLES & RIDDIMS/OCTOBER 2022 [RIDDIM & SINGLES]/one": "",
		"dj/(96) MY_LIFE_RIDDIM-DJ_FRASS":                                 "my life",
		"dj/Riddim Driven - Fever Pitch Riddim (1994)":                    "fever pitch",
		"dj/(100) SMOKIN' RIDDIM - (www.site.net)":                        "smokin",
		"dj/2010 RIDDIM": "2010",
		"dj/SOUL":        "",
	} {
		if got := riddimOf(in); got != want {
			t.Errorf("riddimOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func writeTrack(t *testing.T, file, title, bpm, key string) {
	t.Helper()
	frames := [][]byte{frame(3, "TIT2", text(title))}
	if bpm != "" {
		frames = append(frames, frame(3, "TBPM", text(bpm)))
	}
	if key != "" {
		frames = append(frames, frame(3, "TKEY", text(key)))
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, id3(3, frames...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGUIMatchesAndAutoCrates(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	in := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	writeTrack(t, in("X RIDDIM/a.mp3"), "A", "75", "Am")
	writeTrack(t, in("X RIDDIM/b.mp3"), "B", "", "")
	writeTrack(t, in("X RIDDIM/c.mp3"), "C", "76", "Am")
	writeTrack(t, in("Soul/double.mp3"), "Double", "150", "Em")
	writeTrack(t, in("Soul/key.mp3"), "Key", "75", "F#m")
	writeTrack(t, in("Soul/far.mp3"), "Far", "90", "Am")
	writeTrack(t, in("Soul/none.mp3"), "None", "", "")
	writeTrack(t, in("Copy/c.mp3"), "C", "76", "Am")
	touch(t, in("Soul/other.wav"))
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
		paths, err := cratePaths(b)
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
	writeTrack(t, in("Soul/none.mp3"), "None", "80", "")
	os.Chtimes(in("Soul/none.mp3"), time.Now(), time.Now().Add(time.Hour))
	auto("analyze")
	if a, b := len(crate("Auto - To analyze")), len(crate("Auto - To analyze%%Soul")); a != 1 || b != 0 {
		t.Errorf("after the analysis: %d, %d", a, b)
	}
}

func TestGUIAutoTracks(t *testing.T) {
	root := t.TempDir()
	writeTrack(t, filepath.Join(root, "A", "fast.mp3"), "Fast", "99", "Am")
	writeTrack(t, filepath.Join(root, "B", "slow.mp3"), "Slow", "96", "Am")
	writeTrack(t, filepath.Join(root, "B", "none.mp3"), "None", "", "")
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

func TestCrateName(t *testing.T) {
	for in, want := range map[string]string{`A/C: "x"%%y?`: "A C x y", " . ": "Untitled", strings.Repeat("é", 90): strings.Repeat("é", 80)} {
		if got := crateName(in); got != want {
			t.Errorf("crateName(%q) = %q", in, got)
		}
	}
}

// Set RIDDIMCRATE_MUSIC to a music folder to measure a real scan (read only).
func TestRealMusic(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p progress
	for _, pass := range []string{"first", "second"} {
		start := time.Now()
		x, err := buildIndex(source, nil, &p)
		if err != nil {
			t.Fatal(err)
		}
		bpm, key, riddim, bad := 0, 0, 0, 0
		for _, k := range x.tracks {
			if k.bpm > 0 {
				bpm++
			}
			if k.key != "" {
				key++
			}
			if k.riddim != "" {
				riddim++
			}
			if !k.read {
				bad++
			}
		}
		t.Logf("%s: %d tracks, %d bpm, %d keys, %d riddim, %d unread, %v", pass, len(x.tracks), bpm, key, riddim, bad, time.Since(start))
		for _, k := range x.find("victory rock alaine", 3, nil) {
			t.Logf("  %s - %s %v %s [%s]", k.artist, k.title, k.bpm, k.key, k.riddim)
			for i, m := range x.matches(k, filter{gap: 3}) {
				if i < 16 {
					t.Logf("     %s - %s %v %s same=%v", m.artist, m.title, m.bpm, m.key, m.sameRiddim)
				}
			}
			break
		}
	}
}
