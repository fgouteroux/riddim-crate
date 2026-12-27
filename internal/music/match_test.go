package music

import (
	"os"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/serato"
)

func TestRiddimOf(t *testing.T) {
	for in, want := range map[string]string{
		"dj/90s/93 PEPPERSEED RIDDIM (1994)":                              "pepperseed",
		"dj/VICTORY ROCK RIDDIM [FULL PROMO]/extra":                       "victory rock",
		"dj/REGGAE SINGLES & RIDDIMS/OCTOBER 2022 [RIDDIM & SINGLES]/one": "",
		"dj/(96) MY_LIFE_RIDDIM-DJ_FRASS":                                 "my life",
		"dj/Riddim Driven - Fever Pitch Riddim (1994)":                    "fever pitch",
		"dj/(100) SMOKIN' RIDDIM - (www.site.net)":                        "smokin",
		"dj/2010 RIDDIM": "2010",
		"dj/SOUL":        "",
	} {
		if got := riddimOf(in); got != want {
			t.Errorf("riddimOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCrateName(t *testing.T) {
	for in, want := range map[string]string{`A/C: "x"%%y?`: "A C x y", " . ": "Untitled", strings.Repeat("é", 90): strings.Repeat("é", 80)} {
		if got := serato.CrateName(in); got != want {
			t.Errorf("crateName(%q) = %q", in, got)
		}
	}
}

// Set RIDDIMCRATE_MUSIC to a music folder to measure a real scan (read only).
func TestRealMusic(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("RIDDIMCRATE_MUSIC not set")
	}
	var p Progress
	for _, pass := range []string{"first", "second"} {
		start := time.Now()
		x, err := BuildIndex(source, nil, &p)
		if err != nil {
			t.Fatal(err)
		}
		bpm, key, riddim, bad := 0, 0, 0, 0
		for _, k := range x.Tracks {
			if k.BPM > 0 {
				bpm++
			}
			if k.Key != "" {
				key++
			}
			if k.Riddim != "" {
				riddim++
			}
			if !k.Read {
				bad++
			}
		}
		t.Logf("%s: %d tracks, %d bpm, %d keys, %d riddim, %d unread, %v", pass, len(x.Tracks), bpm, key, riddim, bad, time.Since(start))
		for _, k := range x.Find("victory rock alaine", 3, nil) {
			t.Logf("  %s - %s %v %s [%s]", k.Artist, k.Title, k.BPM, k.Key, k.Riddim)
			for i, m := range x.Matches(k, Filter{Gap: 3}) {
				if i < 16 {
					t.Logf("     %s - %s %v %s same=%v", m.Artist, m.Title, m.BPM, m.Key, m.SameRiddim)
				}
			}
			break
		}
	}
}
