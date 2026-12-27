package main

import (
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// track is one audio file of the music folder.
type track struct {
	tags
	path   string // from the drive root, with /, as in the crates
	top    string // first folder below the music folder, or ""
	riddim string // riddim of its folder, or ""
	read   bool   // the tags could be read
	search string
	size   int64
	mod    time.Time
	audio  audio

	version string  // remix, intro…, or "" for an original song
	words   string  // clean, raw, or "" if unknown
	noTitle bool    // title comes from the file name
	checked bool    // sound was checked
	sound   problem // result of that check
}

// index is the content of a music folder.
type index struct {
	source string
	tracks []*track
	byPath map[string]*track
}

type progress struct{ done, total atomic.Int64 }

// buildIndex reads the tags of all tracks. Files that did not change since old
// are not read again.
func buildIndex(source string, old *index, p *progress) (*index, error) {
	idx := &index{source: source, byPath: map[string]*track{}}
	drive := filepath.VolumeName(source) + string(filepath.Separator)
	var todo []*track
	err := filepath.WalkDir(source, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "_Serato_" {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !isAudio(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, file)
		if err != nil {
			return err
		}
		t := &track{path: filepath.ToSlash(strings.TrimPrefix(file, drive)), size: info.Size(), mod: info.ModTime(), audio: audio{size: info.Size()}}
		dir := path.Dir(filepath.ToSlash(rel))
		if dir != "." {
			t.top, _, _ = strings.Cut(dir, "/")
		}
		t.riddim = riddimOf(path.Join(filepath.Base(source), dir))
		if old != nil {
			if o := old.byPath[t.path]; o != nil && o.size == t.size && o.mod.Equal(t.mod) {
				t.tags, t.audio, t.read = o.tags, o.audio, o.read
				t.noTitle, t.checked, t.sound = o.noTitle, o.checked, o.sound
			}
		}
		if !t.read && isMP3(file) {
			todo = append(todo, t)
		}
		idx.tracks = append(idx.tracks, t)
		idx.byPath[t.path] = t
		return nil
	})
	if err != nil {
		return nil, err
	}

	p.done.Store(0)
	p.total.Store(int64(len(todo)))
	jobs := make(chan *track)
	var wg sync.WaitGroup
	for range min(8, runtime.NumCPU()) {
		wg.Go(func() {
			for t := range jobs {
				if tg, a, err := audioOf(drive+filepath.FromSlash(t.path), t.size); err == nil {
					t.tags, t.audio, t.read = tg, a, true
				}
				p.done.Add(1)
			}
		})
	}
	for _, t := range todo {
		jobs <- t
	}
	close(jobs)
	wg.Wait()

	for _, t := range idx.tracks {
		if t.title == "" {
			t.noTitle = true
			t.title = strings.TrimSuffix(path.Base(t.path), path.Ext(t.path))
		}
		t.version, t.words = versionOf(t), wordsOf(t)
		t.search = pathKey(t.artist + " " + t.title + " " + path.Base(t.path) + " " + t.riddim)
	}
	return idx, nil
}

var (
	riddimWord = regexp.MustCompile(`(?i)\bridd?im\b`)
	severalOf  = regexp.MustCompile(`(?i)\b(singles?|riddim[sz]|collections?)\b`)
	inBrackets = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)
	notLetters = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	seriesName = regexp.MustCompile(`(?i)^\s*riddim driven\b`)
	leadingBPM = regexp.MustCompile(`^(\d+ )+`)
)

// riddimOf finds the riddim name in the deepest folder that names one:
// "93 PEPPERSEED RIDDIM (1994)" gives "pepperseed".
func riddimOf(dir string) string {
	parts := strings.Split(dir, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		name := inBrackets.ReplaceAllString(strings.ReplaceAll(parts[i], "_", " "), " ")
		name = seriesName.ReplaceAllString(name, "")
		at := riddimWord.FindStringIndex(name)
		if at == nil || severalOf.MatchString(name) {
			continue
		}
		clean := strings.TrimSpace(notLetters.ReplaceAllString(strings.ToLower(name[:at[0]]), " "))
		if short := leadingBPM.ReplaceAllString(clean+" ", ""); short != "" {
			clean = strings.TrimSpace(short)
		}
		if clean != "" {
			return clean
		}
	}
	return ""
}

// find returns the tracks that contain all the words of the query.
// find searches in some folders, or everywhere if folders is nil.
func (x *index) find(query string, limit int, folders ticks) []*track {
	words := strings.Fields(pathKey(query))
	var out []*track
	if len(words) == 0 {
		return out
	}
next:
	for _, t := range x.tracks {
		for _, w := range words {
			if !strings.Contains(t.search, w) {
				continue next
			}
		}
		if !folders.allow(t) {
			continue
		}
		if out = append(out, t); len(out) == limit {
			break
		}
	}
	return out
}

// tempoGap is the difference in BPM between two tempos. 75 and 150 count as
// the same tempo.
func tempoGap(a, b float64) float64 {
	return min(math.Abs(a-b), math.Abs(a-2*b), math.Abs(a-b/2))
}

type match struct {
	*track
	gap        float64 // -1 if the BPM is unknown
	sameRiddim bool
	goodKey    bool
}

type filter struct {
	gap    float64
	riddim bool // same riddim only
	key    bool // compatible keys only

	words   string   // see goodWords
	without []string // versions to leave out; "" is the original

	folders ticks // where to search; everywhere if nil
}

