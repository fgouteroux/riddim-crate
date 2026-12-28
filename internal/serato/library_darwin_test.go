package serato

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
	"riddim-crate/internal/fixture"
)

// lock keeps a file from being renamed: on a Mac, being open is not enough.
func lock(t *testing.T, file string) (unlock func()) {
	t.Helper()
	const immutable = 2 // UF_IMMUTABLE
	if err := syscall.Chflags(file, immutable); err != nil {
		t.Fatal(err)
	}
	free := func() { syscall.Chflags(file, 0) }
	t.Cleanup(free)
	return free
}

func TestFindLibrary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, volume := range []string{"/", "/Volumes/not there"} {
		l, err := FindLibrary(volume)
		if err != nil || l.Serato != home+"/Music/_Serato_" || l.Database != home+"/Library/Application Support/Serato/Library" ||
			l.Backups != home+"/Music" || l.Music != l.Backups || l.Closed == nil {
			t.Errorf("%s: %+v, %v", volume, l, err)
		}
	}
	for flags, want := range map[uint32]bool{unix.MNT_LOCAL: true, 0: false, unix.MNT_LOCAL | unix.MNT_RDONLY: false} {
		if usable(unix.Statfs_t{Flags: flags}) != want {
			t.Errorf("flags %x", flags)
		}
	}
}

func TestSeratoFolders(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(root, "Music", "_Serato_")
	a, b, empty := filepath.Join(root, "A"), filepath.Join(root, "B"), filepath.Join(root, "Empty")
	for _, dir := range []string{local, a + "/_Serato_", b + "/_Serato_"} {
		os.MkdirAll(filepath.Join(dir, "Subcrates"), 0o755)
	}
	os.MkdirAll(empty+"/_Serato_", 0o755)
	want := []string{local, a + "/_Serato_", b + "/_Serato_"}
	if got := seratoFolders(local, []string{a, empty, b, filepath.Join(root, "Music")}); !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	if slices.Contains(mounted(), "/") {
		t.Error("the disk of the system is not an external one")
	}
}

func TestDriveOf(t *testing.T) {
	dir := t.TempDir()
	d, err := driveOf(dir)
	if err != nil || len(d.uuid) != 36 || d.serial != 0 {
		t.Fatalf("%+v, %v", d, err)
	}
	if below, err := driveOf(filepath.Join(dir, "not", "there", "yet")); err != nil || below != d {
		t.Errorf("%+v, %v", below, err)
	}
	if diskName(dir) != "Mac" {
		t.Error(diskName(dir))
	}
}

func TestProcess(t *testing.T) {
	cmd := exec.Command("/bin/sleep", "20")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	if id, err := processNamed("sleep"); err != nil || id == 0 {
		t.Errorf("%d, %v", id, err)
	}
	for _, other := range []string{"slee", "Sleep", "sleep "} {
		if id, err := processNamed(other); err != nil || id != 0 {
			t.Errorf("%q: %d, %v", other, id, err)
		}
	}
}

// exFAT makes a "._" file next to another one: it is not a crate, a track or a
// part of the library.
func TestExtraFiles(t *testing.T) {
	l := fakeLibrary(t)
	put := func(name string) { fixture.Put(t, filepath.Join(l.Serato, name), "\x00\x05\x16\x07extra") }
	put("Subcrates/._Old.crate")
	put("Library/._location.sqlite")
	put("._database V2")
	fixture.Put(t, filepath.Join(l.Serato, "Library", "location.sqlite"), "place")
	fixture.Put(t, filepath.Join(l.Database, "._master.sqlite"), "extra")
	before := state(t, l)
	b := oldBackup(t, l)
	if b.Crates != 1 {
		t.Errorf("%d crates", b.Crates)
	}
	filepath.WalkDir(b.Dir, func(p string, _ os.DirEntry, _ error) error {
		if strings.HasPrefix(filepath.Base(p), "._") {
			t.Errorf("in the backup: %s", p)
		}
		return nil
	})
	crates, compared, err := b.Contents()
	if err != nil || !compared || len(crates) != 1 {
		t.Errorf("%+v, %v, %v", crates, compared, err)
	}
	if list, err := CrateFolders(filepath.Join(l.Serato, "Subcrates")); err != nil || len(list) != 0 { // "old" is not a real crate
		t.Errorf("%+v, %v", list, err)
	}
	if _, err := l.Restore(b); err != nil {
		t.Fatal(err)
	}
	delete(before, "_Serato_/Subcrates/._Old.crate") // the folder is replaced; macOS makes these files again if it needs them
	if got := state(t, l); !reflect.DeepEqual(got, before) {
		t.Errorf("%v\nwant: %v", got, before)
	}
}

// Serato can only find such a file on Windows, under its name there.
func TestScanNameThatCannotBeOpened(t *testing.T) {
	root := t.TempDir()
	fixture.Put(t, filepath.Join(root, "Cafe\u0301", "Bade\u0301.mp3"), "x")
	fixture.Put(t, filepath.Join(root, "Cafe\u0301", "Goode\u0301.mp3"), "x")
	lstat = func(file string) (os.FileInfo, error) {
		if strings.Contains(file, "Bad") {
			return nil, os.ErrNotExist
		}
		return os.Lstat(file)
	}
	defer func() { lstat = os.Lstat }()
	list, err := Scan(root, "Music")
	if err != nil || len(list[0].Tracks) != 2 || !strings.HasSuffix(list[0].Tracks[0], "/Caf\u00e9/Bade\u0301.mp3") || !strings.HasSuffix(list[0].Tracks[1], "/Caf\u00e9/Good\u00e9.mp3") {
		t.Errorf("%+q, %v", list, err)
	}
	old := AppendTracks(NewCrate(), list[0].Tracks)
	for i, p := range list[0].Tracks {
		list[0].Tracks[i] = strings.ReplaceAll(p, "e\u0301", "\u00e9")
	}
	if paths, _ := CratePaths(old); len(missing(list[0].Tracks, paths)) != 0 {
		t.Error("the same track would be added twice")
	}
}
