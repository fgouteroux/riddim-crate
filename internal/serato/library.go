package serato

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"riddim-crate/internal/disk"
)

// Library tells where Serato keeps its files.
type Library struct {
	Serato   string // _Serato_ folder of the drive in use
	Database string // main Serato 4 database
	Backups  string // where to create backups
	Music    string // Music folder of the user, where backups go by default

	// Folders lists the _Serato_ folders of the drives that are connected. Serato
	// keeps the crates of a track on the drive of that track, so a backup needs
	// them all. nil if there is only one.
	Folders func() []string

	// Closed checks again that Serato is closed, once everything is copied. On a
	// Mac an open file can be replaced, so nothing else would stop a change made
	// while Serato runs. nil on Windows, which refuses it.
	Closed func() error
}

// SeratoRunning reports whether Serato is open.
func SeratoRunning() (bool, error) {
	id, err := seratoProcess()
	return id != 0, err
}

func CheckSeratoClosed() error {
	open, err := SeratoRunning()
	if err != nil {
		return fmt.Errorf("cannot check whether Serato is closed: %w", err)
	}
	if open {
		return errors.New("Serato is open. Close it, then try again")
	}
	return nil
}

// seratoItems are the parts of the _Serato_ folder that are backed up.
var seratoItems = []string{"Subcrates", "SmartCrates", "database V2", "neworder.pref"}

// Serato 4 also keeps a small database in the _Serato_ folder of an external
// drive. Its name in a backup is not the one of the main database.
const (
	driveDatabase      = "Library"
	savedDriveDatabase = "Drive Library"
)

// saveFolder copies what matters in a _Serato_ folder.
func saveFolder(from, to string) error {
	for _, name := range seratoItems {
		if err := copyTo(filepath.Join(from, name), filepath.Join(to, name)); err != nil {
			return err
		}
	}
	return copyTo(filepath.Join(from, driveDatabase), filepath.Join(to, savedDriveDatabase))
}

// others returns the _Serato_ folders to back up besides l.Serato, with the
// name of their folder in a backup.
func (l Library) others() []part {
	if l.Folders == nil {
		return nil
	}
	var out []part
	used := map[string]bool{PathKey(l.Serato): true}
	names := map[string]bool{PathKey(savedDriveDatabase): true} // a disk can be called Library
	for _, dir := range l.Folders() {
		if used[PathKey(dir)] {
			continue
		}
		used[PathKey(dir)] = true
		base := "Drive " + diskName(dir)
		name := base
		for i := 2; names[PathKey(name)]; i++ {
			name = fmt.Sprintf("%s %d", base, i)
		}
		names[PathKey(name)] = true
		out = append(out, part{Serato: dir, dir: name})
	}
	return out
}

// Backup copies the Serato crates and databases to a new folder, with those of
// the other drives that are connected.
func (l Library) Backup() (saved string, err error) {
	if info, err := os.Stat(l.Backups); err != nil || !info.IsDir() {
		return "", fmt.Errorf("the backup folder %s is not there: connect its drive, or choose another folder in the Serato backups tab", l.Backups)
	}
	dir := filepath.Join(l.Backups, "serato-backup-"+time.Now().Format("2006-01-02-150405"))
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	defer func() {
		if err != nil { // for example when the drive is full
			os.RemoveAll(dir)
			saved = ""
		}
	}()
	if err := saveFolder(l.Serato, dir); err != nil {
		return "", err
	}
	others := l.others()
	for _, o := range others {
		if err := os.Mkdir(filepath.Join(dir, o.dir), 0o755); err != nil {
			return "", err
		}
		if err := saveFolder(o.Serato, filepath.Join(dir, o.dir)); err != nil {
			return "", err
		}
	}
	if err := copyTo(l.Database, filepath.Join(dir, filepath.Base(l.Database))); err != nil {
		return "", err
	}
	if l.Closed != nil { // the databases could have changed during the copy
		if err := l.Closed(); err != nil {
			return "", err
		}
	}
	if err := l.writeManifest(dir, others); err != nil {
		return "", err
	}
	disk.DropMarks(dir)
	return dir, nil
}

// copyTo copies a file or a folder; a missing source is ignored.
func copyTo(src, dst string) error {
	info, err := os.Stat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if info.IsDir() {
		return os.CopyFS(dst, ownFiles{os.DirFS(src).(fs.ReadLinkFS)})
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// ownFiles is a folder without the files that a Mac adds to it.
type ownFiles struct{ fs.ReadLinkFS }

func (o ownFiles) ReadDir(name string) ([]fs.DirEntry, error) {
	list, err := fs.ReadDir(o.ReadLinkFS, name)
	return slices.DeleteFunc(list, func(d fs.DirEntry) bool { return disk.Extra(d.Name()) }), err
}

// crateOf returns the name of the crate that a file holds, if it is one. The
// "._" files that a Mac left on a disk are not, on Windows either.
func crateOf(file string) (string, bool) {
	if disk.Extra(file) || strings.HasPrefix(file, "._") {
		return "", false
	}
	return strings.CutSuffix(file, ".crate")
}
