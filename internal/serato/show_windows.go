package serato

import (
	"errors"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"riddim-crate/internal/win"
)

// Show puts the window of Serato in front. No key or click is sent to it.
func Show() error {
	id, err := seratoProcess()
	if err != nil {
		return err
	}
	if id == 0 {
		return errors.New("Serato is closed")
	}
	var found windows.HWND
	each := windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		var owner uint32
		windows.GetWindowThreadProcessId(h, &owner)
		if owner != id || !windows.IsWindowVisible(h) {
			return 1
		}
		var title [64]uint16
		win.User32.NewProc("GetWindowTextW").Call(uintptr(h), uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
		if windows.UTF16ToString(title[:]) == "" {
			return 1
		}
		found = h
		return 0
	})
	windows.EnumWindows(each, nil) // its error only says that it was stopped
	if found == 0 {
		return errors.New("the window of Serato was not found")
	}
	if small, _, _ := win.User32.NewProc("IsIconic").Call(uintptr(found)); small != 0 {
		const restore = 9
		win.User32.NewProc("ShowWindowAsync").Call(uintptr(found), restore)
	}

	// Windows only lets the program that received the last input change the
	// window in front: an empty mouse event, which moves and clicks nothing, is
	// enough. If that is refused, join the program in front for a moment.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	front := win.User32.NewProc("SetForegroundWindow")
	for try := range 5 {
		var nothing struct { // INPUT, with the size of a mouse event
			kind uint32
			_    [36]byte
		}
		win.User32.NewProc("SendInput").Call(1, uintptr(unsafe.Pointer(&nothing)), unsafe.Sizeof(nothing))
		if try == 0 {
			front.Call(uintptr(found))
		} else {
			withFrontThread(func() { front.Call(uintptr(found)) })
		}
		time.Sleep(60 * time.Millisecond)
		if windows.GetForegroundWindow() == found {
			return nil
		}
	}
	return errors.New("Windows did not let Serato come to the front")
}

// withFrontThread runs fn while sharing the input of the program in front.
func withFrontThread(fn func()) {
	front, _ := windows.GetWindowThreadProcessId(windows.GetForegroundWindow(), nil)
	me := windows.GetCurrentThreadId()
	attach := win.User32.NewProc("AttachThreadInput")
	if front != 0 && front != me {
		if ok, _, _ := attach.Call(uintptr(me), uintptr(front), 1); ok != 0 {
			defer attach.Call(uintptr(me), uintptr(front), 0)
		}
	}
	fn()
}
