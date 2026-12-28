package music

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"riddim-crate/internal/serato"
)

// tempoGap is the difference in BPM between two tempos. 75 and 150 count as
// the same tempo.
func tempoGap(a, b float64) float64 {
	return min(math.Abs(a-b), math.Abs(a-2*b), math.Abs(a-b/2))
}

type match struct {
	*Track
	Gap        float64 // -1 if the BPM is unknown
	SameRiddim bool
	GoodKey    bool
}

type Filter struct {
	Gap    float64
	Riddim bool // same riddim only
	Key    bool // compatible keys only

	Words   string   // see goodWords
	Without []string // versions to leave out; "" is the original
	Quality int      // see goodQuality

	Folders Ticks // where to search; everywhere if nil
}

// Matches returns the tracks that mix well with t, best first.
func (x *Index) Matches(t *Track, f Filter) []match {
	song := func(t *Track) string { return serato.PathKey(t.Artist + "\x00" + t.Title) }
	var all []match
	for _, o := range x.Tracks {
		if o == t || !f.Folders.allow(o) || song(o) == song(t) {
			continue
		}
		m := match{Track: o, Gap: -1, SameRiddim: t.Riddim != "" && o.Riddim == t.Riddim, GoodKey: compatible(t.Key, o.Key)}
		if t.BPM > 0 && o.BPM > 0 {
			m.Gap = tempoGap(t.BPM, o.BPM)
		}
		if f.Riddim && !m.SameRiddim || f.Key && !m.GoodKey || slices.Contains(f.Without, o.Version) || !o.goodWords(f.Words) || !o.goodQuality(f.Quality) || m.Gap > f.Gap {
			continue
		}
		// without a BPM, only the riddim tells that two tracks go together
		if m.Gap < 0 && !m.SameRiddim {
			continue
		}
		all = append(all, m)
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.SameRiddim != b.SameRiddim {
			return a.SameRiddim
		}
		if (a.Gap < 0) != (b.Gap < 0) {
			return b.Gap < 0
		}
		if a.GoodKey != b.GoodKey {
			return a.GoodKey
		}
		return a.Gap < b.Gap
	})
	// the same song is often in several folders: keep the best one
	seen := map[string]bool{}
	out := all[:0]
	for _, m := range all {
		if s := song(m.Track); !seen[s] {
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

// BpmCrates groups the tracks by ranges of 5 BPM.
func (x *Index) BpmCrates() []serato.Folder {
	return x.group(bpmCrate, func(t *Track) (string, bool) {
		low := int(t.BPM) / 5 * 5
		return fmt.Sprintf("%03d-%03d", low, low+4), t.BPM > 0
	})
}

// AnalyzeCrates groups the MP3 without BPM by main folder.
func (x *Index) AnalyzeCrates() []serato.Folder {
	return x.group(analyzeCrate, func(t *Track) (string, bool) { return t.top, t.Read && t.BPM == 0 })
}

// group returns a main crate with all the chosen tracks, then its subcrates.
func (x *Index) group(name string, in func(*Track) (string, bool)) []serato.Folder {
	subs := map[string][]string{}
	var all []string
	for _, t := range x.Tracks {
		sub, ok := in(t)
		if !ok {
			continue
		}
		all = append(all, t.Path)
		if sub != "" {
			subs[sub] = append(subs[sub], t.Path)
		}
	}
	names := make([]string, 0, len(subs))
	for s := range subs {
		names = append(names, s)
	}
	sort.Strings(names)
	out := []serato.Folder{{Crate: name, Tracks: all}}
	for _, s := range names {
		out = append(out, serato.Folder{Crate: name + "%%" + s, Tracks: subs[s]})
	}
	return out
}

// MatchSteps saves a selection under the "Matches" crate, which keeps the
// earlier ones.
func MatchSteps(t *Track, paths []string, target string) ([]serato.Step, error) {
	paths = append([]string{t.Path}, paths...)
	name := t.Title
	if t.Artist != "" {
		name = t.Artist + " - " + t.Title
	}
	main, err := serato.Plan([]serato.Folder{{Crate: matchCrate, Tracks: paths}}, target, true)
	if err != nil {
		return nil, err
	}
	sub := serato.Folder{Crate: matchCrate + "%%" + serato.CrateName(name), Tracks: paths}
	s := serato.Step{Crate: sub.Crate, Action: serato.Create, Added: len(paths), Total: len(paths),
		File: filepath.Join(target, sub.Crate+".crate"), Data: serato.AppendTracks(serato.NewCrate(), paths)}
	if _, err := os.Stat(s.File); err == nil {
		s.Action = serato.Complete
	}
	return append(main, s), nil
}
