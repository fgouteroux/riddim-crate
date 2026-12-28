package serato

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
	"riddim-crate/internal/disk"
	"riddim-crate/internal/win"
)

const (
	seratoName = "Serato DJ Pro" // of its process
	seratoID   = "com.serato.seratodj"
)

func FindLibrary(volume string) (Library, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Library{}, err
	}
	music := filepath.Join(home, "Music")
	lib := Library{
		Serato:   filepath.Join(music, "_Serato_"),
		Database: filepath.Join(home, "Library", "Application Support", "Serato", "Library"),
		Backups:  music,
		Music:    music,
		Folders:  func() []string { return seratoFolders(filepath.Join(music, "_Serato_"), mounted()) },
		Closed:   CheckSeratoClosed,
	}
	// for an external disk, Serato uses /Volumes/NAME/_Serato_
	if volume != "/" && !disk.Same(volume, music) {
		var s unix.Statfs_t
		if err := unix.Statfs(volume, &s); err != nil {
			return Library{}, &os.PathError{Op: "read", Path: volume, Err: err}
		}
		if !usable(s) {
			return Library{}, errors.New("Serato cannot keep its crates on this disk: it is read-only, or on the network")
		}
		lib.Serato = filepath.Join(volume, "_Serato_")
	}
	return lib, nil
}

// LocalLibrary returns the library of this computer.
func LocalLibrary() (Library, error) { return FindLibrary("/") }

// usable leaves out the network disks, and those where nothing can be written,
// such as most disk images.
func usable(s unix.Statfs_t) bool { return s.Flags&unix.MNT_LOCAL != 0 && s.Flags&unix.MNT_RDONLY == 0 }

// mounted returns the disks of /Volumes that Serato can use. The system already
// knows them: none is read, and none is waited for.
func mounted() []string {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil
	}
	list := make([]unix.Statfs_t, n+8) // one can be connected meanwhile
	if n, err = unix.Getfsstat(list, unix.MNT_NOWAIT); err != nil {
		return nil
	}
	var out []string
	for _, s := range list[:n] {
		if dir := unix.ByteSliceToString(s.Mntonname[:]); path.Dir(dir) == "/Volumes" && usable(s) {
			out = append(out, dir)
		}
	}
	return out
}

// seratoFolders returns the _Serato_ folder of this computer, and those of the
// other disks that hold crates.
func seratoFolders(local string, disks []string) []string {
	var out []string
	add := func(dir string) {
		if info, err := os.Stat(filepath.Join(dir, "Subcrates")); err == nil && info.IsDir() {
			out = append(out, dir)
		}
	}
	add(local)
	for _, d := range disks {
		if dir := filepath.Join(d, "_Serato_"); PathKey(dir) != PathKey(local) {
			add(dir)
		}
	}
	return out
}

// seratoProcess looks for Serato in the list of processes; 0 if it is closed.
func seratoProcess() (uint32, error) { return processNamed(seratoName) }

func processNamed(name string) (uint32, error) {
	list, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return 0, err
	}
	found, whole := uint32(0), false
	for _, p := range list {
		if unix.ByteSliceToString(p.Proc.P_comm[:]) == name {
			found = uint32(p.Proc.P_pid)
		}
		whole = whole || int(p.Proc.P_pid) == os.Getpid()
	}
	if !whole { // this program must at least be there
		return 0, errors.New("the list of the programs is not complete")
	}
	return found, nil
}

// OpenSerato starts Serato without waiting for it to close.
func OpenSerato() error { return win.OpenApp(seratoID) }

// Show puts the window of Serato in front. No key or click is sent to it.
func Show() error {
	id, err := seratoProcess()
	if err != nil {
		return err
	}
	if id == 0 {
		return errors.New("Serato is closed")
	}
	return win.OpenApp(seratoID)
}

// diskName is the name of the disk of a folder; "Mac" for the one of the system.
func diskName(dir string) string {
	if d := disk.Of(dir); d != "/" {
		return filepath.Base(d)
	}
	return "Mac"
}

// driveOf returns the UUID of the disk of a path, which may not be there yet.
// It stays the same under another name.
func driveOf(file string) (drive, error) {
	for {
		if _, err := os.Stat(file); err == nil || !errors.Is(err, os.ErrNotExist) || file == filepath.Dir(file) {
			break
		}
		file = filepath.Dir(file)
	}
	name, err := unix.BytePtrFromString(file)
	if err != nil {
		return drive{}, err
	}
	// getattrlist(2): ATTR_BIT_MAP_COUNT, then ATTR_VOL_INFO | ATTR_VOL_UUID
	ask := struct {
		count, _                     uint16
		common, vol, dir, file, fork uint32
	}{count: 5, vol: 0x80000000 | 0x00040000}
	var got struct {
		size uint32
		uuid [16]byte
	}
	_, _, code := syscall.Syscall6(syscall.SYS_GETATTRLIST, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&ask)),
		uintptr(unsafe.Pointer(&got)), unsafe.Sizeof(got), 0, 0)
	if code != 0 {
		return drive{}, &os.PathError{Op: "identify the disk of", Path: file, Err: code}
	}
	if u := got.uuid; got.size == uint32(unsafe.Sizeof(got)) && u != [16]byte{} {
		return drive{uuid: fmt.Sprintf("%X-%X-%X-%X-%X", u[:4], u[4:6], u[6:8], u[8:10], u[10:])}, nil
	}
	return drive{}, fmt.Errorf("the disk of %s has no identifier", file)
}

// noManifest: the first version, whose backups have none, was only for Windows.
const noManifest = false