// matches returns the tracks that mix well with t, best first.
func (x *index) matches(t *track, f filter) []match {
	song := func(t *track) string { return pathKey(t.artist + "\x00" + t.title) }
	var all []match
	for _, o := range x.tracks {
		if o == t || !f.folders.allow(o) || song(o) == song(t) {
			continue
		}
		m := match{track: o, gap: -1, sameRiddim: t.riddim != "" && o.riddim == t.riddim, goodKey: compatible(t.key, o.key)}
		if t.bpm > 0 && o.bpm > 0 {
			m.gap = tempoGap(t.bpm, o.bpm)
		}
		if f.riddim && !m.sameRiddim || f.key && !m.goodKey || slices.Contains(f.without, o.version) || !o.goodWords(f.words) || m.gap > f.gap {
			continue
		}
		// without a BPM, only the riddim tells that two tracks go together
		if m.gap < 0 && !m.sameRiddim {
			continue
		}
		all = append(all, m)
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.sameRiddim != b.sameRiddim {
			return a.sameRiddim
		}
		if (a.gap < 0) != (b.gap < 0) {
			return b.gap < 0
		}
		if a.goodKey != b.goodKey {
			return a.goodKey
		}
		return a.gap < b.gap
	})
	// the same song is often in several folders: keep the best one
	seen := map[string]bool{}
	out := all[:0]
	for _, m := range all {
		if s := song(m.track); !seen[s] {
			seen[s] = true
			out = append(out, m)
		}
	}
	return out
}

// The crates below belong to the program: it replaces their content each time.
const (
	bpmCrate     = "Auto - BPM"
	analyzeCrate = "Auto - To analyze"
	matchCrate   = "Auto - Matches"
)

// bpmCrates groups the tracks by ranges of 5 BPM.
func (x *index) bpmCrates() []folder {
	return x.group(bpmCrate, func(t *track) (string, bool) {
		low := int(t.bpm) / 5 * 5
		return fmt.Sprintf("%03d-%03d", low, low+4), t.bpm > 0
	})
}

// analyzeCrates groups the MP3 without BPM by main folder.
func (x *index) analyzeCrates() []folder {
	return x.group(analyzeCrate, func(t *track) (string, bool) { return t.top, t.read && t.bpm == 0 })
}

// group returns a main crate with all the chosen tracks, then its subcrates.
func (x *index) group(name string, in func(*track) (string, bool)) []folder {
	subs := map[string][]string{}
	var all []string
	for _, t := range x.tracks {
		sub, ok := in(t)
		if !ok {
			continue
		}
		all = append(all, t.path)
		if sub != "" {
			subs[sub] = append(subs[sub], t.path)
		}
	}
	names := make([]string, 0, len(subs))
	for s := range subs {
		names = append(names, s)
	}
	sort.Strings(names)
	out := []folder{{crate: name, tracks: all}}
	for _, s := range names {
		out = append(out, folder{crate: name + "%%" + s, tracks: subs[s]})
	}
	return out
}

// replaceSteps writes the crates with exactly these tracks. Older subcrates
// that no longer apply are emptied, not deleted.
func replaceSteps(folders []folder, target string) ([]step, error) {
	var steps []step
	current := map[string]bool{}
	for _, f := range folders {
		s := step{crate: f.crate, action: create, added: len(f.tracks), total: len(f.tracks),
			file: filepath.Join(target, f.crate+".crate"), data: appendTracks(newCrate(), f.tracks)}
		if _, err := os.Stat(s.file); err == nil {
			s.action = complete
		}
		current[pathKey(f.crate+".crate")] = true
		steps = append(steps, s)
	}
	files, err := os.ReadDir(target)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	prefix := pathKey(folders[0].crate + "%%")
	for _, d := range files {
		key := pathKey(d.Name())
		if strings.HasPrefix(key, prefix) && strings.HasSuffix(key, ".crate") && !current[key] {
			steps = append(steps, step{crate: strings.TrimSuffix(d.Name(), ".crate"), action: complete,
				file: filepath.Join(target, d.Name()), data: newCrate()})
		}
	}
	return steps, nil
}

// matchSteps saves a selection under the "Matches" crate, which keeps the
// earlier ones.
func matchSteps(t *track, paths []string, target string) ([]step, error) {
	paths = append([]string{t.path}, paths...)
	name := t.title
	if t.artist != "" {
		name = t.artist + " - " + t.title
	}
	main, err := plan([]folder{{crate: matchCrate, tracks: paths}}, target, true)
	if err != nil {
		return nil, err
	}
	sub := folder{crate: matchCrate + "%%" + crateName(name), tracks: paths}
	s := step{crate: sub.crate, action: create, added: len(paths), total: len(paths),
		file: filepath.Join(target, sub.crate+".crate"), data: appendTracks(newCrate(), paths)}
	if _, err := os.Stat(s.file); err == nil {
		s.action = complete
	}
	return append(main, s), nil
}

// crateName makes a text usable as a crate name, which is also a file name.
func crateName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`\/:*?"<>|%`, r) {
			return ' '
		}
		return r
	}, s)
	if r := []rune(strings.Join(strings.Fields(s), " ")); len(r) > 80 {
		s = string(r[:80])
	} else {
		s = string(r)
	}
	if s = strings.Trim(s, " ."); s == "" {
		return "Untitled"
	}
	return s
}
