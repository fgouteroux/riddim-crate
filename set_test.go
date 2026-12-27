package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeMusic is a collection of 400 tracks from 70 to 109 BPM, on 40 riddims.
func fakeMusic() *index {
	x := &index{source: `C:\dj`, byPath: map[string]*track{}}
	for i := range 400 {
		t := &track{path: fmt.Sprintf("dj/A/%d.mp3", i), riddim: fmt.Sprintf("r%d", i%40), size: 5 << 20, checked: true, read: true}
		t.title, t.artist = fmt.Sprintf("Song %d", i), fmt.Sprintf("Artist %c%c", 'a'+i%23, 'a'+i%7)
		t.bpm, t.key = 70+float64(i%40), fmt.Sprintf("%dA", i%12+1)
		if i%50 == 0 {
			t.path = fmt.Sprintf("dj/A/B/%d.mp3", i)
		}
		x.tracks = append(x.tracks, t)
		x.byPath[t.path] = t
	}
	return x
}

func TestBuildSet(t *testing.T) {
	x := fakeMusic()
	first := x.tracks[15] // 85 BPM
	x.tracks[95].title += " (Instrumental)"
	x.tracks[55].sound = problem{"cut", "half is missing"}
	for name, o := range map[string]setOptions{
		"steady": {count: 20, gap: 3, juggle: 3, folders: ticks{"dj/A": true, "dj/A/B": false}},
		"faster": {count: 20, gap: 3, juggle: 2, folders: ticks{"dj/A": true, "dj/A/B": false}, direction: 1},
		"long":   {count: 90, gap: 3, juggle: 3, direction: 1},
		"slower": {count: 20, gap: 3, juggle: 1, folders: ticks{"dj/A": true, "dj/A/B": false}, direction: -1},
	} {
		b, err := x.newSet(first, o)
		if err != nil {
			t.Fatal(err)
		}
		set := b.build(first)
		if len(set) != o.count || set[0] != first {
			t.Fatalf("%s: %d tracks", name, len(set))
		}
		songs, run := map[string]bool{}, 0
		for i, s := range set {
			if songs[sameSong(s)] {
				t.Errorf("%s: %s twice", name, s.title)
			}
			songs[sameSong(s)] = true
			if o.folders != nil && strings.HasPrefix(s.path, "dj/A/B/") || s.sound.kind != "" || strings.Contains(s.title, "Inst") {
				t.Errorf("%s: %s should not be there", name, s.title)
			}
			if i == 0 || set[i-1].riddim != s.riddim {
				run = 0
			}
			if run++; run > o.juggle {
				t.Errorf("%s: %d tracks in a row on %s", name, run, s.riddim)
			}
			if i > 0 && tempoGap(set[i-1].bpm, s.bpm) > o.gap {
				t.Errorf("%s: from %v to %v BPM", name, set[i-1].bpm, s.bpm)
			}
		}
		if end := set[len(set)-1].bpm - first.bpm; math.Abs(end-float64(o.direction)*9.5) > 4 {
			t.Errorf("%s: the tempo changes by %v", name, end)
		}
		again, _ := x.newSet(first, o)
		if !slices.Equal(again.build(first), set) {
			t.Errorf("%s: the same seed gives another set", name)
		}
		o.seed = 7
		other, _ := x.newSet(first, o)
		if slices.Equal(other.build(first), set) {
			t.Errorf("%s: another seed gives the same set", name)
		}

		// another track in the middle fits on both sides
		now := set[10]
		got := b.choose(set, 10, now.bpm, map[string]bool{})
		if got == nil || slices.Contains(set, got) || tempoGap(set[9].bpm, got.bpm) > 6 || tempoGap(got.bpm, set[11].bpm) > 6 {
			t.Errorf("%s: replaced by %+v", name, got)
		}
		if next := b.choose(set, 10, now.bpm, map[string]bool{got.path: true}); next == got {
			t.Errorf("%s: a refused track is proposed again", name)
		}
	}
	if _, err := x.newSet(&track{}, setOptions{}); err == nil {
		t.Error("a first track without a BPM was accepted")
	}
}

