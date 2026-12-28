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
	Prefer    []*Track // chosen before the others when they fit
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

// Usable returns the tracks that can be proposed in a set with these options.
func (x *Index) Usable(o SetOptions) []*Track {
	var out []*Track
	for _, t := range x.Tracks {
		if usable(t) && o.Folders.allow(t) && !slices.Contains(o.Without, t.Version) && t.goodWords(o.Words) && t.goodQuality(o.Quality) {
			out = append(out, t)
		}
	}
	return out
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
	b.pool = x.Usable(o)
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
// that are there, in place of the one that is there. aim is the tempo wanted.
func (b *SetBuilder) Choose(set []*Track, i int, aim float64, skip map[string]bool) *Track {
	if i == len(set) {
		return b.choose(set, nil, nil, aim, skip, "")
	}
	return b.choose(set[:i], set[i+1:], nil, aim, skip, b.song(set[i]))
}

// choose finds the best track to put between before and after. The tracks of
// later come in the set too, but not right after this place. old is the song
// that was there, if any.
func (b *SetBuilder) choose(before, after, later []*Track, aim float64, skip map[string]bool, old string) *Track {
	used, riddims := map[string]bool{old: true}, map[string]int{}
	for _, t := range slices.Concat(before, after, later) {
		used[b.song(t)] = true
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
				if slices.Contains(b.O.Prefer, t) {
					s += 6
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

// MaxWanted is how many tracks can be wanted in a set, besides the first one:
// all their orders are compared.
const MaxWanted = 8

// Build returns a set that starts with first and has the wanted tracks, in the
// order that suits them best. It is shorter than asked if nothing fits any
// more. The wanted tracks that could not be linked to the others are in missed.
func (b *SetBuilder) Build(first *Track, wanted ...*Track) (set, missed []*Track) {
	left := []*Track{}
	for _, t := range wanted {
		if t != first && !slices.Contains(left, t) {
			left = append(left, t)
		}
	}
	all := slices.Clone(left)
	for {
		order := b.order(first, left)
		set, bad := b.fill(first, order)
		if bad == nil {
			for _, t := range all {
				if !slices.Contains(order, t) {
					missed = append(missed, t)
				}
			}
			return set, missed
		}
		left = slices.DeleteFunc(left, func(t *Track) bool { return t == bad })
	}
}

// toward is like near for a tempo that is reached by small steps: half or
// double only counts if it is much closer. From 75 to 101 BPM, the way is not
// down to 50.
func toward(bpm, tempo float64) float64 {
	if n := near(bpm, tempo); math.Abs(n-tempo) < math.Abs(bpm-tempo)/2 {
		return n
	}
	return bpm
}

// between is how many tracks are needed to go from one tempo to another by
// small steps.
func (b *SetBuilder) between(from, to float64) int {
	return max(0, int(math.Ceil(math.Abs(to-from)/b.O.Gap-1e-9))-1)
}

// order finds the best order for the wanted tracks after first. If the set is
// too short for all of them, it keeps as many as possible.
func (b *SetBuilder) order(first *Track, wanted []*Track) []*Track {
	var best, now []*Track
	least := 0.0
	var try func(last *Track, tempo, cost float64, room int)
	try = func(last *Track, tempo, cost float64, room int) {
		if len(now) > len(best) || len(now) == len(best) && cost < least {
			best, least = slices.Clone(now), cost
		}
		for _, t := range wanted {
			heard := toward(t.BPM, tempo)
			need := b.between(tempo, heard) + 1
			if need > room || slices.Contains(now, t) {
				continue
			}
			c := cost + math.Abs(heard-tempo) + 2*max(0, (tempo-heard)*float64(b.O.Direction)) // not the wrong way
			if last.Key != "" && t.Key != "" && !compatible(last.Key, t.Key) {
				c++
			}
			now = append(now, t)
			try(t, heard, c, room-need)
			now = now[:len(now)-1]
		}
	}
	try(first, first.BPM, 0, b.O.Count-1)
	return best
}

// fill puts tracks between the wanted ones, which are spread over the set, and
// after the last one. bad is the first wanted track that nothing leads to.
func (b *SetBuilder) fill(first *Track, wanted []*Track) (set []*Track, bad *Track) {
	room, free := make([]int, len(wanted)+1), b.O.Count-1-len(wanted) // tracks before each wanted one, and at the end
	for i, tempo := 0, first.BPM; i < len(wanted); i++ {
		end := toward(wanted[i].BPM, tempo)
		room[i] = b.between(tempo, end)
		free -= room[i]
		tempo = end
	}
	for ; free > 0; free-- {
		room[slices.Index(room, slices.Min(room))]++
	}

	set = []*Track{first}
	tempo := first.BPM // as it is heard
	for i, to := range wanted {
		end := toward(to.BPM, tempo)
		for j := range room[i] {
			var after []*Track
			later := wanted[i:]
			if j == room[i]-1 {
				after, later = wanted[i:i+1], wanted[i+1:]
			}
			t := b.choose(set, after, later, tempo+(end-tempo)*float64(j+1)/float64(room[i]+1), nil, "")
			if t == nil {
				break
			}
			set = append(set, t)
		}
		if tempoGap(set[len(set)-1].BPM, to.BPM) > 2*b.O.Gap {
			return nil, to
		}
		set = append(set, to)
		tempo = end
	}
	change := float64(b.O.Direction) * min(0.5, 10/float64(b.O.Count)) // 10 BPM in all at most
	for i := 1; len(set) < b.O.Count; i++ {
		t := b.Choose(set, len(set), tempo+change*float64(i), nil)
		if t == nil {
			break
		}
		set = append(set, t)
	}
	return set, nil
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
