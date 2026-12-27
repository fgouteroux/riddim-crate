package music

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/fixture"
)

func TestCheckReader(t *testing.T) {
	good := fixture.MP3(2000)
	hole := bytes.Clone(good)
	clear(hole[300_000:500_000])
	noise := bytes.Clone(good)
	copy(noise[300_000:], bytes.Repeat([]byte("noise"), 40_000))
	tag := fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("A")))
	for name, c := range map[string]struct {
		data      []byte
		ext, want string
	}{
		"good":              {good, ".mp3", ""},
		"good with tags":    {append(bytes.Clone(tag), good...), ".mp3", ""},
		"junk at the start": {append(bytes.Repeat([]byte("z"), 5000), good...), ".mp3", ""},
		"short jingle":      {fixture.MP3(20), ".mp3", ""},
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
		got := pr.Kind
		if got != "" {
			got += ": " + pr.text
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
}

// Set RIDDIMCRATE_MUSIC to a music folder to try a real check (read only).
func TestRealProblems(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p Progress
	x, err := BuildIndex(source, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	found := x.Problems(&p)
	t.Logf("%v", time.Since(start))
	for _, k := range ProblemKinds {
		list := found[k.ID]
		t.Logf("== %s: %d", k.Name, len(list))
		for i := 0; i < len(list); i += len(list)/12 + 1 {
			short := list[i].Path
			if n := strings.Split(short, "/"); len(n) > 2 {
				short = strings.Join(n[len(n)-2:], "/")
			}
			t.Logf("   %s | %d KB | %s", list[i].Text, list[i].Size>>10, short)
		}
	}
}
