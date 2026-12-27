package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const setCrate = "Auto - Sets"

// setOptions tells how to build a set.
type setOptions struct {
	count     int      // tracks, with the first one
	direction int      // 1 to go slowly faster, -1 slower, 0 to keep the tempo
	gap       float64  // largest change of tempo between two tracks, in BPM
	juggle    int      // tracks in a row on the same riddim
	folders   ticks    // where to search; everywhere if nil
	words     string   // see goodWords
	without   []string // versions to leave out; "" is the original
	seed      uint64   // another seed gives another set
}

// Shorter files are jingles, longer ones are whole mixes.
const minSetSize, maxSetSize = 1 << 20, 25 << 20

var notASong = regexp.MustCompile(`(?i)\b(jingle|mega ?mix|mixtape|sample)\b`)

// A track with one of these words is only for those who ask for its version.
var noVoice = regexp.MustCompile(`(?i)\b(instrumentals?|inst|acc?app?ell?a|version|dub plate)\b`)

// "Intro" is a jingle, "Song (Intro Edit)" is a song.
var introWord = regexp.MustCompile(`(?i)\b(intro|outro)\b`)

var severalArtists = regexp.MustCompile(`(?i)\s*(\bfeat\b|\bft\b|\bfeaturing\b|\bwith\b|\band\b|&|,|;|/|\+| x | vs\b).*$`)

// mainArtist and sameSong are used to avoid repeats: "Song (Clean)" by "A ft. B"
// is the same song as "Song" by "A".
func mainArtist(t *track) string {
	return strings.TrimSpace(notLetters.ReplaceAllString(severalArtists.ReplaceAllString(pathKey(t.artist), ""), " "))
}

func sameSong(t *track) string {
	title := strings.TrimSpace(notLetters.ReplaceAllString(inBrackets.ReplaceAllString(pathKey(t.title), " "), " "))
	return mainArtist(t) + "\x00" + title
}

// near returns the tempo as it is heard after a track at the given tempo:
// 150 BPM after 76 counts as 75.
func near(bpm, tempo float64) float64 {
	best := bpm
	for _, b := range []float64{bpm / 2, bpm * 2} {
		if math.Abs(b-tempo) < math.Abs(best-tempo) {
			best = b
		}
	}
	return best
}

// ticks tells which folders to search. A folder that is not there follows the
// one above it.
type ticks map[string]bool

func (s ticks) has(dir string) bool {
	for ; ; dir = path.Dir(dir) {
		if on, ok := s[dir]; ok {
			return on
		}
		if dir == "." || dir == "/" {
			return false
		}
	}
}

// others is the opposite choice: the folders that are not ticked.
func (s ticks) others() ticks {
	out := ticks{".": s != nil}
	for dir, on := range s {
		out[dir] = !on
	}
	return out
}

// allow reports whether a track is in the folders to search.
func (s ticks) allow(t *track) bool { return s == nil || s.has(path.Dir(t.path)) }

// usable reports whether a track can be proposed in a set.
func usable(t *track) bool {
	return t.bpm > 0 && t.artist != "" && t.size >= minSetSize && t.size <= maxSetSize &&
		!notASong.MatchString(t.title) && !notASong.MatchString(t.artist) &&
		(t.version == instrumental || t.version == acapella || t.version == dubplate || !noVoice.MatchString(t.title+" "+t.artist)) &&
		!introWord.MatchString(inBrackets.ReplaceAllString(t.title, ""))
}

// setBuilder holds what the choice of each track needs to know.
type setBuilder struct {
	x     *index
	o     setOptions
	songs map[*track]string
	lead  map[*track]string
	pool  []*track
	check func(*track) bool // reports whether the sound is good
}

func (x *index) newSet(first *track, o setOptions) (*setBuilder, error) {
	if first.bpm == 0 {
		return nil, errors.New("this track has no BPM: analyze it in Serato, or choose another one")
	}
	b := &setBuilder{x: x, o: o, songs: map[*track]string{}, lead: map[*track]string{}}
	drive := filepath.VolumeName(x.source) + string(filepath.Separator)
	b.check = func(t *track) bool {
		if !t.checked {
			t.sound = checkSound(drive+filepath.FromSlash(t.path), t.size)
			t.checked = true
		}
		return t.sound.kind == ""
	}
	for _, t := range x.tracks {
		if usable(t) && o.folders.allow(t) && !slices.Contains(o.without, t.version) && t.goodWords(o.words) {
			b.pool = append(b.pool, t)
		}
	}
	if len(b.pool) == 0 {
		return nil, errors.New("there is no track to propose with these folders, versions and lyrics")
	}
	return b, nil
}

