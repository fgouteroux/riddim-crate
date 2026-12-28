package serato

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// manifest is written last in a backup: it tells where the files came from.
type manifest struct {
	Serato string `json:"serato"` // _Serato_ folder
	Volume uint32 `json:"volume"` // serial number of its drive
}

const manifestName = "serato-backup.json"

func (l Library) writeManifest(dir string) error {
	serial, err := volumeSerial(l.Serato)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(manifest{l.Serato, serial}, "", "  ")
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
}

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
		crates, err := os.ReadDir(filepath.Join(b.Dir, "Subcrates"))
		if err != nil {
			continue
		}
		for _, c := range crates {
			if strings.EqualFold(filepath.Ext(c.Name()), ".crate") {
				b.Crates++
			}
		}
		data, err := os.ReadFile(filepath.Join(b.Dir, manifestName))
		if err == nil {
			var m manifest
			if json.Unmarshal(data, &m) != nil || !filepath.IsAbs(m.Serato) || filepath.Base(m.Serato) != "_Serato_" {
				continue
			}
			b.Serato, b.serial = m.Serato, m.Volume
		} else if !errors.Is(err, fs.ErrNotExist) {
			continue
		}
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
	if info, err := os.Stat(l.Serato); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s not found: connect the drive of this backup", l.Serato)
	}
	if b.serial != 0 {
		serial, err := volumeSerial(l.Serato)
		if err != nil {
			return "", err
		}
		if serial != b.serial {
			return "", fmt.Errorf("the drive %s is not the one of this backup", filepath.VolumeName(l.Serato))
		}
	}
	swaps, err := l.swaps(b.Dir)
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
// except next to the database: a leftover journal would damage it.
func (l Library) swaps(dir string) ([]swap, error) {
	var out []swap
	for _, name := range seratoItems {
		src := filepath.Join(dir, name)
		if _, err := os.Stat(src); err == nil {
			out = append(out, swap{src, filepath.Join(l.Serato, name)})
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	// only the files: the subfolder holds the backups made by Serato itself
	from := filepath.Join(dir, filepath.Base(l.Database))
	names := map[string]bool{}
	files, err := os.ReadDir(from)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.Type().IsRegular() {
			names[strings.ToLower(f.Name())] = true
			out = append(out, swap{filepath.Join(from, f.Name()), filepath.Join(l.Database, f.Name())})
		}
	}
	files, err = os.ReadDir(l.Database)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.Type().IsRegular() && !names[strings.ToLower(f.Name())] && !strings.Contains(f.Name(), ".restore-") {
			out = append(out, swap{"", filepath.Join(l.Database, f.Name())})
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
