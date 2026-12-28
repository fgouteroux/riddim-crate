package music

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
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
		set, _ := b.Build(first)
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
		if same, _ := again.Build(first); !slices.Equal(same, set) {
			t.Errorf("%s: the same seed gives another set", name)
		}
		o.Seed = 7
		other, _ := x.NewSet(first, o)
		if diff, _ := other.Build(first); slices.Equal(diff, set) {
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

// The wanted tracks are all there, whatever their order, with small steps.
func TestWantedInSet(t *testing.T) {
	x := fakeMusic()
	first := x.Tracks[15] // 85 BPM
	for name, c := range map[string]struct {
		o      SetOptions
		wanted []int
		missed []int
	}{
		"none":       {SetOptions{Count: 20}, nil, nil},
		"near":       {SetOptions{Count: 20}, []int{58, 100, 137}, nil},             // 88, 90, 87
		"far":        {SetOptions{Count: 20}, []int{35, 62, 22}, nil},               // 105, 92, 92
		"both sides": {SetOptions{Count: 30}, []int{31, 5}, nil},                    // 101, 75
		"up":         {SetOptions{Count: 20, Direction: 1}, []int{30, 60, 98}, nil}, // 100, 90, 88
		"down":       {SetOptions{Count: 20, Direction: -1}, []int{4, 50, 87}, nil}, // 74, 80, 77
		"twice":      {SetOptions{Count: 20}, []int{58, 58, 15}, nil},
		"short":      {SetOptions{Count: 4}, []int{58, 39}, []int{39}}, // 88, 109
		"full":       {SetOptions{Count: 3}, []int{55, 95, 135}, nil},  // 85: one too many
	} {
		c.o.Gap, c.o.Juggle = 3, 3
		var wanted []*Track
		for _, i := range c.wanted {
			wanted = append(wanted, x.Tracks[i])
		}
		b, err := x.NewSet(first, c.o)
		if err != nil {
			t.Fatal(err)
		}
		set, missed := b.Build(first, wanted...)
		if len(set) != c.o.Count || set[0] != first {
			t.Fatalf("%s: %d tracks", name, len(set))
		}
		if name == "full" {
			if len(missed) != 1 {
				t.Errorf("%s: %d missed", name, len(missed))
			}
		} else if len(missed) != len(c.missed) || len(missed) == 1 && missed[0] != x.Tracks[c.missed[0]] {
			t.Errorf("%s: missed %v", name, missed)
		}
		songs, last := map[string]bool{}, first.BPM
		for i, s := range set {
			if songs[SameSong(s)] {
				t.Errorf("%s: %s twice", name, s.Title)
			}
			songs[SameSong(s)] = true
			if i > 0 && tempoGap(set[i-1].BPM, s.BPM) > 2*c.o.Gap {
				t.Errorf("%s: from %v to %v BPM", name, set[i-1].BPM, s.BPM)
			}
			if slices.Contains(wanted, s) {
				if (s.BPM-last)*float64(c.o.Direction) < 0 {
					t.Errorf("%s: the wanted tracks go the wrong way", name)
				}
				last = s.BPM
			}
		}
		for _, w := range wanted {
			if slices.Contains(set, w) == slices.Contains(missed, w) {
				t.Errorf("%s: %s is neither in the set nor missed", name, w.Title)
			}
		}
		if again, _ := b.Build(first, wanted...); !slices.Equal(again, set) {
			t.Errorf("%s: the same choice gives another set", name)
		}
	}

	// nothing leads from 85 to 109 BPM: the track is given back, the others stay
	b, _ := x.NewSet(first, SetOptions{Count: 20, Gap: 3, Juggle: 3})
	b.pool = slices.DeleteFunc(b.pool, func(t *Track) bool { return t.BPM > 92 })
	set, missed := b.Build(first, x.Tracks[39], x.Tracks[58])
	if len(set) != 20 || !slices.Contains(set, x.Tracks[58]) || !slices.Equal(missed, []*Track{x.Tracks[39]}) {
		t.Errorf("%d tracks, missed %v", len(set), missed)
	}

	// 150 BPM is mixed as 75
	x.Tracks[5].BPM = 150
	b, _ = x.NewSet(first, SetOptions{Count: 20, Gap: 3, Juggle: 3})
	if set, missed := b.Build(first, x.Tracks[5], x.Tracks[60]); len(set) != 20 || len(missed) > 0 {
		t.Errorf("%d tracks, missed %v", len(set), missed)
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

// Set RIDDIMCRATE_MUSIC to a music folder to see real sets around wanted tracks
// (read only).
func TestRealWanted(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p Progress
	x, err := BuildIndex(source, nil, &p)
	if err != nil {
		t.Fatal(err)
	}
	for _, queries := range [][]string{
		{"murder she wrote", "bam bam", "tempted to touch"},
		{"alaine victory rock", "sean paul get busy", "beres hammond", "sizzla", "vybz kartel", "capleton", "buju banton", "bob marley", "shaggy"},
	} {
		var wanted []*Track
		for _, q := range queries {
			for _, s := range x.Find(q, 20, nil) {
				if s.BPM > 0 {
					wanted = append(wanted, s)
					break
				}
			}
		}
		if len(wanted) < 2 {
			continue
		}
		b, err := x.NewSet(wanted[0], SetOptions{Count: 20, Gap: 3, Juggle: 3})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		set, missed := b.Build(wanted[0], wanted[1:]...)
		t.Logf("== %d wanted, %d tracks, %d missed, %v", len(wanted), len(set), len(missed), time.Since(start).Round(time.Millisecond))
		for i, s := range set {
			mark := " "
			if slices.Contains(wanted, s) {
				mark = "*"
			}
			t.Logf("%2d%s %6.2f %-3s %s - %s [%s]", i+1, mark, s.BPM, s.Key, s.Artist, s.Title, s.Riddim)
		}
		for _, s := range missed {
			t.Logf("missed %6.2f %s - %s", s.BPM, s.Artist, s.Title)
		}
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
		set, _ := b.Build(first[0])
		for i, s := range set {
			t.Logf("%2d %6.2f %-3s %s - %s [%s] <%s>", i+1, s.BPM, s.Key, s.Artist, s.Title, s.Riddim, strings.Join(strings.Split(s.Path, "/")[4:], "/"))
		}
	}
}
