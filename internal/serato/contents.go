package serato

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
)

// What became of a crate, or of a track, since a backup.
const (
	Same      = "same"
	Reordered = "order"      // same tracks, in another order
	Changed   = "changed"    // other tracks
	Gone      = "gone"       // only in the backup
	Added     = "added"      // only in the present library
	Unknown   = "unreadable" // one of the two files cannot be read
)

// SavedCrate is a crate of a backup, or one created since.
type SavedCrate struct {
	Name  string `json:"name"`
	Total int    `json:"total"` // tracks in the backup, or now if it was added
	State string `json:"state"` // "" if there is nothing to compare with
	Gone  int    `json:"gone"`  // tracks only in the backup
	Added int    `json:"added"` // tracks only in the present crate
}

// SavedTrack is a track of a crate, before or now.
type SavedTrack struct {
	Path  string `json:"path"`
	State string `json:"state"` // Same, Gone or Added; "" as above
}

// present returns the folder of the crates in use, or "" if the drive of the
// backup is not connected.
func (b Saved) present() string {
	dir := filepath.Join(b.Serato, "Subcrates")
	if info, err := os.Stat(b.Serato); err != nil || !info.IsDir() {
		return ""
	}
	if b.serial != 0 {
		if serial, err := volumeSerial(b.Serato); err != nil || serial != b.serial {
			return ""
		}
	}
	return dir
}

// crateFiles returns the files of the crates of a folder, by comparison key.
func crateFiles(dir string) (map[string]string, error) {
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := map[string]string{}
	for _, f := range files {
		if name, ok := strings.CutSuffix(f.Name(), ".crate"); ok && f.Type().IsRegular() {
			out[PathKey(name)] = filepath.Join(dir, f.Name())
		}
	}
	return out, nil
}

func crateName(file string) string { return strings.TrimSuffix(filepath.Base(file), ".crate") }

// Contents lists the crates of a backup, and those created since, by name. It
// also reports whether they could be compared with the present library. Nothing
// is written.
func (b Saved) Contents() ([]SavedCrate, bool, error) {
	then, err := crateFiles(filepath.Join(b.Dir, "Subcrates"))
	if err != nil {
		return nil, false, err
	}
	now, dir := map[string]string{}, b.present()
	if dir != "" {
		if now, err = crateFiles(dir); err != nil {
			return nil, false, err
		}
	}
	type pair struct{ then, now string } // files; one of them can be missing
	var pairs []pair
	for key, file := range then {
		pairs = append(pairs, pair{file, now[key]})
	}
	for key, file := range now {
		if _, ok := then[key]; !ok {
			pairs = append(pairs, pair{"", file})
		}
	}
	// there can be thousands of files, and opening them is slow
	out, errs := make([]SavedCrate, len(pairs)), make([]error, len(pairs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(8, runtime.NumCPU()) {
		wg.Go(func() {
			for i := range jobs {
				out[i], errs[i] = compareCrate(pairs[i].then, pairs[i].now, dir != "")
			}
		})
	}
	for i := range pairs {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, false, err
	}
	sort.Slice(out, func(i, j int) bool { return PathKey(out[i].Name) < PathKey(out[j].Name) })
	return out, dir != "", nil
}

// compareCrate tells what became of a crate, from its file in the backup and
// the present one. One of them is "" if it does not exist.
func compareCrate(then, now string, compared bool) (SavedCrate, error) {
	read := func(file string) (data []byte, tracks []string, bad, err error) {
		if file == "" {
			return nil, nil, nil, nil
		}
		if data, err = os.ReadFile(file); err != nil {
			return nil, nil, nil, err
		}
		tracks, bad = CratePaths(data)
		return data, tracks, bad, nil
	}
	c := SavedCrate{Name: crateName(then)}
	old, before, bad, err := read(then)
	if err != nil {
		return c, err
	}
	data, today, badNow, err := read(now)
	if err != nil {
		return c, err
	}
	c.Total = len(before)
	switch {
	case then == "":
		c.Name, c.Total, c.State = crateName(now), len(today), Added
	case !compared || now == "":
		if compared {
			c.State = Gone
		}
	case bytes.Equal(old, data):
		c.State = Same
	default:
		c.Gone, c.Added = len(missing(before, today)), len(missing(today, before))
		switch {
		case c.Gone+c.Added > 0:
			c.State = Changed
		case slices.EqualFunc(before, today, func(a, b string) bool { return PathKey(a) == PathKey(b) }):
			c.State = Same
		default:
			c.State = Reordered
		}
	}
	if bad != nil || badNow != nil {
		c.State, c.Total, c.Gone, c.Added = Unknown, 0, 0, 0
	}
	return c, nil
}

// Tracks lists the tracks of a crate in the backup, then those added since.
func (b Saved) Tracks(crate string) ([]SavedTrack, error) {
	key, dir := PathKey(crate), b.present()
	read := func(dir string) ([]string, bool, error) {
		files, err := crateFiles(dir)
		if err != nil {
			return nil, false, err
		}
		file, ok := files[key] // only a crate of the folder can be read
		if !ok {
			return nil, false, nil
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, false, err
		}
		paths, err := CratePaths(data)
		return paths, true, err
	}
	then, saved, err := read(filepath.Join(b.Dir, "Subcrates"))
	if err != nil {
		return nil, err
	}
	var now []string
	there := false
	if dir != "" {
		if now, there, err = read(dir); err != nil {
			return nil, err
		}
	}
	if !saved && !there {
		return nil, errors.New("crate not found")
	}
	gone := map[string]bool{}
	for _, p := range missing(then, now) {
		gone[p] = true
	}
	out := []SavedTrack{}
	for _, p := range then {
		t := SavedTrack{Path: p}
		if gone[p] && dir != "" {
			t.State = Gone
		} else if dir != "" {
			t.State = Same
		}
		out = append(out, t)
	}
	for _, p := range missing(now, then) {
		out = append(out, SavedTrack{p, Added})
	}
	return out, nil
}
