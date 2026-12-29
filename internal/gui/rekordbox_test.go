package gui

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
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

// A set goes to the file that rekordbox imports, in its order, and the
// playlists that are already there stay.
func TestGUIRekordboxSet(t *testing.T) {
	root, out := filepath.Join(t.TempDir(), "dj"), t.TempDir()
	var tracks []string
	for _, name := range []string{"a", "b", "c", "d"} {
		file := filepath.Join(root, name+".mp3")
		fixture.WriteTrack(t, file, name, "90", "Am")
		tracks = append(tracks, disk.Track(disk.Of(root), file))
	}
	a, b, c, d := tracks[0], tracks[1], tracks[2], tracks[3]
	_, srv := startGUI(t, out)
	export := func(req request) (string, music.RekordboxFile) {
		t.Helper()
		var r struct {
			File, Name string
			Result     music.RekordboxResult
		}
		req.Source = root
		if code := post(t, srv, "/api/rekordbox?token=secret", req, &r); code != 200 {
			t.Fatalf("%+v: %d", req, code)
		}
		if req.Kind == "set" && (r.Result.Playlists != 1 || r.Result.Tracks != len(req.Tracks)) {
			t.Errorf("%+v", r.Result)
		}
		return r.Name, readRekordbox(t, r.File)
	}
	titles := func(f music.RekordboxFile, n music.RekordboxNode) string {
		var out []string
		for _, k := range n.Tracks {
			out = append(out, f.Collection.Tracks[k.Key-1].Name)
		}
		return strings.Join(out, " ")
	}
	set := func(name string, tracks ...string) request {
		return request{Kind: "set", Name: name, Tracks: tracks}
	}

	// without a file yet
	name, f := export(set("Friday: late", d, a))
	if got := outline(t, f.Playlists.Root); name != "Friday late" || got != "ROOT[Auto - Sets[Friday late=2]]" || titles(f, f.Playlists.Root.Nodes[0].Nodes[0]) != "d a" {
		t.Errorf("%q %s", name, got)
	}
	// the same set again is not there twice, another one with its name is
	if name, f = export(set("Friday: late", d, a)); name != "Friday late" || len(f.Playlists.Root.Nodes[0].Nodes) != 1 {
		t.Errorf("%q %s", name, outline(t, f.Playlists.Root))
	}
	for range 2 {
		name, f = export(set("Friday late", c, d, b))
		sets := f.Playlists.Root.Nodes[0].Nodes
		if name != "Friday late (2)" || len(sets) != 2 || titles(f, sets[0]) != "d a" || titles(f, sets[1]) != "c d b" || len(f.Collection.Tracks) != 4 {
			t.Errorf("%q %s", name, outline(t, f.Playlists.Root))
		}
	}

	// after the crates, one of which is the crate of the sets
	crate := func(name string, tracks ...string) {
		fixture.Put(t, filepath.Join(out, name+".crate"), string(serato.AppendTracks(serato.NewCrate(), tracks)))
	}
	crate("Mine", a, b)
	crate(music.SetCrate, a)
	export(request{Kind: "crates"})
	_, f = export(set("Late", c, b))
	if got := outline(t, f.Playlists.Root); got != "ROOT[Auto - Sets[All - Auto - Sets=1, Late=2], Mine=2]" {
		t.Error(got)
	}
	if n := f.Playlists.Root.Nodes; titles(f, n[1]) != "a b" || titles(f, n[0].Nodes[1]) != "c b" {
		t.Errorf("%+v", n)
	}

	file := filepath.Join(out, rekordboxName)
	// a track without a BPM or a key goes too, and nothing false is said of it
	bare := filepath.Join(root, "bare.mp3")
	fixture.WriteTrack(t, bare, "bare", "", "")
	_, f = export(set("Bare", a, disk.Track(disk.Of(root), bare)))
	sets := f.Playlists.Root.Nodes[0].Nodes
	if got := titles(f, sets[len(sets)-1]); got != "a bare" {
		t.Error(got)
	}
	data, _ := os.ReadFile(file)
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `Name="bare"`) && (strings.Contains(line, "AverageBpm") || strings.Contains(line, "Tonality")) {
			t.Error(line)
		}
	}

	// what is refused leaves the file as it is
	before, _ := os.ReadFile(file)
	for _, bad := range []request{set("x"), set(" ", a), set("x", "nowhere.mp3")} {
		bad.Source = root
		if code := post(t, srv, "/api/rekordbox?token=secret", bad, nil); code != 400 {
			t.Errorf("%d for %+v", code, bad)
		}
	}
	if after, _ := os.ReadFile(file); !slices.Equal(before, after) {
		t.Error("the file changed")
	}
	fixture.Put(t, file, "<DJ_PLAY")
	if code := post(t, srv, "/api/rekordbox?token=secret", request{Source: root, Kind: "set", Name: "x", Tracks: tracks}, nil); code != 400 {
		t.Errorf("%d with a broken file", code)
	}
}
