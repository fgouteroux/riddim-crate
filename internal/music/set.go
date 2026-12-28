package music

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

	"riddim-crate/internal/serato"
)

const SetCrate = "Auto - Sets"

// SetOptions tells how to build a set.
type SetOptions struct {
	Count     int      // tracks, with the first one
	Direction int      // 1 to go slowly faster, -1 slower, 0 to keep the tempo
	Gap       float64  // largest change of tempo between two tracks, in BPM
	Juggle    int      // tracks in a row on the same riddim
	Folders   Ticks    // where to search; everywhere if nil
	Words     string   // see goodWords
	Without   []string // versions to leave out; "" is the original
	Quality   int      // see goodQuality
	Seed      uint64   // another seed gives another set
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
func mainArtist(t *Track) string {
	return strings.TrimSpace(notLetters.ReplaceAllString(severalArtists.ReplaceAllString(serato.PathKey(t.Artist), ""), " "))
}

func SameSong(t *Track) string {
	title := strings.TrimSpace(notLetters.ReplaceAllString(inBrackets.ReplaceAllString(serato.PathKey(t.Title), " "), " "))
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

// Ticks tells which folders to search. A folder that is not there follows the
// one above it.
type Ticks map[string]bool

func (s Ticks) Has(dir string) bool {
	for ; ; dir = path.Dir(dir) {
		if on, ok := s[dir]; ok {
			return on
		}
		if dir == "." || dir == "/" {
			return false
		}
	}
}

// Others is the opposite choice: the folders that are not ticked.
func (s Ticks) Others() Ticks {
	out := Ticks{".": s != nil}
	for dir, on := range s {
		out[dir] = !on
	}
	return out
}

// allow reports whether a track is in the folders to search.
func (s Ticks) allow(t *Track) bool { return s == nil || s.Has(path.Dir(t.Path)) }

// usable reports whether a track can be proposed in a set.
func usable(t *Track) bool {
	return t.BPM > 0 && t.Artist != "" && t.Size >= minSetSize && t.Size <= maxSetSize &&
		!notASong.MatchString(t.Title) && !notASong.MatchString(t.Artist) &&
		(t.Version == Instrumental || t.Version == acapella || t.Version == dubplate || !noVoice.MatchString(t.Title+" "+t.Artist)) &&
		!introWord.MatchString(inBrackets.ReplaceAllString(t.Title, ""))
}

// SetBuilder holds what the choice of each track needs to know.
type SetBuilder struct {
	X     *Index
	O     SetOptions
	songs map[*Track]string
	lead  map[*Track]string
	pool  []*Track
	check func(*Track) bool // reports whether the sound is good
}

func (x *Index) NewSet(first *Track, o SetOptions) (*SetBuilder, error) {
	if first.BPM == 0 {
		return nil, errors.New("this track has no BPM: analyze it in Serato, or choose another one")
	}
	b := &SetBuilder{X: x, O: o, songs: map[*Track]string{}, lead: map[*Track]string{}}
	drive := filepath.VolumeName(x.Source) + string(filepath.Separator)
	b.check = func(t *Track) bool {
		if !t.Checked {
			t.Sound = checkSound(drive+filepath.FromSlash(t.Path), t.Size)
			t.Checked = true
		}
		return t.Sound.Kind == ""
	}
	for _, t := range x.Tracks {
		if usable(t) && o.Folders.allow(t) && !slices.Contains(o.Without, t.Version) && t.goodWords(o.Words) && t.goodQuality(o.Quality) {
			b.pool = append(b.pool, t)
		}
	}
	if len(b.pool) == 0 {
		return nil, errors.New("there is no track to propose with these folders, versions, lyrics and quality")
	}
	return b, nil
}

func (b *SetBuilder) song(t *Track) string {
	s, ok := b.songs[t]
	if !ok {
		s = SameSong(t)
		b.songs[t], b.lead[t] = s, mainArtist(t)
	}
	return s
}

func (b *SetBuilder) artist(t *Track) string { b.song(t); return b.lead[t] }

// link scores the passage from one track to another; higher is better.
func link(from, to *Track) float64 {
	s := -math.Abs(near(to.BPM, from.BPM) - from.BPM)
	switch {
	case compatible(from.Key, to.Key):
		s += 3
	case from.Key != "" && to.Key != "":
		s -= 2
	}
	return s
}

// Choose finds the best track to put at position i of set, between the tracks
// that are there. aim is the tempo wanted.
func (b *SetBuilder) Choose(set []*Track, i int, aim float64, skip map[string]bool) *Track {
	before, after := set[:i], set[i:]
	if len(after) > 0 {
		after = after[1:] // the track to replace
	}
	used := map[string]bool{}
	for _, t := range set {
		used[b.song(t)] = true
	}
	riddims := map[string]int{}
	for _, t := range append(append([]*Track{}, before...), after...) {
		riddims[t.Riddim]++
	}
	run := func(riddim string) int { // tracks around i on this riddim
		n := 0
		for j := len(before) - 1; j >= 0 && before[j].Riddim == riddim; j-- {
			n++
		}
		for j := 0; j < len(after) && after[j].Riddim == riddim; j++ {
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

	for _, gap := range []float64{b.O.Gap, 2 * b.O.Gap} {
		tried := map[*Track]bool{}
		for range 50 {
			var best *Track
			top := math.Inf(-1)
			for _, t := range b.pool {
				if tried[t] {
					continue
				}
				s := 0.0
				if len(before) > 0 {
					p := before[len(before)-1]
					if tempoGap(p.BPM, t.BPM) > gap {
						continue
					}
					s += link(p, t)
				}
				if len(after) > 0 {
					if tempoGap(t.BPM, after[0].BPM) > gap {
						continue
					}
					s += link(t, after[0])
				}
				if used[b.song(t)] || skip[t.Path] {
					continue
				}
				off := math.Abs(near(t.BPM, aim) - aim)
				s -= off + 3*max(0, off-2) // small steps must not add up
				if t.Riddim != "" {
					if n := run(t.Riddim); n >= b.O.Juggle {
						continue
					} else if n > 0 {
						s += 5
					} else if riddims[t.Riddim] > 0 {
						s -= 6 // do not come back to it later
					}
				}
				if artists[b.artist(t)] {
					s -= 6
				}
				if t.CueCount > 0 {
					s += 0.5
				}
				s += variety(b.O.Seed, t.Path) * 2.5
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

// Build returns a set that starts with first. It is shorter than asked if
// nothing fits any more.
func (b *SetBuilder) Build(first *Track) []*Track {
	set := []*Track{first}
	change := float64(b.O.Direction) * min(0.5, 10/float64(b.O.Count)) // 10 BPM in all at most
	for len(set) < b.O.Count {
		aim := first.BPM + change*float64(len(set))
		t := b.Choose(set, len(set), aim, nil)
		if t == nil {
			break
		}
		set = append(set, t)
	}
	return set
}

// SetSteps saves a set under a new name, in its order.
func SetSteps(name string, paths []string, target string) ([]serato.Step, error) {
	name = serato.CrateName(name)
	sub := SetCrate + "%%" + name
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(target, sub+".crate")); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return nil, err
		}
		sub = fmt.Sprintf("%s%%%%%s (%d)", SetCrate, name, i)
	}
	return serato.Plan([]serato.Folder{{Crate: SetCrate, Tracks: paths}, {Crate: sub, Tracks: paths}}, target, true)
}
