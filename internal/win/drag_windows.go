package win

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	itemBindToHandler = 3 // IShellItem

	dropCopy = 1 // the only effect allowed: the file is never moved
	dropped  = 0x40100
)

var dragging sync.Mutex

// newFileData returns what Explorer gives when this file is dragged: a COM
// object that must be released. COM must be started on this thread.
func newFileData(file string) (*comObject, error) {
	if _, err := os.Stat(file); err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return nil, err
	}
	shellItem := windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
	asData := windows.GUID{Data1: 0xB8C0BD9F, Data2: 0xED24, Data3: 0x455C, Data4: [8]byte{0x83, 0xE6, 0xD5, 0x39, 0x0C, 0x4F, 0xE8, 0xC4}}
	dataObject := windows.GUID{Data1: 0x10E, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	var item, data *comObject
	hr, _, _ := shell32.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(name)), 0,
		uintptr(unsafe.Pointer(&shellItem)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return nil, fmt.Errorf("this file cannot be dragged: %w", syscall.Errno(uint32(hr)))
	}
	defer item.call(comRelease)
	if err := item.call(itemBindToHandler, 0, uintptr(unsafe.Pointer(&asData)),
		uintptr(unsafe.Pointer(&dataObject)), uintptr(unsafe.Pointer(&data))); err != nil {
		return nil, fmt.Errorf("this file cannot be dragged: %w", err)
	}
	return data, nil
}

// buttonDown reports whether the main button of the mouse is held.
func buttonDown() bool {
	const swapped = 23
	button := uintptr(1)
	if v, _, _ := User32.NewProc("GetSystemMetrics").Call(swapped); v != 0 {
		button = 2
	}
	v, _, _ := User32.NewProc("GetAsyncKeyState").Call(button)
	return v&0x8000 != 0
}

// DragFile takes over a drag that was started in our window: a web page cannot
// give a file of the disk to another program. It returns when the button is
// released, and reports whether a program took the file.
func DragFile(file string) (bool, error) {
	if !dragging.TryLock() {
		return false, nil
	}
	defer dragging.Unlock()
	w := ownWindow()
	if w == 0 {
		return false, errors.New("the window of RiddimCrate was not found")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := ole32.NewProc("OleInitialize").Call(0); int32(hr) < 0 {
		return false, fmt.Errorf("this file cannot be dragged: %w", syscall.Errno(uint32(hr)))
	}
	defer ole32.NewProc("OleUninitialize").Call()
	data, err := newFileData(file)
	if err != nil {
		return false, err
	}
	defer data.call(comRelease)

	// The button was pressed in the page, which belongs to Edge: without this, the
	// mouse would not be followed outside of it. Our window shares its input with
	// the page that it holds.
	owner, err := windows.GetWindowThreadProcessId(w, nil)
	if err != nil {
		return false, err
	}
	attach, own := User32.NewProc("AttachThreadInput"), uintptr(windows.GetCurrentThreadId())
	if ok, _, err := attach.Call(own, uintptr(owner), 1); ok == 0 {
		return false, fmt.Errorf("this file cannot be dragged: %w", err)
	}
	defer attach.Call(own, uintptr(owner), 0)
	if !buttonDown() { // released already: it would be dropped at once
		return false, nil
	}
	var effect uint32
	hr, _, _ := shell32.NewProc("SHDoDragDrop").Call(0, uintptr(unsafe.Pointer(data)), 0, dropCopy, uintptr(unsafe.Pointer(&effect)))
	if int32(hr) < 0 {
		return false, fmt.Errorf("this file cannot be dragged: %w", syscall.Errno(uint32(hr)))
	}
	return hr == dropped && effect != 0, nil
}
