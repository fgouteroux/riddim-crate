package serato

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Locate finds the crates that were moved or renamed in Serato, and sets the
// place of their folders. When a crate is moved, Serato only renames its file:
// the crate is recognized by its tracks. New subfolders follow the crate above.
func Locate(folders []Folder, target string) error {
	files, err := os.ReadDir(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	exists := map[string]string{} // comparison key -> crate name
	for _, f := range files {
		if name, ok := strings.CutSuffix(f.Name(), ".crate"); ok {
			exists[PathKey(name)] = name
		}
	}

	expected := map[string]bool{}
	var missing []int
	for i, f := range folders {
		key := PathKey(f.Crate)
		expected[key] = true
		if _, ok := exists[key]; !ok && len(f.Tracks) > 0 {
			missing = append(missing, i)
		}
	}
	if len(missing) > 0 {
		var others []string // crates that stand where no folder expects them
		for key, name := range exists {
			if !expected[key] && !strings.HasPrefix(key, "auto - ") {
				others = append(others, name)
			}
		}
		sort.Strings(others)
		if err := recognize(folders, missing, others, target); err != nil {
			return err
		}
	}

	// folders come after the one that contains them
	place := map[string]string{}
	for i := range folders {
		f := &folders[i]
		if f.place == "" {
			f.place = f.Crate
			if _, ok := exists[PathKey(f.Crate)]; !ok {
				if cut := strings.LastIndex(f.Crate, "%%"); cut >= 0 {
					if above, ok := place[f.Crate[:cut]]; ok {
						f.place = above + f.Crate[cut:]
					}
				}
			}
		}
		place[f.Crate] = f.place
	}
	return nil
}

// A crate is recognized if nearly all its tracks are in the folder. When its
// name changed, it must also hold most of the tracks of the folder, so that a
// personal selection is not mistaken for it.
const (
	sameNameInCrate, sameNameInFolder = 0.8, 0.3
	renamedInCrate, renamedInFolder   = 0.95, 0.8
)

func recognize(folders []Folder, missing []int, others []string, target string) error {
	holders := map[string][]int{} // track -> missing folders that contain it
	for _, i := range missing {
		for _, t := range folders[i].Tracks {
			key := PathKey(t)
			holders[key] = append(holders[key], i)
		}
	}
	type pair struct {
		folder  int
		crate   string
		common  int     // names in common, from the end
		overlap float64 // tracks in common, out of all the tracks of both
	}
	var pairs, weak []pair // weak ones need a subcrate to confirm them
	for _, name := range others {
		data, err := os.ReadFile(filepath.Join(target, name+".crate"))
		if err != nil {
			return err
		}
		paths, err := CratePaths(data)
		if err != nil || len(paths) == 0 {
			continue // an unreadable crate is left alone
		}
		seen := map[string]bool{}
		shared := map[int]int{}
		for _, p := range paths {
			if key := PathKey(p); !seen[key] {
				seen[key] = true
				for _, i := range holders[key] {
					shared[i]++
				}
			}
		}
		for i, n := range shared {
			inCrate := float64(n) / float64(len(seen))
			inFolder := float64(n) / float64(len(folders[i].Tracks))
			common := commonNames(name, folders[i].Crate)
			p := pair{i, name, common, float64(n) / float64(len(seen)+len(folders[i].Tracks)-n)}
			if common > 0 && inCrate >= sameNameInCrate && inFolder >= sameNameInFolder ||
				inCrate >= renamedInCrate && inFolder >= renamedInFolder {
				pairs = append(pairs, p)
			} else if inCrate >= renamedInCrate && inFolder >= sameNameInFolder {
				weak = append(weak, p)
			}
		}
	}
	// the surest first: same names, then most tracks in common
	better := func(a, b pair) bool {
		if a.common != b.common {
			return a.common > b.common
		}
		return a.overlap > b.overlap
	}
	sort.Slice(pairs, func(i, j int) bool {
		a, b := pairs[i], pairs[j]
		if better(a, b) || better(b, a) {
			return better(a, b)
		}
		if a.folder != b.folder {
			return a.folder < b.folder
		}
		return a.crate < b.crate
	})
	used := map[string]bool{}
	for i, p := range pairs {
		if folders[p.folder].place != "" || used[p.crate] {
			continue
		}
		// a renamed crate that suits several folders equally is not guessed
		if p.common == 0 {
			doubt := false
			for _, q := range pairs[i+1:] {
				if better(p, q) {
					break
				}
				doubt = doubt || q.crate == p.crate && folders[q.folder].place == "" || q.folder == p.folder && !used[q.crate]
			}
			if doubt {
				used[p.crate] = true
				continue
			}
		}
		folders[p.folder].place = p.crate
		used[p.crate] = true
	}

	// a renamed crate whose folder grew a lot is recognized by its subcrates;
	// the deepest first, as each one can confirm the crate above it
	sort.Slice(weak, func(i, j int) bool {
		a, b := weak[i], weak[j]
		if x, y := strings.Count(a.crate, "%%"), strings.Count(b.crate, "%%"); x != y {
			return x > y
		}
		if a.overlap != b.overlap {
			return a.overlap > b.overlap
		}
		return a.crate < b.crate
	})
	for _, p := range weak {
		if folders[p.folder].place != "" || used[p.crate] {
			continue
		}
		for _, f := range folders {
			child, ok := strings.CutPrefix(f.Crate, folders[p.folder].Crate+"%%")
			if ok && f.place != "" && !strings.Contains(child, "%%") && PathKey(f.place) == PathKey(p.crate+"%%"+child) {
				folders[p.folder].place = p.crate
				used[p.crate] = true
				break
			}
		}
	}
	return nil
}

// commonNames counts the names two crates share, from the last one up.
func commonNames(a, b string) int {
	x, y := strings.Split(PathKey(a), "%%"), strings.Split(PathKey(b), "%%")
	n := 0
	for n < len(x) && n < len(y) && x[len(x)-1-n] == y[len(y)-1-n] {
		n++
	}
	return n
}
