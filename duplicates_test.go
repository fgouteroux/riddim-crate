package main

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sound(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 0))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func TestDuplicates(t *testing.T) {
	root := t.TempDir()
	song := func(file, artist, title string, data []byte, tail string) {
		var frames [][]byte
		if title != "" {
			frames = append(frames, frame(3, "TIT2", text(title)))
		}
		if artist != "" {
			frames = append(frames, frame(3, "TPE1", text(artist)))
		}
		b := bytes.Join([][]byte{id3(3, frames...), data, []byte(tail)}, nil)
		put(t, filepath.Join(root, filepath.FromSlash(file)), string(b))
	}
	v1 := "TAG" + string(make([]byte, 125))
	a, b, c := sound(1, 300_000), sound(2, 300_000), sound(3, 300_000)
	changed := bytes.Clone(a)
	changed[150_000]++ // same length, other sound
	song("X/1.mp3", "Alaine", "Victory", a, "")
	song("X/2.mp3", "Bugle", "What", b, "")
	song("X/3.mp3", "", "", c, "")
	song("Y/1 copy.mp3", "", "Other tags, much longer than before", a, v1)
	song("Y/2.mp3", "Bugle", "What", b, "")
	song("Y/3.mp3", "", "", c, "")
	song("Z/live.mp3", "ALAINE", "victory!", changed, "")
	song("Z/Track 01.mp3", "", "Track 01", sound(4, 200_000), "")
	song("W/Track 01.mp3", "", "Track 01", sound(5, 200_001), "")
	song("Z/tiny.mp3", "", "", []byte("abc"), "")
	song("W/tiny.mp3", "", "", []byte("abc"), "")

	before := map[string]time.Time{}
	filepath.Walk(root, func(p string, i os.FileInfo, _ error) error { before[p] = i.ModTime(); return nil })

	var p progress
	x, err := buildIndex(root, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	d := x.duplicates(&p)
	if len(d.same) != 3 {
		t.Errorf("same recording: %d groups, want 3", len(d.same))
	}
	for _, g := range d.same {
		if len(g) != 2 || g[0].audio.size != 300_000+50 && g[0].audio.size != 300_000 {
			t.Errorf("group: %+v", g[0].audio)
		}
	}
	if len(d.title) != 1 || len(d.title[0]) != 2 || d.title[0][0].artist == d.title[0][1].artist {
		t.Errorf("same title: %v", d.title)
	}
	if len(d.folders) != 1 || d.folders[0].shared != 3 {
		t.Errorf("folders: %+v", d.folders)
	}
	if d.wasted < 900_000 || d.wasted > 910_000 {
		t.Errorf("wasted: %d", d.wasted)
	}
	if c := d.crates(); len(c) != 3 || len(c[0].tracks) != 7 || len(c[1].tracks) != 6 || len(c[2].tracks) != 2 {
		t.Errorf("crates: %+v", c)
	}
	// reading again keeps the fingerprints
	again, err := buildIndex(root, x, &p)
	if err != nil {
		t.Fatal(err)
	}
	if d := again.duplicates(&p); len(d.same) != 3 || p.total.Load() != 0 {
		t.Errorf("second search: %d groups, %d files read", len(d.same), p.total.Load())
	}
	filepath.Walk(root, func(p string, i os.FileInfo, _ error) error {
		if !before[p].Equal(i.ModTime()) {
			t.Errorf("%s was modified", p)
		}
		return nil
	})
}

func TestGUIDuplicates(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	put(t, filepath.Join(root, "a.wav"), string(sound(1, 100_000)))
	put(t, filepath.Join(root, "b.wav"), string(sound(1, 100_000)))
	_, srv := startGUI(t, out)
	req := request{Source: root, Kind: "duplicates"}
	var d struct {
		Same, Title [][]copyRow
		Wasted      int64
	}
	if code := post(t, srv, "/api/duplicates?token=secret", req, &d); code != 200 || len(d.Same) != 1 || d.Title == nil || d.Wasted != 100_000 {
		t.Fatalf("%d %+v", code, d)
	}
	if code := post(t, srv, "/api/save-auto?token=secret", req, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "Auto - Duplicates%%Same recording.crate")); err != nil {
		t.Error(err)
	}
	req.Track = "elsewhere.wav"
	if code := post(t, srv, "/api/reveal?token=secret", req, nil); code != 400 {
		t.Errorf("unknown track accepted: %d", code)
	}
}

// Set RIDDIMCRATE_MUSIC to a music folder to try a real search (read only).
func TestRealDuplicates(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p progress
	start := time.Now()
	x, err := buildIndex(source, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("index: %v", time.Since(start))
	start = time.Now()
	d := x.duplicates(&p)
	extra := 0
	for _, g := range d.same {
		extra += len(g) - 1
	}
	t.Logf("%v, %d files compared; same recording: %d groups, %d extra copies, %d MB; same title: %d groups; %d folder pairs",
		time.Since(start), p.total.Load(), len(d.same), extra, d.wasted>>20, len(d.title), len(d.folders))
	// compare the whole sound of some groups, to check the fingerprints
	drive, files, wrong := filepath.VolumeName(source)+`\`, 0, 0
	for i := 0; i < len(d.same); i += len(d.same)/120 + 1 {
		var first []byte
		for _, k := range d.same[i] {
			b, err := os.ReadFile(drive + filepath.FromSlash(k.path))
			if err != nil {
				t.Fatal(err)
			}
			b = b[k.audio.start : k.audio.start+k.audio.size]
			files++
			if first == nil {
				first = b
			} else if !bytes.Equal(first, b) {
				wrong++
				t.Logf("  differs: %s", k.path)
			}
		}
	}
	t.Logf("whole sound compared: %d files, %d differ", files, wrong)
	for _, f := range d.folders[:min(8, len(d.folders))] {
		t.Logf("  %d shared (%d / %d): %s  ==  %s", f.shared, f.totalA, f.totalB, f.a, f.b)
	}
	for i := 0; i < len(d.title); i += len(d.title)/8 + 1 {
		for _, k := range d.title[i] {
			t.Logf("  title %d: %s - %s | %s | %d KB", i, k.artist, k.title, filepath.Base(k.path), k.size>>10)
		}
	}
}
