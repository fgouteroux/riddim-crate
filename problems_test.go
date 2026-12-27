package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mp3 returns n frames of 128 kbit/s, the first with the size of the sound.
func mp3(n int) []byte {
	const size = 417
	var b []byte
	for range n {
		f := make([]byte, size)
		copy(f, "\xff\xfb\x90\x00")
		for i := 4; i < size; i++ {
			f[i] = byte(i%200) + 1
		}
		b = append(b, f...)
	}
	info := append([]byte("Info\x00\x00\x00\x03"), 0, 0, 0, byte(n))
	copy(b[36:], binary.BigEndian.AppendUint32(info, uint32(len(b))))
	return b
}

func TestCheckReader(t *testing.T) {
	good := mp3(2000)
	hole := bytes.Clone(good)
	clear(hole[300_000:500_000])
	noise := bytes.Clone(good)
	copy(noise[300_000:], bytes.Repeat([]byte("noise"), 40_000))
	tag := id3(3, frame(3, "TIT2", text("A")))
	for name, c := range map[string]struct {
		data      []byte
		ext, want string
	}{
		"good":              {good, ".mp3", ""},
		"good with tags":    {append(bytes.Clone(tag), good...), ".mp3", ""},
		"junk at the start": {append(bytes.Repeat([]byte("z"), 5000), good...), ".mp3", ""},
		"short jingle":      {mp3(20), ".mp3", ""},
		"cut":               {good[:len(good)/2], ".mp3", "cut: about 50% of the track is missing"},
		"hole":              {hole, ".mp3", "damaged: empty in 2 of the 6 places checked"},
		"noise":             {noise, ".mp3", "damaged: unreadable in 2 of the 6 places checked"},
		"zeros":             {make([]byte, 200_000), ".mp3", "broken: contains only zeros"},
		"text":              {bytes.Repeat([]byte("hello"), 50_000), ".mp3", "broken: no MP3 sound found"},
		"saved web page":    {bytes.Repeat([]byte("<!DOCTYPE html>"), 500), ".mp3", "broken: not music, the content is: web page"},
		"only tags":         {tag, ".mp3", "broken: no sound in the file"},
		"renamed m4a":       {append([]byte("\x00\x00\x00\x20ftypM4A "), good...), ".mp3", "type: the content is: M4A or MP4"},
		"mp3 in a wav":      {append([]byte("RIFF\x00\x00\x00\x00WAVEfmt \x1e\x00\x00\x00\x55\x00"), good...), ".mp3", "type: MP3 inside a WAV file: it may play, or not"},
		"wav":               {[]byte("RIFF\x00\x00\x00\x00WAVEfmt "), ".wav", ""},
		"bad wav":           {[]byte("hello, this is text"), ".wav", "broken: not a valid WAV file"},
		"renamed flac":      {[]byte("fLaC and the rest of it"), ".wav", "type: the content is: FLAC"},
	} {
		pr, err := checkReader(bytes.NewReader(c.data), int64(len(c.data)), c.ext)
		got := pr.kind
		if got != "" {
			got += ": " + pr.text
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
}

func TestGUIProblems(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	put(t, filepath.Join(root, "ok.mp3"), string(append(id3(3, frame(3, "TIT2", text("A")), frame(3, "TPE1", text("B"))), mp3(500)...)))
	put(t, filepath.Join(root, "BUSYSI~1.mp3"), string(append(id3(3, frame(3, "TPE1", text("B"))), mp3(500)...)))
	put(t, filepath.Join(root, "empty.mp3"), "")
	_, srv := startGUI(t, out)
	req := request{Source: root, Kind: "problems"}
	var d struct {
		Kinds []struct {
			ID   string
			Rows []struct{ Path, Problem string }
		}
		Tracks int
	}
	for range 2 { // the second time uses what was already checked
		if code := post(t, srv, "/api/problems?token=secret", req, &d); code != 200 || d.Tracks != 3 || len(d.Kinds) != len(problemKinds) {
			t.Fatalf("%d %+v", code, d)
		}
		got := map[string]int{}
		for _, k := range d.Kinds {
			got[k.ID] = len(k.Rows)
		}
		if got["broken"] != 1 || got["name"] != 1 || got["tags"] != 2 || got["cut"]+got["damaged"]+got["type"] != 0 {
			t.Errorf("%v", got)
		}
	}
	if code := post(t, srv, "/api/save-auto?token=secret", req, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "Auto - Problems%%Unreadable.crate")); err != nil {
		t.Error(err)
	}
}

// Set RIDDIMCRATE_MUSIC to a music folder to try a real check (read only).
func TestRealProblems(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p progress
	x, err := buildIndex(source, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	found := x.problems(&p)
	t.Logf("%v", time.Since(start))
	for _, k := range problemKinds {
		list := found[k.id]
		t.Logf("== %s: %d", k.name, len(list))
		for i := 0; i < len(list); i += len(list)/12 + 1 {
			short := list[i].path
			if n := strings.Split(short, "/"); len(n) > 2 {
				short = strings.Join(n[len(n)-2:], "/")
			}
			t.Logf("   %s | %d KB | %s", list[i].text, list[i].size>>10, short)
		}
	}
}
