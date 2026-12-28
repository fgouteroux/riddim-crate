package music

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"riddim-crate/internal/serato"
)

// Alike is a saved set that has many tracks of another one.
type Alike struct {
	Name  string `json:"name"`
	Same  int    `json:"same"`  // tracks of the other set that are in this one
	Total int    `json:"total"` // tracks of this one
}

const mostAlike = 3

// AlikeSets finds the sets saved in SetCrate that have at least half of these
// tracks, the closest first. Another file of the same song counts too. A crate
// that cannot be read is left out.
func (x *Index) AlikeSets(set []*Track, target string) []Alike {
	files, songs := map[string]int{}, map[string]int{} // place in the set
	for i, t := range set {
		files[serato.PathKey(t.Path)] = i
		if t.Artist != "" {
			songs[SameSong(t)] = i
		}
	}
	out := []Alike{}
	entries, _ := os.ReadDir(target) // the folder may not be there yet
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".crate")
		if !ok {
			continue
		}
		if name, ok = strings.CutPrefix(name, SetCrate+"%%"); !ok {
			continue
		}
		data, err := os.ReadFile(filepath.Join(target, e.Name()))
		if err != nil {
			continue
		}
		paths, err := serato.CratePaths(data)
		if err != nil {
			continue
		}
		same := map[int]bool{}
		for _, p := range paths {
			i, ok := files[serato.PathKey(p)]
			if t := x.ByPath[p]; !ok && t != nil && t.Artist != "" {
				i, ok = songs[SameSong(t)]
			}
			if ok {
				same[i] = true
			}
		}
		if len(same) > 1 && 2*len(same) >= len(set) {
			out = append(out, Alike{strings.ReplaceAll(name, "%%", " > "), len(same), len(paths)})
		}
	}
	slices.SortStableFunc(out, func(a, b Alike) int { return cmp.Or(b.Same-a.Same, a.Total-b.Total, strings.Compare(a.Name, b.Name)) })
	return out[:min(len(out), mostAlike)]
}
