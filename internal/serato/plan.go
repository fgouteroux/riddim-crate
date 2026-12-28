package serato

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"riddim-crate/internal/disk"
)

var audioExt = map[string]bool{
	".mp3": true, ".wav": true, ".flac": true, ".m4a": true,
	".aac": true, ".aif": true, ".aiff": true, ".ogg": true,
}

func IsAudio(name string) bool {
	// the "._title.mp3" files left behind by Macs are not tracks
	return !strings.HasPrefix(name, "._") && audioExt[strings.ToLower(filepath.Ext(name))]
}

// Folder is a music folder, with the tracks of all its subfolders.
type Folder struct {
	Crate  string   // crate name: "Parent%%Child"
	Tracks []string // paths from the drive root, with /
	place  string   // where the crate is in Serato, if known
}

// lstat can be replaced by the tests.
var lstat = os.Lstat

// Scan walks root and returns one folder per directory, the main one first.
func Scan(root, name string) ([]Folder, error) {
	byDir := map[string]*Folder{}
	var dirs []string
	drive := disk.Of(root)

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != root && disk.CannotOpen(err) {
				return fmt.Errorf("macOS cannot open this folder because of the way its accents are written: rename it on Windows. %s", path)
			}
			return err
		}
		if d.IsDir() {
			if d.Name() == "_Serato_" || disk.Extra(d.Name()) {
				return fs.SkipDir
			}
			crate := disk.Composed(name)
			if path != root {
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				crate += "%%" + strings.ReplaceAll(disk.Composed(rel), string(filepath.Separator), "%%")
			}
			byDir[path] = &Folder{Crate: crate}
			dirs = append(dirs, path)
			return nil
		}
		if !d.Type().IsRegular() || !IsAudio(d.Name()) {
			return nil
		}
		track := disk.Track(drive, path)
		if name := d.Name(); name != disk.Composed(name) {
			if _, err := lstat(path); disk.CannotOpen(err) {
				// Serato will only find it on Windows, under the name that it has there
				track = strings.TrimSuffix(track, disk.Composed(name)) + name
			}
		}
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			byDir[dir].Tracks = append(byDir[dir].Tracks, track)
			if dir == root {
				return nil
			}
		}
	})
	if err != nil {
		return nil, err
	}

	out := make([]Folder, 0, len(dirs))
	for _, dir := range dirs {
		f := byDir[dir]
		sort.Slice(f.Tracks, func(i, j int) bool {
			return strings.ToLower(f.Tracks[i]) < strings.ToLower(f.Tracks[j])
		})
		out = append(out, *f)
	}
	return out, nil
}

type action int

const (
	Create action = iota
	Complete
	Unchanged // exists with nothing to add, or no -update
	Empty
	Unreadable
)

func (a action) String() string {
	return [...]string{"new", "update", "unchanged", "empty", "unreadable"}[a]
}

// Step is what must be done for one crate.
type Step struct {
	Action  action
	Crate   string // name that follows the folders
	Place   string // name in Serato, different if the crate was moved there
	File    string
	Added   int
	Changed int    // tracks removed or replaced
	Total   int    // tracks in the folder
	Data    []byte // content to write for create and complete
}

// Plan compares the folders with the crates in target, without writing anything.
func Plan(folders []Folder, target string, update bool) ([]Step, error) {
	var steps []Step
	for _, f := range folders {
		place := f.place
		if place == "" {
			place = f.Crate
		}
		s := Step{Crate: f.Crate, Place: place, Total: len(f.Tracks), File: filepath.Join(target, place+".crate")}
		old, err := os.ReadFile(s.File)
		switch {
		case len(f.Tracks) == 0:
			s.Action = Empty
		case errors.Is(err, fs.ErrNotExist):
			s.Action = Create
			s.Added = len(f.Tracks)
			s.Data = AppendTracks(NewCrate(), f.Tracks)
		case err != nil:
			return nil, err
		case !update:
			s.Action = Unchanged
		default:
			have, err := CratePaths(old)
			if err != nil {
				s.Action = Unreadable
				break
			}
			add := missing(f.Tracks, have)
			if len(add) == 0 {
				s.Action = Unchanged
				break
			}
			s.Action = Complete
			s.Added = len(add)
			s.Data = AppendTracks(old, add) // the old content is kept as is
		}
		steps = append(steps, s)
	}
	return steps, nil
}

// Write saves a crate through a temporary file, so that a crate is never left
// half written.
func (s Step) Write() error {
	tmp := s.File + ".tmp"
	if err := os.WriteFile(tmp, s.Data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.File); err != nil {
		os.Remove(tmp)
		return err
	}
	disk.DropMark(s.File)
	return nil
}

// ReplaceSteps writes the crates with exactly these tracks. Older subcrates
// that no longer apply are emptied, not deleted.
func ReplaceSteps(folders []Folder, target string) ([]Step, error) {
	var steps []Step
	current := map[string]bool{}
	for _, f := range folders {
		s := Step{Crate: f.Crate, Action: Create, Added: len(f.Tracks), Total: len(f.Tracks),
			File: filepath.Join(target, f.Crate+".crate"), Data: AppendTracks(NewCrate(), f.Tracks)}
		if _, err := os.Stat(s.File); err == nil {
			s.Action = Complete
		}
		current[PathKey(f.Crate+".crate")] = true
		steps = append(steps, s)
	}
	files, err := os.ReadDir(target)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	prefix := PathKey(folders[0].Crate + "%%")
	for _, d := range files {
		key := PathKey(d.Name())
		if strings.HasPrefix(key, prefix) && strings.HasSuffix(key, ".crate") && !current[key] {
			steps = append(steps, Step{Crate: strings.TrimSuffix(d.Name(), ".crate"), Action: Complete,
				File: filepath.Join(target, d.Name()), Data: NewCrate()})
		}
	}
	return steps, nil
}

// CrateName makes a text usable as a crate name, which is also a file name.
func CrateName(s string) string {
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

// CrateFolders reads all the crates of the Serato library.
func CrateFolders(target string) ([]Folder, error) {
	files, err := os.ReadDir(target)
	if err != nil {
		return nil, err
	}
	var out []Folder
	for _, d := range files {
		name, ok := crateOf(d.Name())
		if !ok {
			continue
		}
		data, err := os.ReadFile(filepath.Join(target, d.Name()))
		if err != nil {
			return nil, err
		}
		tracks, err := CratePaths(data)
		if err != nil {
			continue // an unreadable crate is left alone
		}
		out = append(out, Folder{Crate: name, Tracks: tracks})
	}
	sort.SliceStable(out, func(i, j int) bool { // "%" would come after "." and so on
		return strings.ReplaceAll(PathKey(out[i].Crate), "%%", "\x00") < strings.ReplaceAll(PathKey(out[j].Crate), "%%", "\x00")
	})
	return out, nil
}
