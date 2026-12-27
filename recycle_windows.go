package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32         = windows.NewLazySystemDLL("shell32.dll")
	fileOperation   = shell32.NewProc("SHFileOperationW")
	queryRecycleBin = shell32.NewProc("SHQueryRecycleBinW")
)

// fileOp is SHFILEOPSTRUCTW, as laid out on 64-bit Windows.
type fileOp struct {
	window   uintptr
	function uint32
	from, to *uint16
	flags    uint16
	aborted  int32
	mappings uintptr
	title    *uint16
}

// recycle moves a file to the Windows Recycle Bin. It refuses when the drive
// has none, as Windows would then delete the file for good.
func recycle(file string) error {
	if len(utf16.Encode([]rune(file))) >= windows.MAX_PATH {
		return errors.New("its path is too long for the Recycle Bin")
	}
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(file) + `\`)
	if err != nil {
		return err
	}
	info := struct {
		size        uint32
		used, items int64
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	r, _, _ := queryRecycleBin.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&info)))
	if r != 0 || windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return errors.New("this drive has no Recycle Bin")
	}
	from, err := windows.UTF16FromString(file)
	if err != nil {
		return err
	}
	from = append(from, 0) // the list of files ends with an empty name

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const (
		remove = 3
		// silent, no confirmation, to the Recycle Bin, no error window, but
		// Windows asks if it is about to delete the file for good
		flags = 0x4 | 0x10 | 0x40 | 0x400 | 0x4000
	)
	for try := 0; ; try++ {
		op := fileOp{function: remove, from: &from[0], flags: flags}
		code, _, _ := fileOperation.Call(uintptr(unsafe.Pointer(&op)))
		runtime.KeepAlive(from)
		if op.aborted != 0 {
			return errors.New("cancelled")
		}
		_, err := os.Lstat(file)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		// a track that was just played can stay open for a moment
		if try == 4 {
			return fmt.Errorf("Windows could not move it (code %d): it may be open in another program", code)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// binRoom returns how much the Recycle Bin of a drive can still take before
// Windows deletes its oldest files.
func binRoom(volume string) (int64, error) {
	none := errors.New("this drive has no Recycle Bin")
	root, err := windows.UTF16PtrFromString(volume + `\`)
	if err != nil {
		return 0, err
	}
	info := struct {
		size        uint32
		used, items int64
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	if r, _, _ := queryRecycleBin.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&info))); r != 0 {
		return 0, none
	}
	var free, total, all uint64
	if err := windows.GetDiskFreeSpaceEx(root, &free, &total, &all); err != nil {
		return 0, err
	}
	limit := int64(total / 20) // about what Windows chooses
	name := make([]uint16, 64)
	if err := windows.GetVolumeNameForVolumeMountPoint(root, &name[0], uint32(len(name))); err == nil {
		_, id, _ := strings.Cut(strings.TrimSuffix(windows.UTF16ToString(name), `\`), "Volume")
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\BitBucket\Volume\`+id, registry.QUERY_VALUE)
		if err == nil {
			defer k.Close()
			if off, _, err := k.GetIntegerValue("NukeOnDelete"); err == nil && off != 0 {
				return 0, none
			}
			if mb, _, err := k.GetIntegerValue("MaxCapacity"); err == nil {
				limit = int64(mb) << 20
			}
		}
	}
	return max(0, limit-info.used), nil
}
