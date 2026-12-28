package music

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"riddim-crate/internal/fixture"
)

// riff makes a WAV with a sound of the given format, and other parts after it.
func riff(format byte, sound []byte, after ...[]byte) []byte {
	part := func(name string, b []byte) []byte {
		out := append([]byte(name), binary.LittleEndian.AppendUint32(nil, uint32(len(b)))...)
		if out = append(out, b...); len(b)%2 == 1 {
			out = append(out, 0)
		}
		return out
	}
	body := append([]byte("WAVE"), part("fmt ", append([]byte{format, 0}, make([]byte, 28)...))...)
	body = append(body, part("fact", make([]byte, 4))...)
	body = append(body, part("data", sound)...)
	for i, b := range after {
		body = append(body, part([]string{"LIST", "id3 "}[i], b)...)
	}
	return append(append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...), body...)
}

func TestUnwrap(t *testing.T) {
	sound := fixture.MP3(501) // an odd size
	tag := fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("Retreat")))
	inner := fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("Inside")))
	old := append([]byte("TAG"), make([]byte, 125)...)
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	unknown := riff(0x55, sound)
	binary.LittleEndian.PutUint32(unknown[bytes.Index(unknown, []byte("data"))+4:], 0xffffffff)

	for name, c := range map[string]struct{ data, want []byte }{
		"tags and sound":  {join(tag, riff(0x55, sound)), join(tag, sound)},
		"other parts":     {join(tag, riff(0x55, sound, []byte("abc"), inner)), join(tag, sound)},
		"tags inside":     {riff(0x55, sound, []byte("abc"), inner), join(inner, sound)},
		"old tags":        {join(tag, riff(0x55, sound), old), join(tag, sound, old)},
		"unknown size":    {unknown[:len(unknown)-1], sound},
		"real wav":        {join(tag, riff(1, sound)), nil},
		"no sound":        {join(tag, riff(0x55, nil)), nil},
		"cut":             {join(tag, riff(0x55, sound)[:100_000]), nil},
		"normal mp3":      {join(tag, sound), nil},
		"sound not found": {join(tag, riff(0x55, bytes.Repeat([]byte("x"), 90_000))), nil},
		"empty":           {nil, nil},
	} {
		dir := t.TempDir()
		file := filepath.Join(dir, "a.mp3")
		fixture.Put(t, file, string(c.data))
		when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
		os.Chtimes(file, when, when)
		repaired, err := Unwrap(file)
		if got, _ := os.ReadFile(file); !bytes.Equal(got, c.data) {
			t.Errorf("%s: the original was changed", name)
		}
		if c.want == nil {
			if left, _ := os.ReadDir(dir); err == nil || repaired != "" || len(left) != 1 {
				t.Errorf("%s: %q, %v, %d files", name, repaired, err, len(left))
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got, _ := os.ReadFile(repaired); !bytes.Equal(got, c.want) {
			t.Errorf("%s: %d bytes, want %d", name, len(got), len(c.want))
		}
		if info, _ := os.Stat(repaired); !info.ModTime().Equal(when) {
			t.Errorf("%s: %v", name, info.ModTime())
		}
	}
}

func TestGoodQuality(t *testing.T) {
	for _, c := range []struct {
		path       string
		kbps, want int
		good       bool
	}{{"a.mp3", 128, 0, true}, {"a.mp3", 128, 192, false}, {"a.mp3", 192, 192, true}, {"a.mp3", 0, 0, true}, {"a.mp3", 0, 160, false}, {"a.WAV", 0, 320, true}, {"a.flac", 0, 320, true}, {"a.m4a", 256, 320, false}} {
		if got := (&Track{Path: c.path, Kbps: c.kbps}).goodQuality(c.want); got != c.good {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestQuality(t *testing.T) {
	root := t.TempDir()
	tag := fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("A")), fixture.Frame(3, "APIC", make([]byte, 300_000)))
	fixture.Put(t, filepath.Join(root, "small.mp3"), string(fixture.MP3(300)))
	fixture.Put(t, filepath.Join(root, "picture.mp3"), string(tag)+string(fixture.MP3(300)))
	fixture.Put(t, filepath.Join(root, "late.mp3"), string(make([]byte, 30_000))+string(fixture.MP3(300)))
	fixture.Put(t, filepath.Join(root, "text.mp3"), "hello")
	fixture.Put(t, filepath.Join(root, "sound.wav"), "RIFF")
	var p Progress
	x, err := BuildIndex(root, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	again, err := BuildIndex(root, x, &p)
	if err != nil {
		t.Fatal(err)
	}
	for i, tr := range x.Tracks {
		want := map[string]int{"small.mp3": 128, "picture.mp3": 128, "late.mp3": 128}[filepath.Base(tr.Path)]
		// a silent start is counted in the mean of a file that tells its length
		if tr.Kbps < want || tr.Kbps > want*3/2 || again.Tracks[i].Kbps != tr.Kbps {
			t.Errorf("%s: %d, then %d", tr.Path, tr.Kbps, again.Tracks[i].Kbps)
		}
	}
}
