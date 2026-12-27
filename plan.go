package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var audioExt = map[string]bool{
	".mp3": true, ".wav": true, ".flac": true, ".m4a": true,
	".aac": true, ".aif": true, ".aiff": true, ".ogg": true,
}

func isAudio(name string) bool {
	// the "._title.mp3" files left behind by Macs are not tracks
	return !strings.HasPrefix(name, "._") && audioExt[strings.ToLower(filepath.Ext(name))]
}

// folder is a music folder, with the tracks of all its subfolders.
type folder struct {
	crate  string   // crate name: "Parent%%Child"
	tracks []string // paths from the drive root, with /
	place  string   // where the crate is in Serato, if known
}

// scan walks root and returns one folder per directory, the main one first.
func scan(root, name string) ([]folder, error) {
	byDir := map[string]*folder{}
	var dirs []string
	drive := filepath.VolumeName(root) + string(filepath.Separator)

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "_Serato_" {
				return fs.SkipDir
			}
			crate := name
			if path != root {
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				crate += "%%" + strings.ReplaceAll(rel, string(filepath.Separator), "%%")
			}
			byDir[path] = &folder{crate: crate}
			dirs = append(dirs, path)
			return nil
		}
		if !d.Type().IsRegular() || !isAudio(d.Name()) {
			return nil
		}
		track := filepath.ToSlash(strings.TrimPrefix(path, drive))
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			byDir[dir].tracks = append(byDir[dir].tracks, track)
			if dir == root {
				return nil
			}
		}
	})
	if err != nil {
		return nil, err
	}

	out := make([]folder, 0, len(dirs))
	for _, dir := range dirs {
		f := byDir[dir]
		sort.Slice(f.tracks, func(i, j int) bool {
			return strings.ToLower(f.tracks[i]) < strings.ToLower(f.tracks[j])
		})
		out = append(out, *f)
	}
	return out, nil
}

type action int

const (
	create action = iota
	complete
	unchanged // exists with nothing to add, or no -update
	empty
	unreadable
)

func (a action) String() string {
	return [...]string{"new", "update", "unchanged", "empty", "unreadable"}[a]
}

// step is what must be done for one crate.
type step struct {
	action  action
	crate   string // name that follows the folders
	place   string // name in Serato, different if the crate was moved there
	file    string
	added   int
	changed int    // tracks removed or replaced
	total   int    // tracks in the folder
	data    []byte // content to write for create and complete
}

// plan compares the folders with the crates in target, without writing anything.
func plan(folders []folder, target string, update bool) ([]step, error) {
	var steps []step
	for _, f := range folders {
		place := f.place
		if place == "" {
			place = f.crate
		}
		s := step{crate: f.crate, place: place, total: len(f.tracks), file: filepath.Join(target, place+".crate")}
		old, err := os.ReadFile(s.file)
		switch {
		case len(f.tracks) == 0:
			s.action = empty
		case errors.Is(err, fs.ErrNotExist):
			s.action = create
			s.added = len(f.tracks)
			s.data = appendTracks(newCrate(), f.tracks)
		case err != nil:
			return nil, err
		case !update:
			s.action = unchanged
		default:
			have, err := cratePaths(old)
			if err != nil {
				s.action = unreadable
				break
			}
			add := missing(f.tracks, have)
			if len(add) == 0 {
				s.action = unchanged
				break
			}
			s.action = complete
			s.added = len(add)
			s.data = appendTracks(old, add) // the old content is kept as is
		}
		steps = append(steps, s)
	}
	return steps, nil
}

// write saves a crate through a temporary file, so that a crate is never left
// half written.
func (s step) write() error {
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, s.data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.file); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
