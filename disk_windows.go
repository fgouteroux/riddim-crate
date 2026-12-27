package main

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// freeSpace returns the space left on the drive of a path.
func freeSpace(path string) (int64, error) {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(root, &free, nil, nil)
	return int64(free), err
}

var setThreadExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// keepAwake restarts the countdown before Windows goes to sleep.
func keepAwake() {
	const systemRequired = 1
	setThreadExecutionState.Call(systemRequired)
}

// diskSum reads a file from the disk itself, not from the memory of Windows,
// which would only give back what was just written.
func diskSum(file string) ([]byte, error) {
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
