package gui

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
)

// outline checks the counts of a node and describes it.
func outline(t *testing.T, n music.RekordboxNode) string {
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
		if names[serato.PathKey(c.Name)] {
			t.Errorf("%q is twice in %q", c.Name, n.Name)
		}
		names[serato.PathKey(c.Name)] = true
		in = append(in, outline(t, c))
	}
	return n.Name + "[" + strings.Join(in, ", ") + "]"
}

func readRekordbox(t *testing.T, file string) music.RekordboxFile {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var f music.RekordboxFile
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
func located(t *testing.T, tr music.RekordboxTrack) string {
	t.Helper()
	u, err := url.Parse(tr.Location)
	if err != nil || u.Host != "localhost" || u.Scheme != "file" {
		t.Fatalf("%q: %v", tr.Location, err)
	}
	if file := strings.TrimPrefix(u.Path, "/"); filepath.VolumeName(file) != "" {
		return filepath.FromSlash(file)
	}
	return u.Path
}

func TestGUIRekordbox(t *testing.T) {
	base, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	root := filepath.Join(base, "dj")
	fixture.WriteTrack(t, filepath.Join(root, "Reggae", "A & B + 100% #1 é ❌.mp3"), `Tom & "Jerry" <live>`, "87.5", "Am")
	fixture.WriteTrack(t, filepath.Join(root, "Reggae", "Dub", "two.mp3"), "Two\x01", "", "")
	fixture.Put(t, filepath.Join(root, "Reggae", "Dub", "two.mp3"), string(append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("Two\x01")), fixture.Markers(5, 9)), fixture.Sound(1, 5000)...)))
	fixture.Touch(t, filepath.Join(root, "Reggae", "All - Reggae", "three.wav"))
	fixture.WriteTrack(t, filepath.Join(base, "elsewhere", "four.mp3"), "Four", "90", "")
	in := func(p string) string {
		return disk.Track(disk.Of(base), filepath.Join(base, p))
	}
	fixture.Put(t, filepath.Join(out, "Mine%%Party.crate"), string(serato.AppendTracks(serato.NewCrate(),
		[]string{in("elsewhere/four.mp3"), strings.ToUpper(in("dj/Reggae/Dub/two.mp3")), in("dj/Reggae/Dub/two.mp3"), in("dj/gone.mp3")})))
	fixture.Put(t, filepath.Join(out, "Empty.crate"), string(serato.NewCrate()))
	fixture.Put(t, filepath.Join(out, "Broken.crate"), "no")
	_, srv := startGUI(t, out)

	export := func(kind string) (music.RekordboxFile, music.RekordboxResult) {
		var r struct {
			File   string
			Result music.RekordboxResult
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
	if r != (music.RekordboxResult{Tracks: 3, Playlists: 4, NoBPM: 2, Cued: 1, Cues: 2}) {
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
	if r != (music.RekordboxResult{Tracks: 2, Playlists: 1, Missing: 1, NoBPM: 1, Cued: 1, Cues: 2}) || f.Collection.Tracks[0].Name != "Four" {
		t.Errorf("%+v %+v", r, f.Collection.Tracks)
	}
	if code := post(t, srv, "/api/rekordbox?token=secret", request{Source: root, Kind: "other"}, nil); code == 200 {
		t.Error("an unknown kind was accepted")
	}
}
