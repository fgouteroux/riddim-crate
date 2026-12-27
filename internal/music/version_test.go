package music

import (
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVersionOf(t *testing.T) {
	for title, want := range map[string]string{
		"Dude (2 Reasons Remix) (Clean)": Remix, "Go Dung RMX": Remix, "All Ah We (SMJ Refix)": Remix, "Water (Jay Boogey Mix)": Remix,
		"Search & Rescue (Amapiano Edit)": Remix, "Sahara (Slowed)": Remix, "Something New (Funkymix By Mark Roberts)": Remix,
		"Popular Party [DanFX Mashup]": mashup, "Mash Up": "", "Vivir Mi Vida [8BAR MIX]": "", "Omen (Nix K Bootleg)": mashup,
		"Hello (Reggae Cover)": cover, "Cover Girl": "", "Under Cover": "",
		"One Life To Live": "", "Exodus (Live)": Live, "Exodus (Live at the Rainbow)": Live,
		"Only Human (Intro)": intro, "Wy@ (Intro Edit) (Clean)": intro, "Levitating (Acapella Out)": intro,
		"One Kiss (Radio Edit)": edit, "One Kiss (Extended Mix)": edit,
		"Alright (Acapella)": acapella, "Jeans (Instrumental)": Instrumental, "Jeans (Version)": Instrumental, "Rub A Dub": "",
		"Jumpan (Dubplate)":     dubplate,
		"Mayday (Original Mix)": "", "My Body (Album Version)": "", "Lollipop [Clean]": "", "Mixed Emotions": "", "Victory Rock": "",
	} {
		if got := versionOf(&Track{tags: tags{Title: title}, Path: "dj/1.mp3"}); got != want {
			t.Errorf("%s: %q instead of %q", title, got, want)
		}
		if got := versionOf(&Track{tags: tags{Title: "Song"}, Path: "dj/A - " + title + ".mp3"}); got != want {
			t.Errorf("file %s: %q instead of %q", title, got, want)
		}
	}
	for title, want := range map[string]bool{"Song (Instrumental)": true, "Song (Remix) Instrumental": false, "Song Inst": false, "Song (Intro Edit)": true, "Intro": false, "Song (Remix)": true} {
		k := &Track{tags: tags{Title: title, Artist: "A", BPM: 90}, Path: "dj/1.mp3", Size: 5 << 20}
		k.Version = versionOf(k)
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
		k := &Track{tags: tags{Title: title, Artist: "A"}, Path: "dj/Clean Bandit.mp3"}
		k.Words = wordsOf(k)
		if k.Words != want {
			t.Errorf("%s: %q instead of %q", title, k.Words, want)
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
	x, err := BuildIndex(source, nil, &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	by := map[string][]*Track{}
	for _, k := range x.Tracks {
		v := versionOf(k)
		by[v] = append(by[v], k)
		if w := wordsOf(k); w != "" {
			by["words: "+w] = append(by["words: "+w], k)
		} else if s := strings.ToLower(k.Title + " " + k.Path[strings.LastIndex(k.Path, "/")+1:]); rawWord.MatchString(s) || cleanWord.MatchString(s) {
			by["words: missed?"] = append(by["words: missed?"], k)
		}
	}
	t.Log("time", time.Since(start))
	for v, all := range by {
		t.Logf("== %q: %d", v, len(all))
		for range 14 {
			k := all[rand.Intn(len(all))]
			t.Logf("   %s | %s", k.Title, k.Path[max(0, len(k.Path)-70):])
		}
	}
}
