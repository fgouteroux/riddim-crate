package win

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The programs that accept files ask for them in this way.
func TestFileData(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := ole32.NewProc("OleInitialize").Call(0); int32(hr) < 0 {
		t.Fatalf("%x", hr)
	}
	defer ole32.NewProc("OleUninitialize").Call()

	file := filepath.Join(t.TempDir(), "Été, l'amour & co (Raw).mp3")
	if _, err := newFileData(file); err == nil {
		t.Error("a missing file was accepted")
	}
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := newFileData(file)
	if err != nil {
		t.Fatal(err)
	}
	defer data.call(comRelease)
	const getData, files, content, inMemory = 3, 15, 1, 1
	format := struct {
		kind   uint16
		device uintptr
		aspect uint32
		index  int32
		medium uint32
	}{files, 0, content, -1, inMemory}
	var medium struct {
		kind    uint32
		handle  uintptr
		release uintptr
	}
	if err := data.call(getData, uintptr(unsafe.Pointer(&format)), uintptr(unsafe.Pointer(&medium))); err != nil {
		t.Fatal(err)
	}
	defer ole32.NewProc("ReleaseStgMedium").Call(uintptr(unsafe.Pointer(&medium)))
	query := shell32.NewProc("DragQueryFileW")
	if n, _, _ := query.Call(medium.handle, 0xFFFFFFFF, 0, 0); n != 1 {
		t.Errorf("%d files", n)
	}
	var name [1024]uint16
	query.Call(medium.handle, 0, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	// The name of the folder can be a short one here, and a long one there.
	got := windows.UTF16ToString(name[:])
	a, errA := os.Stat(got)
	b, errB := os.Stat(file)
	if errA != nil || errB != nil || !os.SameFile(a, b) || filepath.Base(got) != filepath.Base(file) {
		t.Errorf("%q, want %q", got, file)
	}
}
