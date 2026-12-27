package win

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// FreeSpace returns the space left on the drive of a path.
func FreeSpace(path string) (int64, error) {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(root, &free, nil, nil)
	return int64(free), err
}

var setThreadExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// KeepAwake restarts the countdown before Windows goes to sleep.
func KeepAwake() {
	const systemRequired = 1
	setThreadExecutionState.Call(systemRequired)
}

// DiskSum reads a file from the disk itself, not from the memory of Windows,
// which would only give back what was just written.
func DiskSum(file string) ([]byte, error) {
	name, err := windows.UTF16PtrFromString(longPath(file))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_NO_BUFFERING|windows.FILE_FLAG_SEQUENTIAL_SCAN, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: file, Err: err}
	}
	defer windows.CloseHandle(h)

	// such reads need an address and a size that are multiples of the sectors
	const size, align = 1 << 20, 4096
	raw := make([]byte, size+align)
	skip := (align - int(uintptr(unsafe.Pointer(&raw[0]))%align)) % align
	buf := raw[skip : skip+size]
	sum := sha256.New()
	for {
		var n uint32
		err := windows.ReadFile(h, buf, &n, nil)
		if err != nil && !errors.Is(err, windows.ERROR_HANDLE_EOF) {
			return nil, &fs.PathError{Op: "read", Path: file, Err: err}
		}
		sum.Write(buf[:n])
		if n < size {
			return sum.Sum(nil), nil
		}
	}
}

// longPath allows paths over 260 characters, as the os package does.
func longPath(p string) string {
	if len(p) < 240 {
		return p
	}
	return `\\?\` + filepath.Clean(p)
}

// CheckSource returns the full path of a music folder and its drive.
func CheckSource(folder string) (source, volume string, err error) {
	if source, err = filepath.Abs(folder); err != nil {
		return "", "", err
	}
	if info, err := os.Stat(source); err != nil {
		return "", "", fmt.Errorf("folder not found: %s", source)
	} else if !info.IsDir() {
		return "", "", fmt.Errorf("%s is not a folder", source)
	}
	if volume = filepath.VolumeName(source); len(volume) != 2 {
		return "", "", errors.New("the music must be on a drive with a letter (C:, E:...)")
	}
	return source, volume, nil
}

// ShowInExplorer opens the folder of a file, with the file selected.
func ShowInExplorer(file string) error {
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		return err
	}
	exe := filepath.Join(dir, "explorer.exe")
	cmd := exec.Command(exe)
	// Explorer has its own quoting; a file name cannot contain a quote
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" /select,"` + file + `"`}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
