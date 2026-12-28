package win

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
	"riddim-crate/internal/disk"
)

// FreeSpace returns the space left on the disk of a path, which may not be there
// yet.
func FreeSpace(path string) (int64, error) {
	var s unix.Statfs_t
	if err := unix.Statfs(disk.Of(path), &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}

// KeepAwake keeps the Mac from going to sleep for a minute. It is called again
// during long work.
func KeepAwake() {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-t", "60")
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// DiskSum reads a file from the disk itself, not from the memory of the system,
// which would only give back what was just written.
func DiskSum(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := forget(f); err != nil {
		return nil, &os.PathError{Op: "read again", Path: file, Err: err}
	}
	sum := sha256.New()
	if _, err := io.CopyBuffer(sum, struct{ io.Reader }{f}, make([]byte, 1<<20)); err != nil {
		return nil, err
	}
	return sum.Sum(nil), nil
}

// forget takes a file out of the memory of the system. F_NOCACHE alone would
// still use what is already there.
func forget(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if _, err := unix.FcntlInt(f.Fd(), unix.F_NOCACHE, 1); err != nil {
		return err
	}
	const part = 1 << 30
	for at := int64(0); at < info.Size(); at += part {
		m, err := unix.Mmap(int(f.Fd()), at, int(min(part, info.Size()-at)), unix.PROT_READ, unix.MAP_SHARED)
		if err != nil {
			return err
		}
		err = unix.Msync(m, unix.MS_INVALIDATE|unix.MS_SYNC)
		if err := errors.Join(err, unix.Munmap(m)); err != nil {
			return err
		}
	}
	return nil
}

// CheckSource returns the full path of a music folder and its disk. The path is
// the real one: links are followed, and the case is the one of the disk.
func CheckSource(folder string) (source, volume string, err error) {
	if source, err = filepath.Abs(folder); err != nil {
		return "", "", err
	}
	if info, err := os.Stat(source); err != nil {
		return "", "", fmt.Errorf("folder not found: %s", source)
	} else if !info.IsDir() {
		return "", "", fmt.Errorf("%s is not a folder", source)
	}
	if source, err = realPath(source); err != nil {
		return "", "", err
	}
	return source, disk.Of(source), nil
}

func realPath(dir string) (string, error) {
	f, err := os.Open(dir)
	if err != nil {
		return "", err
	}
	defer f.Close()
	const getPath, longest = 50, 1024 // F_GETPATH, MAXPATHLEN
	var name [longest]byte
	if _, _, code := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), getPath, uintptr(unsafe.Pointer(&name[0]))); code != 0 {
		return "", &os.PathError{Op: "find", Path: dir, Err: code}
	}
	return disk.Composed(unix.ByteSliceToString(name[:])), nil
}

// OpenApp starts a program by its identifier, or brings it to the front.
func OpenApp(id string) error { return open("-b", id) }

// ShowInExplorer opens the folder of a file in the Finder, with the file
// selected.
func ShowInExplorer(file string) error { return open("-R", file) }

// open asks macOS to open something, as a double click would.
func open(args ...string) error {
	if out, err := exec.Command("/usr/bin/open", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("macOS could not open it: %s", firstLine(out, err))
	}
	return nil
}