func TestSameSong(t *testing.T) {
	key := func(artist, title string) string { return sameSong(&track{tags: tags{artist: artist, title: title}}) }
	if key("Sizzla ft. Someone", "Solid As A Rock (Clean)") != key("SIZZLA", "Solid as a rock") {
		t.Error("the same song has two keys")
	}
	if key("Sizzla", "One") == key("Sizzla", "Two") || key("Sizzla", "One") == key("Capleton", "One") {
		t.Error("two songs have the same key")
	}
	if near(150, 76) != 75 || near(76, 150) != 152 || near(80, 85) != 80 {
		t.Error("near")
	}
}

func TestGUISet(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	for i := range 8 {
		data := append(id3(3, frame(3, "TIT2", text(fmt.Sprintf("Song %d", i))), frame(3, "TPE1", text(fmt.Sprintf("Artist %d", i))),
			frame(3, "TBPM", text(fmt.Sprint(85+i%3))), frame(3, "TKEY", text("Am"))), mp3(3000)...)
		put(t, filepath.Join(root, fmt.Sprintf("%d.mp3", i)), string(data))
	}
	_, srv := startGUI(t, out)
	if code := post(t, srv, "/api/index?token=secret", request{Source: root}, nil); code != 200 {
		t.Fatal(code)
	}
	var found, r struct{ Rows []trackRow }
	post(t, srv, "/api/search?token=secret", request{Source: root, Query: "song 0"}, &found)
	req := request{Source: root, Track: found.Rows[0].Path, Count: 5, Gap: 3, Juggle: 3}
	if code := post(t, srv, "/api/set?token=secret", req, &r); code != 200 || len(r.Rows) != 5 || r.Rows[0].Title != "Song 0" {
		t.Fatalf("%d %+v", code, r)
	}
	for _, s := range r.Rows {
		req.Tracks = append(req.Tracks, s.Path)
	}
	req.Index = 2
	var other trackRow
	if code := post(t, srv, "/api/set-replace?token=secret", req, &other); code != 200 || slices.Contains(req.Tracks, other.Path) {
		t.Errorf("%d %+v", code, other)
	}

	// only the ticked folders are searched
	put(t, filepath.Join(root, "In", "Deep", "x.mp3"), string(append(id3(3, frame(3, "TIT2", text("Deep")), frame(3, "TPE1", text("X")),
		frame(3, "TBPM", text("85"))), mp3(3000)...)))
	put(t, filepath.Join(root, "In-between", "y.mp3"), "")
	post(t, srv, "/api/index?token=secret", request{Source: root}, nil)
	var f struct{ Rows []folderRow }
	if code := post(t, srv, "/api/folders?token=secret", request{Source: root}, &f); code != 200 || len(f.Rows) != 4 ||
		f.Rows[0].Total != 10 || f.Rows[1].Name != "In" || f.Rows[2].Name != "Deep" || f.Rows[2].Total != 1 || f.Rows[3].Total != 1 {
		t.Fatalf("%d %+v", code, f)
	}
	var b struct{ Rows, Others []trackRow }
	for dir, n := range map[string]int{f.Rows[0].Path: 8, f.Rows[2].Path: 1} {
		if code := post(t, srv, "/api/folder-tracks?token=secret", request{Source: root, Dir: dir}, &b); code != 200 || len(b.Rows) != n {
			t.Errorf("%d %+v", code, b)
		}
	}
	if code := post(t, srv, "/api/folder-tracks?token=secret", request{Source: root, Dir: "Windows"}, nil); code == 200 {
		t.Error("a folder outside the music was listed")
	}

	// the search and the matches keep to the ticked folders too
	in := ticks{f.Rows[1].Path: true}
	for query, n := range map[string]int{"deep": 1, "song": 0} {
		if code := post(t, srv, "/api/search?token=secret", request{Source: root, Query: query, Folders: in}, &b); code != 200 || len(b.Rows) != n || len(b.Others) != 8*(1-n) {
			t.Errorf("%s: %d %+v", query, code, b)
		}
	}
	if post(t, srv, "/api/search?token=secret", request{Source: root, Query: "song"}, &b); len(b.Rows) != 8 || len(b.Others) != 0 {
		t.Errorf("%+v", b)
	}
	if o := (ticks{"a": true, "a/b": false}).others(); o.has("a") || !o.has("a/b/c") || !o.has("d") {
		t.Errorf("%v", o)
	}
	if code := post(t, srv, "/api/match?token=secret", request{Source: root, Track: found.Rows[0].Path, Gap: 3, Folders: in}, &b); code != 200 ||
		len(b.Rows) != 1 || b.Rows[0].Title != "Deep" {
		t.Errorf("%d %+v", code, b)
	}

	only := request{Source: root, Track: found.Rows[0].Path, Count: 5, Gap: 3, Juggle: 3, Folders: ticks{f.Rows[1].Path: true}}
	if code := post(t, srv, "/api/set?token=secret", only, &r); code != 200 || len(r.Rows) != 2 || r.Rows[1].Title != "Deep" {
		t.Errorf("%d %+v", code, r)
	}
	// a version can be left out of the sets and of the matches
	put(t, filepath.Join(root, "In", "r.mp3"), string(append(id3(3, frame(3, "TIT2", text("Other (Big Remix)")), frame(3, "TPE1", text("Z")),
		frame(3, "TBPM", text("85"))), mp3(3000)...)))
	post(t, srv, "/api/index?token=secret", request{Source: root}, nil)
	for _, without := range [][]string{nil, {remix}, {""}, {instrumental, live}} {
		only.Without = without
		want, title := 2, ""
		if len(without) == 1 {
			want, title = 1, map[string]string{remix: "Deep", "": "Other (Big Remix)"}[without[0]]
		}
		if post(t, srv, "/api/set?token=secret", only, &r); len(r.Rows) != want+1 || title != "" && r.Rows[1].Title != title {
			t.Errorf("set without %q: %+v", without, r)
		}
		if post(t, srv, "/api/match?token=secret", only, &b); len(b.Rows) != want || title != "" && b.Rows[0].Title != title {
			t.Errorf("matches without %q: %+v", without, b)
		}
	}
	only.Without = nil
	for words, want := range map[string]int{"": 2, "notraw": 2, "clean": 0, "raw": 0} {
		only.Words = words
		if post(t, srv, "/api/match?token=secret", only, &b); len(b.Rows) != want {
			t.Errorf("matches with words %q: %+v", words, b)
		}
		if code := post(t, srv, "/api/set?token=secret", only, nil); (code == 200) != (want > 0) {
			t.Errorf("set with words %q: %d", words, code)
		}
	}
	only.Words = ""
	only.Folders = ticks{}
	if code := post(t, srv, "/api/set?token=secret", only, nil); code == 200 {
		t.Error("a set without a folder was built")
	}

	// the order is kept, and a set never replaces another one
	req.Name = "Friday: warm up"
	slices.Reverse(req.Tracks)
	for _, file := range []string{"Friday warm up", "Friday warm up (2)"} {
		if code := post(t, srv, "/api/save-set?token=secret", req, nil); code != 200 {
			t.Fatal(code)
		}
		data, err := os.ReadFile(filepath.Join(out, setCrate+"%%"+file+".crate"))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := cratePaths(data); !slices.Equal(got, req.Tracks) {
			t.Errorf("%s: %v", file, got)
		}
	}
	req.Name = " "
	if code := post(t, srv, "/api/save-set?token=secret", req, nil); code == 200 {
		t.Error("a set without a name was saved")
	}
}

// Set RIDDIMCRATE_MUSIC to a music folder to see real sets (read only).
func TestRealSet(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p progress
	x, err := buildIndex(source, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"alaine victory rock", "beres hammond kids play", "sean paul get busy"} {
		first := x.find(q, 1, nil)
		if len(first) == 0 {
			continue
		}
		b, err := x.newSet(first[0], setOptions{count: 16, gap: 3, juggle: 3})
		if err != nil {
			t.Log(q, err)
			continue
		}
		t.Logf("== %s, folder %q, %d candidates", q, first[0].top, len(b.pool))
		for i, s := range b.build(first[0]) {
			t.Logf("%2d %6.2f %-3s %s - %s [%s] <%s>", i+1, s.bpm, s.key, s.artist, s.title, s.riddim, strings.Join(strings.Split(s.path, "/")[4:], "/"))
		}
	}
}
