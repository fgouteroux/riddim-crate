package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/text/unicode/norm"
)

// Of returns the disk of a full path: "/Volumes/NAME", or "/" for the disk of
// the system. Links are not followed.
func Of(file string) string { return macDisk(file, isMounted) }

// Extra tells the files and folders that macOS adds to a disk: the "._" files,
// which hold what exFAT cannot, the Trash of the disk and the index of Spotlight.
func Extra(name string) bool {
	switch name {
	case ".DS_Store", ".Trashes", ".Trash", ".Spotlight-V100", ".fseventsd", ".TemporaryItems", ".DocumentRevisions-V100":
		return true
	}
	return strings.HasPrefix(name, "._")
}

// DropMark removes the "._" file that macOS put next to a file or a folder that
// the program has just written. On exFAT and FAT, macOS keeps there what these
// disks cannot hold, here only its own mark: Windows would show the file, and
// take that of a crate for a crate. It stays if it holds anything else.
// macOS makes it again at each write, so this comes last. A failure is ignored:
// the file itself is good.
func DropMark(file string) {
	mark := filepath.Join(filepath.Dir(file), "._"+filepath.Base(file))
	info, err := os.Lstat(mark)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return
	}
	if b, err := os.ReadFile(mark); err == nil && onlyMark(b) {
		os.Remove(mark)
	}
}

// DropMarks does the same for a folder and all that it holds. The program must
// have written all of it.
func DropMarks(dir string) {
	filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err == nil && !strings.HasPrefix(d.Name(), "._") {
			DropMark(file)
		}
		return nil
	})
}

// MakeFolder makes a folder, with those that it is in, without their marks.
func MakeFolder(dir string) error {
	var made []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil || d == filepath.Dir(d) {
			break
		}
		made = append(made, d)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, d := range made {
		DropMark(d)
	}
	return nil
}

// CannotOpen tells, from the error of a file that is in the list of its folder,
// that macOS will never open it. On exFAT, a name written by another system with
// its accents in two pieces is listed, but not found in either form.
func CannotOpen(err error) bool { return errors.Is(err, os.ErrNotExist) }

// Composed returns a name with each accented letter in one piece, as Serato
// writes it. A Mac can give it in two pieces, a letter and its accent, but opens
// the same file with both, except as CannotOpen tells.
func Composed(name string) string { return norm.NFC.String(name) }

// isMounted tells a disk from a plain folder of /Volumes, and from the link to
// the disk of the system that is also there.
func isMounted(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	above, err := os.Lstat(volumes)
	if err != nil {
		return false
	}
	a, okA := info.Sys().(*syscall.Stat_t)
	b, okB := above.Sys().(*syscall.Stat_t)
	return okA && okB && a.Dev != b.Dev
}
