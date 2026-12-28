package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
)

func TestGUISet(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	for i := range 8 {
		data := append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text(fmt.Sprintf("Song %d", i))), fixture.Frame(3, "TPE1", fixture.Text(fmt.Sprintf("Artist %d", i))),
			fixture.Frame(3, "TBPM", fixture.Text(fmt.Sprint(85+i%3))), fixture.Frame(3, "TKEY", fixture.Text("Am"))), fixture.MP3(3000)...)
		fixture.Put(t, filepath.Join(root, fmt.Sprintf("%d.mp3", i)), string(data))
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
	// the wanted tracks are there too
	var all struct{ Rows, Missed []trackRow }
	post(t, srv, "/api/search?token=secret", request{Source: root, Query: "song"}, &all)
	want := req
	for _, s := range all.Rows {
		if s.Title == "Song 6" || s.Title == "Song 7" {
			want.Wanted = append(want.Wanted, s.Path)
		}
	}
	if code := post(t, srv, "/api/set?token=secret", want, &all); code != 200 || len(all.Rows) != 5 || len(all.Missed) != 0 {
		t.Errorf("%d %+v", code, all)
	}
	for _, p := range want.Wanted {
		if !slices.ContainsFunc(all.Rows, func(s trackRow) bool { return s.Path == p }) {
			t.Errorf("%s is not in the set", p)
		}
	}
	for _, bad := range [][]string{{"nowhere.mp3"}, make([]string, music.MaxWanted+1)} {
		want.Wanted = bad
		if code := post(t, srv, "/api/set?token=secret", want, nil); code != 400 {
			t.Errorf("%d for %q", code, bad)
		}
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
	fixture.Put(t, filepath.Join(root, "In", "Deep", "x.mp3"), string(append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("Deep")), fixture.Frame(3, "TPE1", fixture.Text("X")),
		fixture.Frame(3, "TBPM", fixture.Text("85"))), fixture.MP3(3000)...)))
	fixture.Put(t, filepath.Join(root, "In-between", "y.mp3"), "")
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
	in := music.Ticks{f.Rows[1].Path: true}
	for query, n := range map[string]int{"deep": 1, "song": 0} {
		if code := post(t, srv, "/api/search?token=secret", request{Source: root, Query: query, Folders: in}, &b); code != 200 || len(b.Rows) != n || len(b.Others) != 8*(1-n) {
			t.Errorf("%s: %d %+v", query, code, b)
		}
	}
	if post(t, srv, "/api/search?token=secret", request{Source: root, Query: "song"}, &b); len(b.Rows) != 8 || len(b.Others) != 0 {
		t.Errorf("%+v", b)
	}
	if o := (music.Ticks{"a": true, "a/b": false}).Others(); o.Has("a") || !o.Has("a/b/c") || !o.Has("d") {
		t.Errorf("%v", o)
	}
	if code := post(t, srv, "/api/match?token=secret", request{Source: root, Track: found.Rows[0].Path, Gap: 3, Folders: in}, &b); code != 200 ||
		len(b.Rows) != 1 || b.Rows[0].Title != "Deep" {
		t.Errorf("%d %+v", code, b)
	}

	only := request{Source: root, Track: found.Rows[0].Path, Count: 5, Gap: 3, Juggle: 3, Folders: music.Ticks{f.Rows[1].Path: true}}
	if code := post(t, srv, "/api/set?token=secret", only, &r); code != 200 || len(r.Rows) != 2 || r.Rows[1].Title != "Deep" {
		t.Errorf("%d %+v", code, r)
	}
	// a version can be left out of the sets and of the matches
	fixture.Put(t, filepath.Join(root, "In", "r.mp3"), string(append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("Other (Big Remix)")), fixture.Frame(3, "TPE1", fixture.Text("Z")),
		fixture.Frame(3, "TBPM", fixture.Text("85"))), fixture.MP3(3000)...)))
	post(t, srv, "/api/index?token=secret", request{Source: root}, nil)
	for _, without := range [][]string{nil, {music.Remix}, {""}, {music.Instrumental, music.Live}} {
		only.Without = without
		want, title := 2, ""
		if len(without) == 1 {
			want, title = 1, map[string]string{music.Remix: "Deep", "": "Other (Big Remix)"}[without[0]]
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
	for quality, want := range map[int]int{0: 2, 128: 2, 192: 0} { // the test tracks have 128
		only.Quality = quality
		if post(t, srv, "/api/match?token=secret", only, &b); len(b.Rows) != want {
			t.Errorf("matches with quality %d: %+v", quality, b)
		}
		if code := post(t, srv, "/api/set?token=secret", only, nil); (code == 200) != (want > 0) {
			t.Errorf("set with quality %d: %d", quality, code)
		}
	}
	only.Quality = 0
	only.Folders = music.Ticks{}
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
		data, err := os.ReadFile(filepath.Join(out, music.SetCrate+"%%"+file+".crate"))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := serato.CratePaths(data); !slices.Equal(got, req.Tracks) {
			t.Errorf("%s: %v", file, got)
		}
	}
	// both copies are told
	var like struct{ Alike []music.Alike }
	if code := post(t, srv, "/api/set-alike?token=secret", req, &like); code != 200 || len(like.Alike) != 2 || like.Alike[0].Same != 5 || like.Alike[0].Name != "Friday warm up" {
		t.Errorf("%d %+v", code, like)
	}
	if code := post(t, srv, "/api/set-alike?token=secret", request{Source: root, Tracks: []string{"nowhere.mp3"}}, nil); code != 400 {
		t.Errorf("%d for an unknown track", code)
	}
	req.Name = " "
	if code := post(t, srv, "/api/save-set?token=secret", req, nil); code == 200 {
		t.Error("a set without a name was saved")
	}
}
