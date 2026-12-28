package music

import (
	"path"
	"regexp"
	"strings"
)

// The versions of a song, as its title or its file name tells them. There is
// no way to know when neither says it.
const (
	Remix        = "remix"
	mashup       = "mashup"
	cover        = "cover"
	Live         = "live"
	acapella     = "acapella"
	Instrumental = "instrumental"
	dubplate     = "dubplate"
	intro        = "intro" // the original song, with a few bars added to mix it
	edit         = "edit"  // the original song, made longer or shorter
)

// Versions are all those that a track can have, besides the original.
var Versions = []string{Remix, mashup, cover, Live, acapella, Instrumental, dubplate, intro, edit}

// versionRule finds a version by a word that is clear anywhere, or by one that
// only counts in brackets or at the end: "Cover Girl" is not a cover.
type versionRule struct {
	kind             string
	anywhere, inside *regexp.Regexp
}

// The first rule that fits wins.
var versionRules = []versionRule{
	{mashup, regexp.MustCompile(`\bbootleg\b`), regexp.MustCompile(`\b(mash-? ?up|blend|vs)\b`)},
	{Remix, regexp.MustCompile(`\b(remix(ed|x)?|re-mix|rmx|refix)\b`), regexp.MustCompile(`mix by |\b(flip|vip mix|sped up|slowed|screwed)\b`)},
	{cover, nil, regexp.MustCompile(`\bcover( version)?$`)},
	{dubplate, regexp.MustCompile(`\bdub ?plate\b`), nil},
	{intro, nil, regexp.MustCompile(`\bacc?app?ell?a (intro|outro|in|out)\b`)},
	{acapella, regexp.MustCompile(`\bacc?app?ell?a\b`), nil},
	{Instrumental, regexp.MustCompile(`\b(instrumentals?|karaoke|riddim version)\b`), regexp.MustCompile(`^(inst|dub|version|dub version|dub mix)$`)},
	{Live, nil, regexp.MustCompile(`^live$|^live (at|in|from|on|version|session)\b|\blive version$`)},
	{Remix, nil, regexp.MustCompile(`\b(amapiano|twerk|electro|house|moombahton|trap|afro(beats?)?|dancehall|reggae|soca|drum (n|and|&) bass|dnb|jungle|techno|disco|club) (edit|mix|version)\b`)},
	{intro, nil, regexp.MustCompile(`\b(intro|outro)\b`)},
	{edit, nil, regexp.MustCompile(`\b(edit|extended|quick ?hit+er|quick ?hit|transition|redrum|re-drum)\b`)},
}

var (
	bracketed = regexp.MustCompile(`[(\[]([^()\[\]]*)[)\]]?`)
	namedMix  = regexp.MustCompile(`^(.+) mix$`) // "Jay Boogey Mix" is a remix, "Radio Mix" is not
	plainMix  = regexp.MustCompile(`\b(original|radio|extended|album|main|single|full|intro|outro|clean|dirty|raw|short|long|street|video|final|master|riddim|\d+ ?bars?|12|7|inch|lp|dj)\b`)
	lastPart  = regexp.MustCompile(`.* [-–] +`)
	versions  = []string{"mix", "edit", "remix", "refix", "rmx", "mash", "bootleg", "blend", "vs", "flip", "sped", "slowed", "screwed", "cover", "dub",
		"pella", "instr", "(inst", "[inst", "karaoke", "version", "live", "tro", "extended", "quick", "transition", "drum"}
)

// The words of a song, when its title or its file name tells: "" is unknown.
const (
	clean = "clean" // no swear words
	raw   = "raw"   // Raw, Dirty or Explicit: nothing is hidden
)

var (
	cleanWord = regexp.MustCompile(`\bclean(\d+mix)?\b`)
	rawWord   = regexp.MustCompile(`\b(raw|dirty|explicit|uncensored)(\d+mix)?\b`)
	// "Song [Remix] Clean", "Song--Raw", "Artist - Song - Clean - site"
	afterSong = regexp.MustCompile(`(?:[)\]] *|.--+ *| - .+ - )(raw|dirty|explicit|clean)(?: - |\)?$)`)
	endsWith  = regexp.MustCompile(`. [-–]+ *((raw|dirty|explicit|clean)( version)?)$`)
)

// wordsOf returns the kind of words of a track. Raw wins when both are there,
// so that nothing doubtful passes for clean.
func wordsOf(t *Track) string {
	name := strings.TrimSuffix(path.Base(t.Path), path.Ext(t.Path))
	title := strings.ToLower(t.Title)
	file := strings.ToLower(strings.ReplaceAll(name, "_", " "))
	inside := insideOf(title, file)
	for _, s := range []string{title, file} {
		if m := afterSong.FindStringSubmatch(s); m != nil {
			inside = append(inside, m[1])
		}
	}
	if m := endsWith.FindStringSubmatch(title); m != nil && t.Artist != "" {
		inside = append(inside, m[1])
	}
	words := ""
	for _, s := range inside {
		if rawWord.MatchString(s) {
			return raw
		}
		if cleanWord.MatchString(s) {
			words = clean
		}
	}
	return words
}

// insideOf returns the parts of titles that tell about the version: those in
// brackets, and the last one of "Artist - Song - Dub".
func insideOf(titles ...string) []string {
	var out []string
	for _, s := range titles {
		for _, m := range bracketed.FindAllStringSubmatch(s, -1) {
			out = append(out, strings.TrimSpace(m[1]))
		}
		if strings.Count(s, " - ") > 1 {
			out = append(out, strings.TrimSpace(lastPart.ReplaceAllString(s, "")))
		}
	}
	return out
}

// goodQuality reports whether a track has at least this bitrate. A sound without
// loss is always good, and an unknown bitrate only when nothing is asked.
func (t *Track) goodQuality(kbps int) bool {
	switch strings.ToLower(path.Ext(t.Path)) {
	case ".wav", ".flac", ".aif", ".aiff":
		return true
	}
	return t.Kbps >= kbps
}

// goodWords reports whether a track passes a choice of words: "clean" or "raw"
// for those that say so, "notraw" for all but the raw ones, "" for all.
func (t *Track) goodWords(want string) bool {
	return want == "" || t.Words == want || want == "notraw" && t.Words != raw
}

// versionOf returns the version of a track, or "" for an original song.
func versionOf(t *Track) string {
	name := strings.TrimSuffix(path.Base(t.Path), path.Ext(t.Path))
	texts := []string{strings.ToLower(t.Title), strings.ToLower(strings.ReplaceAll(name, "_", " "))}
	some := false
	for _, s := range texts {
		for _, w := range versions {
			if some = some || strings.Contains(s, w); some {
				break
			}
		}
	}
	if !some {
		return ""
	}
	inside := insideOf(texts...)
	for _, r := range versionRules {
		for _, s := range texts {
			if r.anywhere != nil && r.anywhere.MatchString(s) {
				return r.kind
			}
		}
		for _, s := range inside {
			if r.inside != nil && r.inside.MatchString(s) {
				return r.kind
			}
		}
	}
	for _, s := range inside {
		if m := namedMix.FindStringSubmatch(s); m != nil && !plainMix.MatchString(m[1]) {
			return Remix
		}
	}
	return ""
}
