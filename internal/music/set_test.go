package music

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// fakeMusic is a collection of 400 tracks from 70 to 109 BPM, on 40 riddims.
func fakeMusic() *Index {
	x := &Index{Source: `C:\dj`, ByPath: map[string]*Track{}}
	for i := range 400 {
		t := &Track{Path: fmt.Sprintf("dj/A/%d.mp3", i), Riddim: fmt.Sprintf("r%d", i%40), Size: 5 << 20, Checked: true, Read: true}
		t.Title, t.Artist = fmt.Sprintf("Song %d", i), fmt.Sprintf("Artist %c%c", 'a'+i%23, 'a'+i%7)
		t.BPM, t.Key = 70+float64(i%40), fmt.Sprintf("%dA", i%12+1)
		if i%50 == 0 {
			t.Path = fmt.Sprintf("dj/A/B/%d.mp3", i)
		}
		x.Tracks = append(x.Tracks, t)
		x.ByPath[t.Path] = t
	}
	return x
}

func TestBuildSet(t *testing.T) {
	x := fakeMusic()
	first := x.Tracks[15] // 85 BPM
	x.Tracks[95].Title += " (Instrumental)"
	x.Tracks[55].Sound = problem{"cut", "half is missing"}
	for name, o := range map[string]SetOptions{
		"steady": {Count: 20, Gap: 3, Juggle: 3, Folders: Ticks{"dj/A": true, "dj/A/B": false}},
		"faster": {Count: 20, Gap: 3, Juggle: 2, Folders: Ticks{"dj/A": true, "dj/A/B": false}, Direction: 1},
		"long":   {Count: 90, Gap: 3, Juggle: 3, Direction: 1},
		"slower": {Count: 20, Gap: 3, Juggle: 1, Folders: Ticks{"dj/A": true, "dj/A/B": false}, Direction: -1},
	} {
		b, err := x.NewSet(first, o)
		if err != nil {
			t.Fatal(err)
		}
		set := b.Build(first)
		if len(set) != o.Count || set[0] != first {
			t.Fatalf("%s: %d tracks", name, len(set))
		}
		songs, run := map[string]bool{}, 0
		for i, s := range set {
			if songs[SameSong(s)] {
				t.Errorf("%s: %s twice", name, s.Title)
			}
			songs[SameSong(s)] = true
			if o.Folders != nil && strings.HasPrefix(s.Path, "dj/A/B/") || s.Sound.Kind != "" || strings.Contains(s.Title, "Inst") {
				t.Errorf("%s: %s should not be there", name, s.Title)
			}
			if i == 0 || set[i-1].Riddim != s.Riddim {
				run = 0
			}
			if run++; run > o.Juggle {
				t.Errorf("%s: %d tracks in a row on %s", name, run, s.Riddim)
			}
			if i > 0 && tempoGap(set[i-1].BPM, s.BPM) > o.Gap {
				t.Errorf("%s: from %v to %v BPM", name, set[i-1].BPM, s.BPM)
			}
		}
		if end := set[len(set)-1].BPM - first.BPM; math.Abs(end-float64(o.Direction)*9.5) > 4 {
			t.Errorf("%s: the tempo changes by %v", name, end)
		}
		again, _ := x.NewSet(first, o)
		if !slices.Equal(again.Build(first), set) {
			t.Errorf("%s: the same seed gives another set", name)
		}
		o.Seed = 7
		other, _ := x.NewSet(first, o)
		if slices.Equal(other.Build(first), set) {
			t.Errorf("%s: another seed gives the same set", name)
		}

		// another track in the middle fits on both sides
		now := set[10]
		got := b.Choose(set, 10, now.BPM, map[string]bool{})
		if got == nil || slices.Contains(set, got) || tempoGap(set[9].BPM, got.BPM) > 6 || tempoGap(got.BPM, set[11].BPM) > 6 {
			t.Errorf("%s: replaced by %+v", name, got)
		}
		if next := b.Choose(set, 10, now.BPM, map[string]bool{got.Path: true}); next == got {
			t.Errorf("%s: a refused track is proposed again", name)
		}
	}
	if _, err := x.NewSet(&Track{}, SetOptions{}); err == nil {
		t.Error("a first track without a BPM was accepted")
	}
}

func TestSameSong(t *testing.T) {
	key := func(artist, title string) string { return SameSong(&Track{tags: tags{Artist: artist, Title: title}}) }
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

// Set RIDDIMCRATE_MUSIC to a music folder to see real sets (read only).
func TestRealSet(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p Progress
	x, err := BuildIndex(source, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"alaine victory rock", "beres hammond kids play", "sean paul get busy"} {
		first := x.Find(q, 1, nil)
		if len(first) == 0 {
			continue
		}
		b, err := x.NewSet(first[0], SetOptions{Count: 16, Gap: 3, Juggle: 3})
		if err != nil {
			t.Log(q, err)
			continue
		}
		t.Logf("== %s, folder %q, %d candidates", q, first[0].top, len(b.pool))
		for i, s := range b.Build(first[0]) {
			t.Logf("%2d %6.2f %-3s %s - %s [%s] <%s>", i+1, s.BPM, s.Key, s.Artist, s.Title, s.Riddim, strings.Join(strings.Split(s.Path, "/")[4:], "/"))
		}
	}
}
