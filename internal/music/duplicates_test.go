package music

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"riddim-crate/internal/fixture"
)

func TestDuplicates(t *testing.T) {
	root := t.TempDir()
	song := func(file, artist, title string, data []byte, tail string) {
		var frames [][]byte
		if title != "" {
			frames = append(frames, fixture.Frame(3, "TIT2", fixture.Text(title)))
		}
		if artist != "" {
			frames = append(frames, fixture.Frame(3, "TPE1", fixture.Text(artist)))
		}
		b := bytes.Join([][]byte{fixture.ID3(3, frames...), data, []byte(tail)}, nil)
		fixture.Put(t, filepath.Join(root, filepath.FromSlash(file)), string(b))
	}
	v1 := "TAG" + string(make([]byte, 125))
	a, b, c := fixture.Sound(1, 300_000), fixture.Sound(2, 300_000), fixture.Sound(3, 300_000)
	changed := bytes.Clone(a)
	changed[150_000]++ // same length, other sound
	song("X/1.mp3", "Alaine", "Victory", a, "")
	song("X/2.mp3", "Bugle", "What", b, "")
	song("X/3.mp3", "", "", c, "")
	song("Y/1 copy.mp3", "", "Other tags, much longer than before", a, v1)
	song("Y/2.mp3", "Bugle", "What", b, "")
	song("Y/3.mp3", "", "", c, "")
	song("Z/live.mp3", "ALAINE", "victory!", changed, "")
	song("Z/Track 01.mp3", "", "Track 01", fixture.Sound(4, 200_000), "")
	song("W/Track 01.mp3", "", "Track 01", fixture.Sound(5, 200_001), "")
	song("Z/tiny.mp3", "", "", []byte("abc"), "")
	song("W/tiny.mp3", "", "", []byte("abc"), "")

	before := map[string]time.Time{}
	filepath.Walk(root, func(p string, i os.FileInfo, _ error) error { before[p] = i.ModTime(); return nil })

	var p Progress
	x, err := BuildIndex(root, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	d := x.Duplicates(&p)
	if len(d.Same) != 3 {
		t.Errorf("same recording: %d groups, want 3", len(d.Same))
	}
	for _, g := range d.Same {
		if len(g) != 2 || g[0].Audio.size != 300_000+50 && g[0].Audio.size != 300_000 {
			t.Errorf("group: %+v", g[0].Audio)
		}
	}
	if len(d.Title) != 1 || len(d.Title[0]) != 2 || d.Title[0][0].Artist == d.Title[0][1].Artist {
		t.Errorf("same title: %v", d.Title)
	}
	if len(d.Folders) != 1 || d.Folders[0].Shared != 3 {
		t.Errorf("folders: %+v", d.Folders)
	}
	if d.Wasted < 900_000 || d.Wasted > 910_000 {
		t.Errorf("wasted: %d", d.Wasted)
	}
	if c := d.Crates(); len(c) != 3 || len(c[0].Tracks) != 7 || len(c[1].Tracks) != 6 || len(c[2].Tracks) != 2 {
		t.Errorf("crates: %+v", c)
	}
	// reading again keeps the fingerprints
	again, err := BuildIndex(root, x, &p)
	if err != nil {
		t.Fatal(err)
	}
	if d := again.Duplicates(&p); len(d.Same) != 3 || p.Total.Load() != 0 {
		t.Errorf("second search: %d groups, %d files read", len(d.Same), p.Total.Load())
	}
	filepath.Walk(root, func(p string, i os.FileInfo, _ error) error {
		if !before[p].Equal(i.ModTime()) {
			t.Errorf("%s was modified", p)
		}
		return nil
	})
}

// Set RIDDIMCRATE_MUSIC to a music folder to try a real search (read only).
func TestRealDuplicates(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p Progress
	start := time.Now()
	x, err := BuildIndex(source, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("index: %v", time.Since(start))
	start = time.Now()
	d := x.Duplicates(&p)
	extra := 0
	for _, g := range d.Same {
		extra += len(g) - 1
	}
	t.Logf("%v, %d files compared; same recording: %d groups, %d extra copies, %d MB; same title: %d groups; %d folder pairs",
		time.Since(start), p.Total.Load(), len(d.Same), extra, d.Wasted>>20, len(d.Title), len(d.Folders))
	// compare the whole sound of some groups, to check the fingerprints
	drive, files, wrong := filepath.VolumeName(source)+`\`, 0, 0
	for i := 0; i < len(d.Same); i += len(d.Same)/120 + 1 {
		var first []byte
		for _, k := range d.Same[i] {
			b, err := os.ReadFile(drive + filepath.FromSlash(k.Path))
			if err != nil {
				t.Fatal(err)
			}
			b = b[k.Audio.start : k.Audio.start+k.Audio.size]
			files++
			if first == nil {
				first = b
			} else if !bytes.Equal(first, b) {
				wrong++
				t.Logf("  differs: %s", k.Path)
			}
		}
	}
	t.Logf("whole sound compared: %d files, %d differ", files, wrong)
	for _, f := range d.Folders[:min(8, len(d.Folders))] {
		t.Logf("  %d shared (%d / %d): %s  ==  %s", f.Shared, f.TotalA, f.TotalB, f.A, f.B)
	}
	for i := 0; i < len(d.Title); i += len(d.Title)/8 + 1 {
		for _, k := range d.Title[i] {
			t.Logf("  title %d: %s - %s | %s | %d KB", i, k.Artist, k.Title, filepath.Base(k.Path), k.Size>>10)
		}
	}
}
