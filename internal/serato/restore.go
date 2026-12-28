package serato

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"riddim-crate/internal/disk"
)

// manifest is written last in a backup: it tells where the files came from.
type manifest struct {
	Serato string `json:"serato"` // _Serato_ folder
	Volume uint32 `json:"volume"` // serial number of its drive

	Others []savedDrive `json:"others,omitempty"` // the other drives
}

type savedDrive struct {
	Serato string `json:"serato"`
	Volume uint32 `json:"volume"`
	Folder string `json:"folder"` // in the backup
}

// part is what a backup holds for one drive.
type part struct {
	Serato string // _Serato_ folder
	serial uint32 // of its drive; 0 if unknown
	dir    string // folder of the backup that holds it
}

const manifestName = "serato-backup.json"

func (l Library) writeManifest(dir string, others []part) error {
	serial, err := volumeSerial(l.Serato)
	if err != nil {
		return err
	}
	m := manifest{Serato: l.Serato, Volume: serial}
	for _, o := range others {
		if serial, err = volumeSerial(o.Serato); err != nil {
			return err
		}
		m.Others = append(m.Others, savedDrive{o.Serato, serial, o.dir})
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, manifestName), data, 0o644)
}

// Saved is a backup that can be restored.
type Saved struct {
	Name   string    `json:"name"`
	Time   time.Time `json:"time"`
	Crates int       `json:"crates"`
	Serato string    `json:"serato"` // where it would be restored
	Dir    string    `json:"dir"`
	serial uint32    // 0 if unknown
	others []part    // the other drives
}

// parts returns what the backup holds, drive by drive.
func (b Saved) parts() []part {
	return append([]part{{b.Serato, b.serial, b.Dir}}, b.others...)
}

// isSerato tells whether a path of a manifest can be written to.
func isSerato(dir string) bool { return filepath.IsAbs(dir) && filepath.Base(dir) == "_Serato_" }

// names of the backups, including those of the first version of the program
var backupNames = []string{"serato-backup-2006-01-02-150405", "Sauvegarde Serato 2006-01-02 150405"}