func (b *setBuilder) song(t *track) string {
	s, ok := b.songs[t]
	if !ok {
		s = sameSong(t)
		b.songs[t], b.lead[t] = s, mainArtist(t)
	}
	return s
}

func (b *setBuilder) artist(t *track) string { b.song(t); return b.lead[t] }

// link scores the passage from one track to another; higher is better.
func link(from, to *track) float64 {
	s := -math.Abs(near(to.bpm, from.bpm) - from.bpm)
	switch {
	case compatible(from.key, to.key):
		s += 3
	case from.key != "" && to.key != "":
		s -= 2
	}
	return s
}

// choose finds the best track to put at position i of set, between the tracks
// that are there. aim is the tempo wanted.
func (b *setBuilder) choose(set []*track, i int, aim float64, skip map[string]bool) *track {
	before, after := set[:i], set[i:]
	if len(after) > 0 {
		after = after[1:] // the track to replace
	}
	used := map[string]bool{}
	for _, t := range set {
		used[b.song(t)] = true
	}
	riddims := map[string]int{}
	for _, t := range append(append([]*track{}, before...), after...) {
		riddims[t.riddim]++
	}
	run := func(riddim string) int { // tracks around i on this riddim
		n := 0
		for j := len(before) - 1; j >= 0 && before[j].riddim == riddim; j-- {
			n++
		}
		for j := 0; j < len(after) && after[j].riddim == riddim; j++ {
			n++
		}
		return n
	}
	artists := map[string]bool{}
	for _, t := range before[max(0, len(before)-4):] {
		artists[b.artist(t)] = true
	}
	for _, t := range after[:min(4, len(after))] {
		artists[b.artist(t)] = true
	}

	for _, gap := range []float64{b.o.gap, 2 * b.o.gap} {
		tried := map[*track]bool{}
		for range 50 {
			var best *track
			top := math.Inf(-1)
			for _, t := range b.pool {
				if tried[t] {
					continue
				}
				s := 0.0
				if len(before) > 0 {
					p := before[len(before)-1]
					if tempoGap(p.bpm, t.bpm) > gap {
						continue
					}
					s += link(p, t)
				}
				if len(after) > 0 {
					if tempoGap(t.bpm, after[0].bpm) > gap {
						continue
					}
					s += link(t, after[0])
				}
				if used[b.song(t)] || skip[t.path] {
					continue
				}
				off := math.Abs(near(t.bpm, aim) - aim)
				s -= off + 3*max(0, off-2) // small steps must not add up
				if t.riddim != "" {
					if n := run(t.riddim); n >= b.o.juggle {
						continue
					} else if n > 0 {
						s += 5
					} else if riddims[t.riddim] > 0 {
						s -= 6 // do not come back to it later
					}
				}
				if artists[b.artist(t)] {
					s -= 6
				}
				if t.cueCount > 0 {
					s += 0.5
				}
				s += variety(b.o.seed, t.path) * 2.5
				if s > top {
					best, top = t, s
				}
			}
			if best == nil {
				break
			}
			if b.check(best) {
				return best
			}
			tried[best] = true
		}
	}
	return nil
}

// variety is a number from 0 to 1 that depends on the seed and the track.
func variety(seed uint64, path string) float64 {
	h := seed*0x9e3779b97f4a7c15 + 14695981039346656037
	for i := 0; i < len(path); i++ {
		h = (h ^ uint64(path[i])) * 1099511628211
	}
	h ^= h >> 32
	return float64(h&0xffff) / 0xffff
}

// build returns a set that starts with first. It is shorter than asked if
// nothing fits any more.
func (b *setBuilder) build(first *track) []*track {
	set := []*track{first}
	change := float64(b.o.direction) * min(0.5, 10/float64(b.o.count)) // 10 BPM in all at most
	for len(set) < b.o.count {
		aim := first.bpm + change*float64(len(set))
		t := b.choose(set, len(set), aim, nil)
		if t == nil {
			break
		}
		set = append(set, t)
	}
	return set
}

// setSteps saves a set under a new name, in its order.
func setSteps(name string, paths []string, target string) ([]step, error) {
	name = crateName(name)
	sub := setCrate + "%%" + name
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(target, sub+".crate")); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return nil, err
		}
		sub = fmt.Sprintf("%s%%%%%s (%d)", setCrate, name, i)
	}
	return plan([]folder{{crate: setCrate, tracks: paths}, {crate: sub, tracks: paths}}, target, true)
}
