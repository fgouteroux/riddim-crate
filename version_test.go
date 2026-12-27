package main

import (
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVersionOf(t *testing.T) {
	for title, want := range map[string]string{
		"Dude (2 Reasons Remix) (Clean)": remix, "Go Dung RMX": remix, "All Ah We (SMJ Refix)": remix, "Water (Jay Boogey Mix)": remix,
		"Search & Rescue (Amapiano Edit)": remix, "Sahara (Slowed)": remix, "Something New (Funkymix By Mark Roberts)": remix,
		"Popular Party [DanFX Mashup]": mashup, "Mash Up": "", "Vivir Mi Vida [8BAR MIX]": "", "Omen (Nix K Bootleg)": mashup,
		"Hello (Reggae Cover)": cover, "Cover Girl": "", "Under Cover": "",
		"One Life To Live": "", "Exodus (Live)": live, "Exodus (Live at the Rainbow)": live,
		"Only Human (Intro)": intro, "Wy@ (Intro Edit) (Clean)": intro, "Levitating (Acapella Out)": intro,
		"One Kiss (Radio Edit)": edit, "One Kiss (Extended Mix)": edit,
		"Alright (Acapella)": acapella, "Jeans (Instrumental)": instrumental, "Jeans (Version)": instrumental, "Rub A Dub": "",
		"Jumpan (Dubplate)":     dubplate,
		"Mayday (Original Mix)": "", "My Body (Album Version)": "", "Lollipop [Clean]": "", "Mixed Emotions": "", "Victory Rock": "",
	} {
		if got := versionOf(&track{tags: tags{title: title}, path: "dj/1.mp3"}); got != want {
			t.Errorf("%s: %q instead of %q", title, got, want)
		}
		if got := versionOf(&track{tags: tags{title: "Song"}, path: "dj/A - " + title + ".mp3"}); got != want {
			t.Errorf("file %s: %q instead of %q", title, got, want)
		}
	}
	for title, want := range map[string]bool{"Song (Instrumental)": true, "Song (Remix) Instrumental": false, "Song Inst": false, "Song (Intro Edit)": true, "Intro": false, "Song (Remix)": true} {
		k := &track{tags: tags{title: title, artist: "A", bpm: 90}, path: "dj/1.mp3", size: 5 << 20}
		k.version = versionOf(k)
		if usable(k) != want {
			t.Errorf("%s: usable is %v", title, !want)
		}
	}
}

func TestWordsOf(t *testing.T) {
	for title, want := range map[string]string{
		"Lollipop -- [CLEAN]": clean, "Consider (Remix) (Clean8Mix)": clean, "SkeeYee (Intro - Clean)": clean, "Sidung - Clean": clean, "Dunce Cheque [REMIX] CLEAN": clean, "No Judgement (Intro) Clean)": clean, "A - Sex - clean - dz": clean, "Popcaan - Clean - dz": "",
		"All Out [RAW]": raw, "Presha (Intro Edit) (Dirty)": raw, "Big FU (Dirty8Mix)": raw, "Song (Explicit)": raw, "Song (Clean) (Dirty)": raw, "Sidung - RAW": raw, "Dem Pree--RAW": raw,
		"Dirty Diana": "", "Create In Me A Clean Heart": "", "Raw": "", "Song (Explicitsoundz.com)": "", "One Kiss (Radio Edit)": "",
	} {
		k := &track{tags: tags{title: title, artist: "A"}, path: "dj/Clean Bandit.mp3"}
		k.words = wordsOf(k)
		if k.words != want {
			t.Errorf("%s: %q instead of %q", title, k.words, want)
		}
		if !k.goodWords("") || k.goodWords("clean") != (want == clean) || k.goodWords("raw") != (want == raw) || k.goodWords("notraw") != (want != raw) {
			t.Errorf("%s: wrong choice", title)
		}
	}
}

// Set RIDDIMCRATE_MUSIC to a music folder to see real versions (read only).
func TestRealVersions(t *testing.T) {
	source := os.Getenv("RIDDIMCRATE_MUSIC")
	if source == "" {
		t.Skip("no music folder")
	}
	x, err := buildIndex(source, nil, &progress{})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	by := map[string][]*track{}
	for _, k := range x.tracks {
		v := versionOf(k)
		by[v] = append(by[v], k)
		if w := wordsOf(k); w != "" {
			by["words: "+w] = append(by["words: "+w], k)
		} else if s := strings.ToLower(k.title + " " + k.path[strings.LastIndex(k.path, "/")+1:]); rawWord.MatchString(s) || cleanWord.MatchString(s) {
			by["words: missed?"] = append(by["words: missed?"], k)
		}
	}
	t.Log("time", time.Since(start))
	for v, all := range by {
		t.Logf("== %q: %d", v, len(all))
		for range 14 {
			k := all[rand.Intn(len(all))]
			t.Logf("   %s | %s", k.title, k.path[max(0, len(k.path)-70):])
		}
	}
}
