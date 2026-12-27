package main

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// outline checks the counts of a node and describes it.
func outline(t *testing.T, n rbNode) string {
	t.Helper()
	if n.Type == 1 {
		if n.Entries == nil || *n.Entries != len(n.Tracks) || n.KeyType == nil || *n.KeyType != 0 || len(n.Nodes) > 0 {
			t.Errorf("playlist %q: %+v", n.Name, n)
		}
		return fmt.Sprintf("%s=%d", n.Name, len(n.Tracks))
	}
	if n.Count == nil || *n.Count != len(n.Nodes) || len(n.Tracks) > 0 {
		t.Errorf("folder %q: %+v", n.Name, n)
	}
	var in []string
	names := map[string]bool{}
	for _, c := range n.Nodes {
		if names[pathKey(c.Name)] {
			t.Errorf("%q is twice in %q", c.Name, n.Name)
		}
		names[pathKey(c.Name)] = true
		in = append(in, outline(t, c))
	}
	return n.Name + "[" + strings.Join(in, ", ") + "]"
}

func readRekordbox(t *testing.T, file string) rbFile {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var f rbFile
	if err := xml.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if f.Collection.Entries != len(f.Collection.Tracks) {
		t.Errorf("%d tracks, %d announced", len(f.Collection.Tracks), f.Collection.Entries)
	}
	for i, tr := range f.Collection.Tracks {
		if tr.ID != i+1 {
			t.Fatalf("track %d has the number %d", i+1, tr.ID)
		}
	}
	return f
}

// located returns the file of a track, as a program would find it.
func located(t *testing.T, tr rbTrack) string {
	t.Helper()
	u, err := url.Parse(tr.Location)
	if err != nil || u.Host != "localhost" || u.Scheme != "file" {
		t.Fatalf("%q: %v", tr.Location, err)
	}
	return filepath.FromSlash(strings.TrimPrefix(u.Path, "/"))
}

func TestRekordboxMarks(t *testing.T) {
	cue := []byte("\x00\x02\x00\x01\xe2\x40\x00\x10\x20\x30\x00\x00Drop \xc3\xa9\x00")
	loop := []byte("\x00\x00\x00\x00\x03\xe8\x00\x00\x0b\xbb\xff\xff\xff\xff\x00\x27\xaa\xe1\x00\x00\x00")
	var marks []mark
	for _, e := range []struct {
		kind string
		data []byte
	}{{"CUE", cue}, {"LOOP", loop}, {"CUE", cue}} {
		m, ok := parseMark(e.kind, e.data)
		if !ok {
			t.Fatalf("%s refused", e.kind)
		}
		marks = append(marks, m)
	}
	got := rbMarks(marks) // the second cue of a slot is left out
	want := []rbMark{{"Drop é", 0, "123.456", "", 2, 0x10, 0x20, 0x30}, {"", 4, "1.000", "3.003", -1, 0x27, 0xaa, 0xe1}}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	for _, bad := range [][]byte{nil, cue[:11], []byte("\x00\x00\xff\xff\xff\xff\x00\x00\x00\x00\x00\x00\x00")} {
		if _, ok := parseMark("CUE", bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, ok := parseMark("LOOP", make([]byte, 21)); ok {
		t.Error("empty loop accepted")
	}
}

func TestGUIRekordbox(t *testing.T) {
	base, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	root := filepath.Join(base, "dj")
	writeTrack(t, filepath.Join(root, "Reggae", "A & B + 100% #1 é ❌.mp3"), `Tom & "Jerry" <live>`, "87.5", "Am")
	writeTrack(t, filepath.Join(root, "Reggae", "Dub", "two.mp3"), "Two\x01", "", "")
	put(t, filepath.Join(root, "Reggae", "Dub", "two.mp3"), string(append(id3(3, frame(3, "TIT2", text("Two\x01")), markers(5, 9)), sound(1, 5000)...)))
	touch(t, filepath.Join(root, "Reggae", "All - Reggae", "three.wav"))
	writeTrack(t, filepath.Join(base, "elsewhere", "four.mp3"), "Four", "90", "")
	in := func(p string) string {
		return filepath.ToSlash(strings.TrimPrefix(filepath.Join(base, p), filepath.VolumeName(base)+`\`))
	}
	put(t, filepath.Join(out, "Mine%%Party.crate"), string(appendTracks(newCrate(),
		[]string{in("elsewhere/four.mp3"), strings.ToUpper(in("dj/Reggae/Dub/two.mp3")), in("dj/Reggae/Dub/two.mp3"), in("dj/gone.mp3")})))
	put(t, filepath.Join(out, "Empty.crate"), string(newCrate()))
	put(t, filepath.Join(out, "Broken.crate"), "no")
	_, srv := startGUI(t, out)

	export := func(kind string) (rbFile, rbResult) {
		var r struct {
			File   string
			Result rbResult
		}
		if code := post(t, srv, "/api/rekordbox?token=secret", request{Source: root, Kind: kind}, &r); code != 200 {
			t.Fatalf("%s: %d", kind, code)
		}
		f := readRekordbox(t, r.File)
		for _, tr := range f.Collection.Tracks {
			if _, err := os.Stat(located(t, tr)); err != nil {
				t.Error(err)
			}
		}
		return f, r.Result
	}

	f, r := export("folders")
	if got := outline(t, f.Playlists.Root); got != "ROOT[dj[All - dj=3, Reggae[All - Reggae=3, All - Reggae (2)=1, Dub=1]]]" {
		t.Error(got)
	}
	if r != (rbResult{Tracks: 3, Playlists: 4, NoBPM: 2, Cued: 1, Cues: 2}) {
		t.Errorf("%+v", r)
	}
	found := false
	for _, tr := range f.Collection.Tracks {
		found = found || tr.Name == `Tom & "Jerry" <live>` && tr.BPM == "87.50" && tr.Tonality == "8A" && tr.Kind == "MP3 File" && tr.Size > 0
	}
	if !found {
		t.Errorf("%+v", f.Collection.Tracks)
	}

	f, r = export("crates")
	if got := outline(t, f.Playlists.Root); got != "ROOT[Mine[Party=2]]" {
		t.Error(got)
	}
	if r != (rbResult{Tracks: 2, Playlists: 1, Missing: 1, NoBPM: 1, Cued: 1, Cues: 2}) || f.Collection.Tracks[0].Name != "Four" {
		t.Errorf("%+v %+v", r, f.Collection.Tracks)
	}
	if code := post(t, srv, "/api/rekordbox?token=secret", request{Source: root, Kind: "other"}, nil); code == 200 {
		t.Error("an unknown kind was accepted")
	}
}