func backupTime(name string) (time.Time, bool) {
	for _, layout := range backupNames {
		if t, err := time.ParseInLocation(layout, name, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// SavedBackups lists the complete backups, the latest first. l is the library
// of this computer: old backups without a manifest come from it.
func (l Library) SavedBackups() ([]Saved, error) {
	out, err := l.backupsIn(l.Backups)
	if l.Music != "" && PathKey(l.Music) != PathKey(l.Backups) {
		// the backups made before another folder was chosen; the drive of that
		// folder may be missing
		former, errMusic := l.backupsIn(l.Music)
		out, err = append(out, former...), errMusic
	}
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out, nil
}

func (l Library) backupsIn(folder string) ([]Saved, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	out := []Saved{}
	for _, e := range entries {
		when, ok := backupTime(e.Name())
		if !ok || !e.IsDir() {
			continue
		}
		b := Saved{Name: e.Name(), Time: when, Serato: l.Serato, Dir: filepath.Join(folder, e.Name())}
		// an interrupted backup lacks the database, which is copied last
		if info, err := os.Stat(filepath.Join(b.Dir, filepath.Base(l.Database), "master.sqlite")); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if _, err := os.Stat(filepath.Join(b.Dir, "Subcrates")); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(b.Dir, manifestName))
		if err == nil {
			var m manifest
			if json.Unmarshal(data, &m) != nil || !isSerato(m.Serato) || slices.ContainsFunc(m.Others, func(o savedDrive) bool {
				return !isSerato(o.Serato) || !filepath.IsLocal(o.Folder) || filepath.Base(o.Folder) != o.Folder
			}) {
				continue
			}
			b.Serato, b.serial = m.Serato, m.Volume
			for _, o := range m.Others {
				b.others = append(b.others, part{o.Serato, o.Volume, filepath.Join(b.Dir, o.Folder)})
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		names := map[string]bool{} // a crate can have tracks on several drives
		for _, p := range b.parts() {
			files, err := crateFiles(filepath.Join(p.dir, "Subcrates"))
			if err != nil {
				return nil, err
			}
			for name := range files {
				names[name] = true
			}
		}
		b.Crates = len(names)
		out = append(out, b)
	}
	return out, nil
}

// swap replaces dst by src. If src is empty, dst is only removed.
type swap struct{ src, dst string }

const (
	newSuffix = ".restore-new"
	oldSuffix = ".restore-old"
)

// Restore puts a backup back in place. The present state is backed up first;
// the returned folder is that backup. Serato must be closed.
func (l Library) Restore(b Saved) (string, error) {
	l.Serato = b.Serato
	var folders []string // whatever is replaced is backed up first
	for _, p := range b.parts() {
		if info, err := os.Stat(p.Serato); err != nil || !info.IsDir() {
			return "", fmt.Errorf("%s not found: connect the drive of this backup", p.Serato)
		}
		if p.serial != 0 {
			serial, err := volumeSerial(p.Serato)
			if err != nil {
				return "", err
			}
			if serial != p.serial {
				return "", fmt.Errorf("the drive %s is not the one of this backup", disk.Of(p.Serato))
			}
		}
		folders = append(folders, p.Serato)
	}
	if l.Folders != nil {
		folders = append(folders, l.Folders()...)
	}
	l.Folders = func() []string { return folders }
	swaps, err := l.swaps(b)
	if err != nil {
		return "", err
	}
	safety, err := l.Backup()
	if err != nil {
		return "", fmt.Errorf("the present state could not be saved, nothing was changed: %w", err)
	}
	if err := applySwaps(swaps); err != nil {
		return safety, err
	}
	return safety, nil
}

// swaps lists what to replace. Items missing from the backup are left alone,
// except next to a database: a leftover journal would damage it.
func (l Library) swaps(b Saved) ([]swap, error) {
	var out []swap
	for _, p := range b.parts() {
		for _, name := range seratoItems {
			src := filepath.Join(p.dir, name)
			if _, err := os.Stat(src); err == nil {
				out = append(out, swap{src, filepath.Join(p.Serato, name)})
			} else if !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
		src := filepath.Join(p.dir, savedDriveDatabase)
		if _, err := os.Stat(src); err == nil {
			files, err := databaseSwaps(src, filepath.Join(p.Serato, driveDatabase))
			if err != nil {
				return nil, err
			}
			out = append(out, files...)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	files, err := databaseSwaps(filepath.Join(b.Dir, filepath.Base(l.Database)), l.Database)
	return append(out, files...), err
}

// databaseSwaps replaces only the files: the subfolder holds the backups made by
// Serato itself.
func databaseSwaps(from, to string) ([]swap, error) {
	present, err := os.ReadDir(to)
	if errors.Is(err, fs.ErrNotExist) {
		return []swap{{from, to}}, nil
	} else if err != nil {
		return nil, err
	}
	saved, err := os.ReadDir(from)
	if err != nil {
		return nil, err
	}
	var out []swap
	names := map[string]bool{}
	for _, f := range saved {
		if f.Type().IsRegular() {
			names[strings.ToLower(f.Name())] = true
			out = append(out, swap{filepath.Join(from, f.Name()), filepath.Join(to, f.Name())})
		}
	}
	for _, f := range present {
		if f.Type().IsRegular() && !names[strings.ToLower(f.Name())] && !strings.Contains(f.Name(), ".restore-") {
			out = append(out, swap{"", filepath.Join(to, f.Name())})
		}
	}
	return out, nil
}

// applySwaps copies everything first, then exchanges the files by renaming
// them. If something fails, the previous files are put back.
func applySwaps(swaps []swap) (err error) {
	for _, s := range swaps {
		for _, suffix := range []string{newSuffix, oldSuffix} { // left by an interrupted restore
			if err := os.RemoveAll(s.dst + suffix); err != nil {
				return fmt.Errorf("nothing was changed: %w", err)
			}
		}
	}
	defer func() {
		for _, s := range swaps {
			os.RemoveAll(s.dst + newSuffix)
		}
	}()
	for _, s := range swaps {
		if s.src != "" {
			if err := copyTo(s.src, s.dst+newSuffix); err != nil {
				return fmt.Errorf("nothing was changed: %w", err)
			}
		}
	}

	var undo []func() error
	fail := func(cause error) error {
		for i := len(undo) - 1; i >= 0; i-- {
			if err := undo[i](); err != nil {
				return fmt.Errorf("restore failed (%w) and the previous files could not all be put back: %v", cause, err)
			}
		}
		return fmt.Errorf("restore failed, the previous files were put back: %w", cause)
	}
	for _, s := range swaps {
		err := os.Rename(s.dst, s.dst+oldSuffix)
		if err == nil {
			undo = append(undo, func() error { return os.Rename(s.dst+oldSuffix, s.dst) })
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fail(err)
		}
		if s.src == "" {
			continue
		}
		if err := os.Rename(s.dst+newSuffix, s.dst); err != nil {
			return fail(err)
		}
		undo = append(undo, func() error { return os.RemoveAll(s.dst) })
	}
	for _, s := range swaps {
		os.RemoveAll(s.dst + oldSuffix) // also in the backup just made
	}
	return nil
}
